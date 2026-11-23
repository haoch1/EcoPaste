use std::collections::HashSet;
use std::fs;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

use ecopaste_core_model::{blake3_hex, BlobRef, CoreError, CoreResult};

static TMP_FILE_COUNTER: AtomicU64 = AtomicU64::new(0);

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct CasStats {
    pub blob_count: u64,
    pub total_bytes: u64,
}

/// Content-Addressable Storage (CAS) backed by BLAKE3 sharded directories (`aa/bb/<hash>`).
/// Provides automatic binary deduplication, atomic writes, and path-traversal protection.
#[derive(Debug, Clone)]
pub struct CasStore {
    root: PathBuf,
}

impl CasStore {
    pub fn open(root: impl AsRef<Path>) -> CoreResult<Self> {
        let root = root.as_ref().to_path_buf();
        fs::create_dir_all(&root)?;
        Ok(Self { root })
    }

    pub fn root(&self) -> &Path {
        &self.root
    }

    /// Store raw bytes in CAS, returning a verified `BlobRef`.
    /// If an identical blob already exists, skips rewriting (zero redundant disk I/O).
    pub fn put(
        &self,
        bytes: &[u8],
        mime_type: impl Into<String>,
        width: Option<u32>,
        height: Option<u32>,
    ) -> CoreResult<BlobRef> {
        let hash = blake3_hex(bytes);
        let target = self.blob_path(&hash)?;

        if !target.exists() {
            if let Some(parent) = target.parent() {
                fs::create_dir_all(parent)?;
            }
            // Write atomically via a unique sibling temp file then rename.
            let seq = TMP_FILE_COUNTER.fetch_add(1, Ordering::Relaxed);
            let tmp_name = format!(".{}.{}.{}.tmp", hash, std::process::id(), seq);
            let tmp_path = target.with_file_name(tmp_name);
            let mut file = fs::File::create(&tmp_path)?;
            file.write_all(bytes)?;
            file.sync_all()?;
            drop(file);
            if let Err(err) = fs::rename(&tmp_path, &target) {
                let _ = fs::remove_file(&tmp_path);
                // Another thread may have concurrently written the exact same content.
                if !target.exists() {
                    return Err(CoreError::Io(err));
                }
            }
        }

        Ok(BlobRef {
            hash,
            byte_size: bytes.len() as u64,
            mime_type: mime_type.into(),
            width,
            height,
        })
    }

    /// Read raw blob bytes by BLAKE3 hash.
    pub fn get(&self, hash: &str) -> CoreResult<Vec<u8>> {
        let path = self.blob_path(hash)?;
        if !path.exists() {
            return Err(CoreError::NotFound(format!("blob {hash} not found")));
        }
        Ok(fs::read(path)?)
    }

    /// Resolve the validated on-disk path for a blob hash.
    pub fn blob_path(&self, hash: &str) -> CoreResult<PathBuf> {
        validate_hash(hash)?;
        Ok(self.root.join(&hash[0..2]).join(&hash[2..4]).join(hash))
    }

    pub fn exists(&self, hash: &str) -> CoreResult<bool> {
        Ok(self.blob_path(hash)?.exists())
    }

    /// Compute total blob count and disk usage under CAS root.
    pub fn stats(&self) -> CoreResult<CasStats> {
        let mut stats = CasStats::default();
        self.visit_blobs(|_, meta| {
            stats.blob_count += 1;
            stats.total_bytes += meta.len();
        })?;
        Ok(stats)
    }

    /// Remove blobs whose hashes are no longer referenced by any database item.
    /// Returns `(removed_count, freed_bytes)`.
    pub fn gc(&self, live_hashes: &HashSet<String>) -> CoreResult<(u64, u64)> {
        let mut to_remove: Vec<(PathBuf, u64)> = Vec::new();
        self.visit_blobs(|hash, meta| {
            if !live_hashes.contains(hash) {
                if let Ok(path) = self.blob_path(hash) {
                    to_remove.push((path, meta.len()));
                }
            }
        })?;

        let mut removed = 0u64;
        let mut freed = 0u64;
        for (path, size) in to_remove {
            if fs::remove_file(&path).is_ok() {
                removed += 1;
                freed += size;
            }
        }
        Ok((removed, freed))
    }

    fn visit_blobs(&self, mut f: impl FnMut(&str, &fs::Metadata)) -> CoreResult<()> {
        if !self.root.exists() {
            return Ok(());
        }
        for l1 in fs::read_dir(&self.root)? {
            let l1 = l1?;
            if !l1.file_type()?.is_dir() {
                continue;
            }
            for l2 in fs::read_dir(l1.path())? {
                let l2 = l2?;
                if !l2.file_type()?.is_dir() {
                    continue;
                }
                for entry in fs::read_dir(l2.path())? {
                    let entry = entry?;
                    if !entry.file_type()?.is_file() {
                        continue;
                    }
                    let name = entry.file_name();
                    let Some(hash) = name.to_str() else {
                        continue;
                    };
                    if validate_hash(hash).is_ok() {
                        if let Ok(meta) = entry.metadata() {
                            f(hash, &meta);
                        }
                    }
                }
            }
        }
        Ok(())
    }
}

pub fn validate_hash(hash: &str) -> CoreResult<()> {
    if hash.len() != 64 || !hash.bytes().all(|b| matches!(b, b'0'..=b'9' | b'a'..=b'f')) {
        return Err(CoreError::InvalidInput(format!(
            "invalid BLAKE3 hex hash: {hash}"
        )));
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::tempdir;

    #[test]
    fn cas_deduplicates_and_gcs_unreferenced_blobs() {
        let dir = tempdir().unwrap();
        let cas = CasStore::open(dir.path().join("cas")).unwrap();

        let b1 = cas.put(b"hello world", "text/plain", None, None).unwrap();
        let b2 = cas.put(b"hello world", "text/plain", None, None).unwrap();
        let b3 = cas.put(b"second blob", "text/plain", None, None).unwrap();

        assert_eq!(b1.hash, b2.hash);
        assert_eq!(cas.get(&b1.hash).unwrap(), b"hello world");
        assert_eq!(cas.stats().unwrap().blob_count, 2);

        let mut live = HashSet::new();
        live.insert(b1.hash.clone());
        let (removed, freed) = cas.gc(&live).unwrap();
        assert_eq!(removed, 1);
        assert_eq!(freed, b"second blob".len() as u64);
        assert!(!cas.exists(&b3.hash).unwrap());
    }

    #[test]
    fn cas_rejects_path_traversal_hashes() {
        let dir = tempdir().unwrap();
        let cas = CasStore::open(dir.path()).unwrap();
        assert!(cas.get("../../etc/passwd").is_err());
    }
}
