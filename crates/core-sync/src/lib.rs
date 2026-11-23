//! End-to-End Encrypted (E2EE) incremental sync engine built on HLC + LWW + CAS.
//!
//! Remote transports never see plaintext clipboard contents or blobs: every delta
//! envelope and CAS object is encrypted client-side with XChaCha20-Poly1305.

use std::collections::HashMap;
use std::fs;
use std::path::{Path, PathBuf};

use argon2::Argon2;
use chacha20poly1305::aead::{Aead, KeyInit};
use chacha20poly1305::{XChaCha20Poly1305, XNonce};
use ecopaste_core_model::{
    blake3_hex, ClipboardItem, CoreError, CoreResult, HlcClock, HlcTimestamp,
};
use ecopaste_core_storage::{CasStore, SqliteStore};
use parking_lot::Mutex;
use rand::rngs::OsRng;
use rand::RngCore;
use serde::{Deserialize, Serialize};
use zeroize::Zeroize;

const NONCE_LEN: usize = 24;
const SYNC_KEY_SALT: &[u8; 16] = b"EcoPasteSyncV2!!";

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct EncryptedEnvelope {
    pub id: String,
    pub hlc: HlcTimestamp,
    pub nonce: [u8; NONCE_LEN],
    pub ciphertext: Vec<u8>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct SyncReport {
    pub pushed_items: u64,
    pub pulled_items: u64,
    pub uploaded_blobs: u64,
    pub downloaded_blobs: u64,
}

/// Pluggable zero-knowledge transport (Folder/iCloud Drive, WebDAV, S3, or custom server).
pub trait SyncTransport: Send + Sync {
    fn push_envelopes(&self, envelopes: Vec<EncryptedEnvelope>) -> CoreResult<()>;
    fn pull_envelopes(&self, since: Option<&HlcTimestamp>) -> CoreResult<Vec<EncryptedEnvelope>>;
    fn has_blob(&self, hash: &str) -> CoreResult<bool>;
    fn put_encrypted_blob(&self, hash: &str, bytes: &[u8]) -> CoreResult<()>;
    fn get_encrypted_blob(&self, hash: &str) -> CoreResult<Vec<u8>>;
}

/// Symmetric E2EE sync key derived from user passphrase (zeroized on Drop).
pub struct SyncKey {
    bytes: [u8; 32],
}

impl SyncKey {
    pub fn derive_from_passphrase(passphrase: &str) -> CoreResult<Self> {
        if passphrase.is_empty() {
            return Err(CoreError::InvalidInput(
                "sync passphrase cannot be empty".into(),
            ));
        }
        let mut bytes = [0u8; 32];
        Argon2::default()
            .hash_password_into(passphrase.as_bytes(), SYNC_KEY_SALT, &mut bytes)
            .map_err(|e| CoreError::Crypto(format!("sync key derivation failed: {e}")))?;
        Ok(Self { bytes })
    }

    pub fn encrypt(&self, plaintext: &[u8]) -> CoreResult<([u8; NONCE_LEN], Vec<u8>)> {
        let mut nonce = [0u8; NONCE_LEN];
        OsRng.fill_bytes(&mut nonce);
        let cipher = XChaCha20Poly1305::new((&self.bytes).into());
        let ciphertext = cipher
            .encrypt(XNonce::from_slice(&nonce), plaintext)
            .map_err(|_| CoreError::Crypto("sync encrypt failed".into()))?;
        Ok((nonce, ciphertext))
    }

    pub fn decrypt(&self, nonce: &[u8; NONCE_LEN], ciphertext: &[u8]) -> CoreResult<Vec<u8>> {
        let cipher = XChaCha20Poly1305::new((&self.bytes).into());
        cipher
            .decrypt(XNonce::from_slice(nonce), ciphertext)
            .map_err(|_| CoreError::Crypto("sync decrypt failed: key mismatch or tampered".into()))
    }
}

impl Drop for SyncKey {
    fn drop(&mut self) {
        self.bytes.zeroize();
    }
}

/// Coordinates bidirectional incremental E2EE sync between local storage and a `SyncTransport`.
pub struct SyncCoordinator;

impl SyncCoordinator {
    pub fn sync_once(
        store: &SqliteStore,
        cas: &CasStore,
        clock: &HlcClock,
        transport: &dyn SyncTransport,
        key: &SyncKey,
    ) -> CoreResult<SyncReport> {
        let mut report = SyncReport::default();

        // 1. Push local changes since last pushed HLC cursor.
        let last_push = load_cursor(store, "sync_last_push_hlc")?;
        let local_changes = store.list_items_changed_since(last_push.as_ref(), 500)?;
        let mut envelopes_to_push = Vec::with_capacity(local_changes.len());
        let mut max_pushed_hlc = last_push;

        for item in &local_changes {
            for blob_hash in referenced_hashes(item) {
                if !transport.has_blob(&blob_hash)? {
                    if let Ok(plain_bytes) = cas.get(&blob_hash) {
                        let (nonce, cipher) = key.encrypt(&plain_bytes)?;
                        let mut framed = Vec::with_capacity(NONCE_LEN + cipher.len());
                        framed.extend_from_slice(&nonce);
                        framed.extend_from_slice(&cipher);
                        transport.put_encrypted_blob(&blob_hash, &framed)?;
                        report.uploaded_blobs += 1;
                    }
                }
            }

            let json = serde_json::to_vec(item)?;
            let (nonce, ciphertext) = key.encrypt(&json)?;
            envelopes_to_push.push(EncryptedEnvelope {
                id: item.id.clone(),
                hlc: item.hlc.clone(),
                nonce,
                ciphertext,
            });
            max_pushed_hlc = Some(item.hlc.clone());
        }

        if !envelopes_to_push.is_empty() {
            report.pushed_items = envelopes_to_push.len() as u64;
            transport.push_envelopes(envelopes_to_push)?;
            if let Some(cursor) = max_pushed_hlc {
                save_cursor(store, "sync_last_push_hlc", &cursor)?;
            }
        }

        // 2. Pull remote envelopes since last pull cursor and merge via HLC LWW.
        let last_pull = load_cursor(store, "sync_last_pull_hlc")?;
        let remote_envelopes = transport.pull_envelopes(last_pull.as_ref())?;
        let mut max_pulled_hlc = last_pull;

        for env in remote_envelopes {
            let plain = key.decrypt(&env.nonce, &env.ciphertext)?;
            let item: ClipboardItem = serde_json::from_slice(&plain)?;
            clock.observe(&item.hlc);

            // Download missing CAS blobs before persisting metadata.
            for blob_hash in referenced_hashes(&item) {
                if !cas.exists(&blob_hash)? {
                    let framed = transport.get_encrypted_blob(&blob_hash)?;
                    if framed.len() < NONCE_LEN {
                        return Err(CoreError::Sync("corrupted encrypted remote blob".into()));
                    }
                    let mut nonce = [0u8; NONCE_LEN];
                    nonce.copy_from_slice(&framed[..NONCE_LEN]);
                    let raw_blob = key.decrypt(&nonce, &framed[NONCE_LEN..])?;
                    if blake3_hex(&raw_blob) != blob_hash {
                        return Err(CoreError::Crypto("remote blob hash mismatch".into()));
                    }
                    cas.put(&raw_blob, "application/octet-stream", None, None)?;
                    report.downloaded_blobs += 1;
                }
            }

            if store.upsert_item_lww(&item)? {
                report.pulled_items += 1;
            }
            if max_pulled_hlc
                .as_ref()
                .map(|c| env.hlc > *c)
                .unwrap_or(true)
            {
                max_pulled_hlc = Some(env.hlc);
            }
        }

        if let Some(cursor) = max_pulled_hlc {
            save_cursor(store, "sync_last_pull_hlc", &cursor)?;
        }

        Ok(report)
    }
}

fn referenced_hashes(item: &ClipboardItem) -> Vec<String> {
    [
        &item.html_blob,
        &item.rtf_blob,
        &item.image_blob,
        &item.thumbnail_blob,
    ]
    .into_iter()
    .flatten()
    .map(|b| b.hash.clone())
    .collect()
}

fn load_cursor(store: &SqliteStore, key: &str) -> CoreResult<Option<HlcTimestamp>> {
    match store.get_kv_value(key)? {
        Some(json) => Ok(Some(serde_json::from_str(&json)?)),
        None => Ok(None),
    }
}

fn save_cursor(store: &SqliteStore, key: &str, hlc: &HlcTimestamp) -> CoreResult<()> {
    store.set_kv_value(key, &serde_json::to_string(hlc)?)
}

/// Directory-backed zero-server transport (compatible with iCloud Drive, Dropbox, OneDrive, Syncthing).
pub struct DirectorySyncTransport {
    root: PathBuf,
}

impl DirectorySyncTransport {
    pub fn open(root: impl AsRef<Path>) -> CoreResult<Self> {
        let root = root.as_ref().to_path_buf();
        fs::create_dir_all(root.join("envelopes"))?;
        fs::create_dir_all(root.join("blobs"))?;
        Ok(Self { root })
    }
}

impl SyncTransport for DirectorySyncTransport {
    fn push_envelopes(&self, envelopes: Vec<EncryptedEnvelope>) -> CoreResult<()> {
        for env in envelopes {
            let file_name = format!(
                "{:020}_{:010}_{}_{}.json",
                env.hlc.physical_ms.max(0),
                env.hlc.logical,
                env.hlc.node_id,
                env.id
            );
            let target = self.root.join("envelopes").join(file_name);
            let bytes = serde_json::to_vec(&env)?;
            fs::write(target, bytes)?;
        }
        Ok(())
    }

    fn pull_envelopes(&self, since: Option<&HlcTimestamp>) -> CoreResult<Vec<EncryptedEnvelope>> {
        let mut out = Vec::new();
        for entry in fs::read_dir(self.root.join("envelopes"))? {
            let entry = entry?;
            if !entry.file_type()?.is_file() {
                continue;
            }
            let json = fs::read(entry.path())?;
            let env: EncryptedEnvelope = serde_json::from_slice(&json)?;
            if since.map(|s| env.hlc > *s).unwrap_or(true) {
                out.push(env);
            }
        }
        out.sort_by(|a, b| a.hlc.cmp(&b.hlc));
        Ok(out)
    }

    fn has_blob(&self, hash: &str) -> CoreResult<bool> {
        Ok(self.root.join("blobs").join(hash).exists())
    }

    fn put_encrypted_blob(&self, hash: &str, bytes: &[u8]) -> CoreResult<()> {
        fs::write(self.root.join("blobs").join(hash), bytes)?;
        Ok(())
    }

    fn get_encrypted_blob(&self, hash: &str) -> CoreResult<Vec<u8>> {
        Ok(fs::read(self.root.join("blobs").join(hash))?)
    }
}

/// Thread-safe in-memory transport useful for deterministic unit/integration tests.
#[derive(Default)]
pub struct InMemorySyncTransport {
    envelopes: Mutex<Vec<EncryptedEnvelope>>,
    blobs: Mutex<HashMap<String, Vec<u8>>>,
}

impl SyncTransport for InMemorySyncTransport {
    fn push_envelopes(&self, envelopes: Vec<EncryptedEnvelope>) -> CoreResult<()> {
        self.envelopes.lock().extend(envelopes);
        Ok(())
    }

    fn pull_envelopes(&self, since: Option<&HlcTimestamp>) -> CoreResult<Vec<EncryptedEnvelope>> {
        let mut out: Vec<EncryptedEnvelope> = self
            .envelopes
            .lock()
            .iter()
            .filter(|e| since.map(|s| e.hlc > *s).unwrap_or(true))
            .cloned()
            .collect();
        out.sort_by(|a, b| a.hlc.cmp(&b.hlc));
        Ok(out)
    }

    fn has_blob(&self, hash: &str) -> CoreResult<bool> {
        Ok(self.blobs.lock().contains_key(hash))
    }

    fn put_encrypted_blob(&self, hash: &str, bytes: &[u8]) -> CoreResult<()> {
        self.blobs.lock().insert(hash.to_string(), bytes.to_vec());
        Ok(())
    }

    fn get_encrypted_blob(&self, hash: &str) -> CoreResult<Vec<u8>> {
        self.blobs
            .lock()
            .get(hash)
            .cloned()
            .ok_or_else(|| CoreError::NotFound(format!("remote blob {hash} missing")))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use ecopaste_core_model::{new_id, now_ms, ContentKind};
    use tempfile::tempdir;

    #[test]
    fn two_devices_converge_via_e2ee_sync_including_cas_blobs() {
        let dir = tempdir().unwrap();
        let transport = DirectorySyncTransport::open(dir.path().join("cloud")).unwrap();
        let key = SyncKey::derive_from_passphrase("shared-secret").unwrap();

        let store_a = SqliteStore::open(dir.path().join("a.db")).unwrap();
        let cas_a = CasStore::open(dir.path().join("a_cas")).unwrap();
        let clock_a = HlcClock::new("mac-a");

        let store_b = SqliteStore::open(dir.path().join("b.db")).unwrap();
        let cas_b = CasStore::open(dir.path().join("b_cas")).unwrap();
        let clock_b = HlcClock::new("win-b");

        let img = cas_a
            .put(b"binary-image-data", "image/png", Some(4), Some(4))
            .unwrap();
        let item_a = ClipboardItem {
            id: new_id(),
            kind: ContentKind::Image,
            preview_text: "Screenshot".into(),
            plain_text: None,
            html_blob: None,
            rtf_blob: None,
            image_blob: Some(img.clone()),
            thumbnail_blob: None,
            file_paths: Vec::new(),
            content_hash: img.hash.clone(),
            source_app: None,
            note: Some("from mac".into()),
            ocr_text: None,
            pinned: false,
            favorited: true,
            group_id: None,
            char_count: 0,
            byte_size: img.byte_size,
            created_at_ms: now_ms(),
            updated_at_ms: now_ms(),
            deleted_at_ms: None,
            hlc: clock_a.tick(),
        };
        store_a.upsert_item(&item_a).unwrap();

        let r1 = SyncCoordinator::sync_once(&store_a, &cas_a, &clock_a, &transport, &key).unwrap();
        assert_eq!(r1.pushed_items, 1);
        assert_eq!(r1.uploaded_blobs, 1);

        let r2 = SyncCoordinator::sync_once(&store_b, &cas_b, &clock_b, &transport, &key).unwrap();
        assert_eq!(r2.pulled_items, 1);
        assert_eq!(r2.downloaded_blobs, 1);
        assert_eq!(cas_b.get(&img.hash).unwrap(), b"binary-image-data");
        assert_eq!(
            store_b
                .get_item(&item_a.id)
                .unwrap()
                .unwrap()
                .note
                .as_deref(),
            Some("from mac")
        );
    }
}
