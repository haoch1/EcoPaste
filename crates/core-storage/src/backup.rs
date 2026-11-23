use std::collections::HashSet;
use std::fs;
use std::io::{Cursor, Read, Write};
use std::path::Path;

use argon2::Argon2;
use chacha20poly1305::aead::{Aead, KeyInit};
use chacha20poly1305::{XChaCha20Poly1305, XNonce};
use ecopaste_core_model::{
    blake3_hex, now_ms, ClipboardGroup, ClipboardItem, CoreError, CoreResult, Settings,
};
use rand::rngs::OsRng;
use rand::RngCore;
use serde::{Deserialize, Serialize};
use zeroize::Zeroize;
use zip::write::SimpleFileOptions;
use zip::{CompressionMethod, ZipArchive, ZipWriter};

use crate::{CasStore, SqliteStore};

const MAGIC: &[u8; 4] = b"ECPB";
const FORMAT_VERSION: u8 = 2;
const SALT_LEN: usize = 16;
const NONCE_LEN: usize = 24;
const HEADER_LEN: usize = 4 + 1 + SALT_LEN + NONCE_LEN;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct BackupInspectInfo {
    pub version: u8,
    pub exported_at_ms: i64,
    pub item_count: u64,
    pub group_count: u64,
    pub blob_count: u64,
}

#[derive(Debug, Serialize, Deserialize)]
struct BackupManifest {
    version: u8,
    exported_at_ms: i64,
    items: Vec<ClipboardItem>,
    groups: Vec<ClipboardGroup>,
    settings: Settings,
}

/// Encrypted archive backup service (`.ecopastebak`):
/// Zip archive (manifest + referenced CAS blobs) wrapped in Argon2id + XChaCha20-Poly1305.
pub struct BackupService;

impl BackupService {
    pub fn export_encrypted(
        store: &SqliteStore,
        cas: &CasStore,
        password: &str,
        output_path: impl AsRef<Path>,
    ) -> CoreResult<BackupInspectInfo> {
        if password.is_empty() {
            return Err(CoreError::InvalidInput(
                "backup password must not be empty".to_string(),
            ));
        }

        let items = store.list_all_active_items()?;
        let groups = store.list_groups()?;
        let settings = store.load_settings()?;
        let exported_at_ms = now_ms();

        let mut blob_hashes = HashSet::new();
        for item in &items {
            for blob in [
                &item.html_blob,
                &item.rtf_blob,
                &item.image_blob,
                &item.thumbnail_blob,
            ]
            .into_iter()
            .flatten()
            {
                blob_hashes.insert(blob.hash.clone());
            }
        }

        let manifest = BackupManifest {
            version: FORMAT_VERSION,
            exported_at_ms,
            items,
            groups,
            settings,
        };
        let manifest_bytes = serde_json::to_vec(&manifest)?;

        // Build zip in memory.
        let mut zip_buf = Cursor::new(Vec::new());
        let mut included_blobs = 0u64;
        {
            let mut zip = ZipWriter::new(&mut zip_buf);
            let opts = SimpleFileOptions::default().compression_method(CompressionMethod::Deflated);
            zip.start_file("manifest.json", opts)
                .map_err(|e| CoreError::Storage(e.to_string()))?;
            zip.write_all(&manifest_bytes)?;

            for hash in &blob_hashes {
                if let Ok(bytes) = cas.get(hash) {
                    zip.start_file(format!("blobs/{hash}"), opts)
                        .map_err(|e| CoreError::Storage(e.to_string()))?;
                    zip.write_all(&bytes)?;
                    included_blobs += 1;
                }
            }
            zip.finish()
                .map_err(|e| CoreError::Storage(e.to_string()))?;
        }
        let plaintext = zip_buf.into_inner();

        // Encrypt with Argon2id + XChaCha20-Poly1305.
        let mut salt = [0u8; SALT_LEN];
        let mut nonce_bytes = [0u8; NONCE_LEN];
        OsRng.fill_bytes(&mut salt);
        OsRng.fill_bytes(&mut nonce_bytes);

        let mut key = derive_key(password, &salt)?;
        let cipher = XChaCha20Poly1305::new((&key).into());
        let ciphertext = cipher
            .encrypt(XNonce::from_slice(&nonce_bytes), plaintext.as_ref())
            .map_err(|_| CoreError::Crypto("encryption failed".to_string()))?;
        key.zeroize();

        let mut out = Vec::with_capacity(HEADER_LEN + ciphertext.len());
        out.extend_from_slice(MAGIC);
        out.push(FORMAT_VERSION);
        out.extend_from_slice(&salt);
        out.extend_from_slice(&nonce_bytes);
        out.extend_from_slice(&ciphertext);

        if let Some(parent) = output_path.as_ref().parent() {
            fs::create_dir_all(parent)?;
        }
        fs::write(output_path, out)?;

        Ok(BackupInspectInfo {
            version: FORMAT_VERSION,
            exported_at_ms,
            item_count: manifest.items.len() as u64,
            group_count: manifest.groups.len() as u64,
            blob_count: included_blobs,
        })
    }

    pub fn import_encrypted(
        store: &SqliteStore,
        cas: &CasStore,
        password: &str,
        input_path: impl AsRef<Path>,
    ) -> CoreResult<BackupInspectInfo> {
        let archive = fs::read(input_path)?;
        if archive.len() < HEADER_LEN || &archive[0..4] != MAGIC {
            return Err(CoreError::InvalidInput(
                "not a valid EcoPaste encrypted backup file".to_string(),
            ));
        }
        let version = archive[4];
        if version != FORMAT_VERSION {
            return Err(CoreError::InvalidInput(format!(
                "unsupported backup version: {version}"
            )));
        }

        let salt = &archive[5..5 + SALT_LEN];
        let nonce_bytes = &archive[5 + SALT_LEN..HEADER_LEN];
        let ciphertext = &archive[HEADER_LEN..];

        let mut key = derive_key(password, salt)?;
        let cipher = XChaCha20Poly1305::new((&key).into());
        let plaintext = cipher
            .decrypt(XNonce::from_slice(nonce_bytes), ciphertext)
            .map_err(|_| {
                CoreError::Crypto("decryption failed: invalid password or corrupted archive".into())
            })?;
        key.zeroize();

        let mut archive = ZipArchive::new(Cursor::new(plaintext))
            .map_err(|e| CoreError::Storage(e.to_string()))?;

        let manifest: BackupManifest = {
            let mut file = archive
                .by_name("manifest.json")
                .map_err(|e| CoreError::Storage(format!("missing manifest.json: {e}")))?;
            let mut buf = Vec::new();
            file.read_to_end(&mut buf)?;
            serde_json::from_slice(&buf)?
        };

        let mut restored_blobs = 0u64;
        for idx in 0..archive.len() {
            let mut entry = archive
                .by_index(idx)
                .map_err(|e| CoreError::Storage(e.to_string()))?;
            let name = entry.name().to_string();
            if let Some(expected_hash) = name.strip_prefix("blobs/") {
                let mut bytes = Vec::new();
                entry.read_to_end(&mut bytes)?;
                let actual_hash = blake3_hex(&bytes);
                if actual_hash != expected_hash {
                    return Err(CoreError::Crypto(format!(
                        "blob integrity mismatch for {expected_hash}"
                    )));
                }
                cas.put(&bytes, "application/octet-stream", None, None)?;
                restored_blobs += 1;
            }
        }

        for group in &manifest.groups {
            store.upsert_group(group)?;
        }
        for item in &manifest.items {
            store.upsert_item_lww(item)?;
        }

        Ok(BackupInspectInfo {
            version: manifest.version,
            exported_at_ms: manifest.exported_at_ms,
            item_count: manifest.items.len() as u64,
            group_count: manifest.groups.len() as u64,
            blob_count: restored_blobs,
        })
    }
}

fn derive_key(password: &str, salt: &[u8]) -> CoreResult<[u8; 32]> {
    let mut key = [0u8; 32];
    Argon2::default()
        .hash_password_into(password.as_bytes(), salt, &mut key)
        .map_err(|e| CoreError::Crypto(format!("argon2 key derivation failed: {e}")))?;
    Ok(key)
}

#[cfg(test)]
mod tests {
    use super::*;
    use ecopaste_core_model::{new_id, ContentKind, HlcClock};
    use tempfile::tempdir;

    #[test]
    fn encrypted_backup_roundtrip_and_wrong_password_rejection() {
        let dir = tempdir().unwrap();
        let store1 = SqliteStore::open(dir.path().join("db1.sqlite")).unwrap();
        let cas1 = CasStore::open(dir.path().join("cas1")).unwrap();
        let clock = HlcClock::new("node-1");

        let blob = cas1
            .put(b"fake-png-bytes", "image/png", Some(10), Some(10))
            .unwrap();
        let item = ClipboardItem {
            id: new_id(),
            kind: ContentKind::Image,
            preview_text: "Image 10x10".to_string(),
            plain_text: None,
            html_blob: None,
            rtf_blob: None,
            image_blob: Some(blob.clone()),
            thumbnail_blob: None,
            file_paths: Vec::new(),
            content_hash: blob.hash.clone(),
            source_app: None,
            note: Some("design mockup".to_string()),
            ocr_text: None,
            pinned: true,
            favorited: false,
            group_id: None,
            char_count: 0,
            byte_size: blob.byte_size,
            created_at_ms: now_ms(),
            updated_at_ms: now_ms(),
            deleted_at_ms: None,
            hlc: clock.tick(),
        };
        store1.upsert_item(&item).unwrap();

        let backup_file = dir.path().join("out.ecopastebak");
        let exported =
            BackupService::export_encrypted(&store1, &cas1, "s3cr3t-pass", &backup_file).unwrap();
        assert_eq!(exported.item_count, 1);
        assert_eq!(exported.blob_count, 1);

        let store2 = SqliteStore::open(dir.path().join("db2.sqlite")).unwrap();
        let cas2 = CasStore::open(dir.path().join("cas2")).unwrap();

        assert!(
            BackupService::import_encrypted(&store2, &cas2, "wrong-pass", &backup_file).is_err()
        );

        let imported =
            BackupService::import_encrypted(&store2, &cas2, "s3cr3t-pass", &backup_file).unwrap();
        assert_eq!(imported.item_count, 1);
        assert_eq!(imported.blob_count, 1);
        assert_eq!(cas2.get(&blob.hash).unwrap(), b"fake-png-bytes");
        assert_eq!(
            store2.get_item(&item.id).unwrap().unwrap().note.as_deref(),
            Some("design mockup")
        );
    }
}
