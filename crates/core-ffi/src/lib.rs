//! Dual-export FFI boundary for native UI shells:
//! - UniFFI proc-macro exports -> idiomatic Swift bindings for macOS SwiftUI/AppKit
//! - Panic-safe C ABI (`c_abi`) -> strongly typed .NET 8 / WinUI 3 P/Invoke SDK

pub mod c_abi;

use std::sync::Arc;
use std::thread;

use ecopaste_core_actions::{ActionDescriptor, ActionOutput};
use ecopaste_core_engine::ClipboardEngine;
use ecopaste_core_model::{
    ClipboardGroup, ClipboardItem, ClipboardItemSummary, ContentKind, CoreError, SearchPage,
    SearchQuery, Settings, StorageStats,
};
use ecopaste_core_pipeline::IngestOutcome;
use ecopaste_core_storage::BackupInspectInfo;
use ecopaste_core_sync::SyncReport;
use parking_lot::Mutex;
use thiserror::Error;

uniffi::setup_scaffolding!();

#[derive(Debug, Error, uniffi::Error)]
pub enum FfiError {
    #[error("not found: {message}")]
    NotFound { message: String },
    #[error("invalid input: {message}")]
    InvalidInput { message: String },
    #[error("storage error: {message}")]
    Storage { message: String },
    #[error("crypto error: {message}")]
    Crypto { message: String },
    #[error("platform error: {message}")]
    Platform { message: String },
    #[error("internal error: {message}")]
    Internal { message: String },
}

impl From<CoreError> for FfiError {
    fn from(err: CoreError) -> Self {
        match err {
            CoreError::NotFound(message) => Self::NotFound { message },
            CoreError::InvalidInput(message) => Self::InvalidInput { message },
            CoreError::Storage(message) => Self::Storage { message },
            CoreError::Crypto(message) => Self::Crypto { message },
            CoreError::Platform(message) => Self::Platform { message },
            other => Self::Internal {
                message: other.to_string(),
            },
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, uniffi::Enum)]
pub enum FfiContentKind {
    Text,
    Html,
    Rtf,
    Image,
    File,
    Link,
    Color,
}

impl From<ContentKind> for FfiContentKind {
    fn from(k: ContentKind) -> Self {
        match k {
            ContentKind::Text => Self::Text,
            ContentKind::Html => Self::Html,
            ContentKind::Rtf => Self::Rtf,
            ContentKind::Image => Self::Image,
            ContentKind::File => Self::File,
            ContentKind::Link => Self::Link,
            ContentKind::Color => Self::Color,
        }
    }
}

impl From<FfiContentKind> for ContentKind {
    fn from(k: FfiContentKind) -> Self {
        match k {
            FfiContentKind::Text => Self::Text,
            FfiContentKind::Html => Self::Html,
            FfiContentKind::Rtf => Self::Rtf,
            FfiContentKind::Image => Self::Image,
            FfiContentKind::File => Self::File,
            FfiContentKind::Link => Self::Link,
            FfiContentKind::Color => Self::Color,
        }
    }
}

#[derive(Debug, Clone, uniffi::Record)]
pub struct FfiClipboardSummary {
    pub id: String,
    pub kind: FfiContentKind,
    pub preview_text: String,
    pub thumbnail_hash: Option<String>,
    pub image_width: Option<u32>,
    pub image_height: Option<u32>,
    pub file_count: u32,
    pub source_app_name: Option<String>,
    pub source_app_id: Option<String>,
    pub note: Option<String>,
    pub pinned: bool,
    pub favorited: bool,
    pub group_id: Option<String>,
    pub char_count: u64,
    pub byte_size: u64,
    pub created_at_ms: i64,
    pub updated_at_ms: i64,
}

impl From<ClipboardItemSummary> for FfiClipboardSummary {
    fn from(s: ClipboardItemSummary) -> Self {
        Self {
            id: s.id,
            kind: s.kind.into(),
            preview_text: s.preview_text,
            thumbnail_hash: s.thumbnail_hash,
            image_width: s.image_width,
            image_height: s.image_height,
            file_count: s.file_count,
            source_app_name: s.source_app_name,
            source_app_id: s.source_app_id,
            note: s.note,
            pinned: s.pinned,
            favorited: s.favorited,
            group_id: s.group_id,
            char_count: s.char_count,
            byte_size: s.byte_size,
            created_at_ms: s.created_at_ms,
            updated_at_ms: s.updated_at_ms,
        }
    }
}

#[derive(Debug, Clone, uniffi::Record)]
pub struct FfiClipboardDetail {
    pub id: String,
    pub kind: FfiContentKind,
    pub preview_text: String,
    pub plain_text: Option<String>,
    pub html_blob_hash: Option<String>,
    pub rtf_blob_hash: Option<String>,
    pub image_blob_hash: Option<String>,
    pub thumbnail_blob_hash: Option<String>,
    pub image_width: Option<u32>,
    pub image_height: Option<u32>,
    pub file_paths: Vec<String>,
    pub source_app_name: Option<String>,
    pub source_app_id: Option<String>,
    pub note: Option<String>,
    pub ocr_text: Option<String>,
    pub pinned: bool,
    pub favorited: bool,
    pub group_id: Option<String>,
    pub char_count: u64,
    pub byte_size: u64,
    pub created_at_ms: i64,
    pub updated_at_ms: i64,
}

impl From<ClipboardItem> for FfiClipboardDetail {
    fn from(item: ClipboardItem) -> Self {
        Self {
            id: item.id,
            kind: item.kind.into(),
            preview_text: item.preview_text,
            plain_text: item.plain_text,
            html_blob_hash: item.html_blob.map(|b| b.hash),
            rtf_blob_hash: item.rtf_blob.map(|b| b.hash),
            image_width: item.image_blob.as_ref().and_then(|b| b.width),
            image_height: item.image_blob.as_ref().and_then(|b| b.height),
            image_blob_hash: item.image_blob.map(|b| b.hash),
            thumbnail_blob_hash: item.thumbnail_blob.map(|b| b.hash),
            file_paths: item.file_paths,
            source_app_name: item.source_app.as_ref().map(|a| a.name.clone()),
            source_app_id: item.source_app.as_ref().map(|a| a.app_id.clone()),
            note: item.note,
            ocr_text: item.ocr_text,
            pinned: item.pinned,
            favorited: item.favorited,
            group_id: item.group_id,
            char_count: item.char_count,
            byte_size: item.byte_size,
            created_at_ms: item.created_at_ms,
            updated_at_ms: item.updated_at_ms,
        }
    }
}

#[derive(Debug, Clone, uniffi::Record)]
pub struct FfiSearchQuery {
    pub keyword: Option<String>,
    pub kind: Option<FfiContentKind>,
    pub group_id: Option<String>,
    pub source_app_id: Option<String>,
    pub only_favorited: bool,
    pub only_pinned: bool,
    pub limit: u32,
    pub offset: u32,
}

impl From<FfiSearchQuery> for SearchQuery {
    fn from(q: FfiSearchQuery) -> Self {
        Self {
            keyword: q.keyword,
            kind: q.kind.map(Into::into),
            group_id: q.group_id,
            source_app_id: q.source_app_id,
            only_favorited: q.only_favorited,
            only_pinned: q.only_pinned,
            limit: q.limit,
            offset: q.offset,
        }
    }
}

#[derive(Debug, Clone, uniffi::Record)]
pub struct FfiSearchPage {
    pub items: Vec<FfiClipboardSummary>,
    pub total: u64,
    pub has_more: bool,
}

impl From<SearchPage> for FfiSearchPage {
    fn from(p: SearchPage) -> Self {
        Self {
            items: p.items.into_iter().map(Into::into).collect(),
            total: p.total,
            has_more: p.has_more,
        }
    }
}

#[derive(Debug, Clone, uniffi::Record)]
pub struct FfiGroup {
    pub id: String,
    pub name: String,
    pub color: Option<String>,
    pub sort_order: i32,
}

impl From<ClipboardGroup> for FfiGroup {
    fn from(g: ClipboardGroup) -> Self {
        Self {
            id: g.id,
            name: g.name,
            color: g.color,
            sort_order: g.sort_order,
        }
    }
}

#[derive(Debug, Clone, uniffi::Record)]
pub struct FfiActionDescriptor {
    pub id: String,
    pub title: String,
    pub description: String,
    pub category: String,
}

impl From<ActionDescriptor> for FfiActionDescriptor {
    fn from(a: ActionDescriptor) -> Self {
        Self {
            id: a.id,
            title: a.title,
            description: a.description,
            category: a.category,
        }
    }
}

#[derive(Debug, Clone, uniffi::Record)]
pub struct FfiStorageStats {
    pub active_item_count: u64,
    pub pinned_item_count: u64,
    pub favorited_item_count: u64,
    pub db_size_bytes: u64,
    pub cas_blob_count: u64,
    pub cas_size_bytes: u64,
}

impl From<StorageStats> for FfiStorageStats {
    fn from(s: StorageStats) -> Self {
        Self {
            active_item_count: s.active_item_count,
            pinned_item_count: s.pinned_item_count,
            favorited_item_count: s.favorited_item_count,
            db_size_bytes: s.db_size_bytes,
            cas_blob_count: s.cas_blob_count,
            cas_size_bytes: s.cas_size_bytes,
        }
    }
}

#[derive(Debug, Clone, uniffi::Record)]
pub struct FfiBackupInfo {
    pub version: u8,
    pub exported_at_ms: i64,
    pub item_count: u64,
    pub group_count: u64,
    pub blob_count: u64,
}

impl From<BackupInspectInfo> for FfiBackupInfo {
    fn from(b: BackupInspectInfo) -> Self {
        Self {
            version: b.version,
            exported_at_ms: b.exported_at_ms,
            item_count: b.item_count,
            group_count: b.group_count,
            blob_count: b.blob_count,
        }
    }
}

#[derive(Debug, Clone, uniffi::Record)]
pub struct FfiSyncReport {
    pub pushed_items: u64,
    pub pulled_items: u64,
    pub uploaded_blobs: u64,
    pub downloaded_blobs: u64,
}

impl From<SyncReport> for FfiSyncReport {
    fn from(r: SyncReport) -> Self {
        Self {
            pushed_items: r.pushed_items,
            pulled_items: r.pulled_items,
            uploaded_blobs: r.uploaded_blobs,
            downloaded_blobs: r.downloaded_blobs,
        }
    }
}

/// Callback implemented by Swift UI shells to receive push events from the Rust Core Engine.
#[uniffi::export(callback_interface)]
pub trait FfiEventListener: Send + Sync {
    fn on_event(&self, event_json: String);
}

#[derive(uniffi::Object)]
pub struct EcoPasteCore {
    engine: Arc<ClipboardEngine>,
    listener_stop: Mutex<Option<tokio::sync::oneshot::Sender<()>>>,
}

#[uniffi::export]
impl EcoPasteCore {
    #[uniffi::constructor]
    pub fn new(data_dir: String) -> Result<Arc<Self>, FfiError> {
        let _ = tracing_subscriber::fmt()
            .with_env_filter(tracing_subscriber::EnvFilter::from_default_env())
            .try_init();
        let engine = ClipboardEngine::open(data_dir)?;
        Ok(Arc::new(Self {
            engine: Arc::new(engine),
            listener_stop: Mutex::new(None),
        }))
    }

    pub fn start_watching(&self) -> Result<(), FfiError> {
        self.engine.start_watching().map_err(Into::into)
    }

    pub fn stop_watching(&self) {
        self.engine.stop_watching();
    }

    pub fn subscribe_events(&self, listener: Box<dyn FfiEventListener>) {
        if let Some(prev) = self.listener_stop.lock().take() {
            let _ = prev.send(());
        }
        let mut rx = self.engine.subscribe_events();
        let (stop_tx, mut stop_rx) = tokio::sync::oneshot::channel::<()>();
        *self.listener_stop.lock() = Some(stop_tx);

        thread::Builder::new()
            .name("ecopaste-ffi-events".into())
            .spawn(move || loop {
                if stop_rx.try_recv().is_ok() {
                    break;
                }
                match rx.blocking_recv() {
                    Ok(ev) => {
                        if let Ok(json) = serde_json::to_string(&ev) {
                            listener.on_event(json);
                        }
                    }
                    Err(tokio::sync::broadcast::error::RecvError::Lagged(_)) => continue,
                    Err(tokio::sync::broadcast::error::RecvError::Closed) => break,
                }
            })
            .ok();
    }

    pub fn ingest_text(
        &self,
        text: String,
        source_app_name: Option<String>,
    ) -> Result<Option<FfiClipboardDetail>, FfiError> {
        match self.engine.ingest_text(text, source_app_name)? {
            IngestOutcome::Captured(item) | IngestOutcome::Deduplicated(item) => {
                Ok(Some(item.into()))
            }
            IngestOutcome::Skipped(_) => Ok(None),
        }
    }

    pub fn search(&self, query: FfiSearchQuery) -> Result<FfiSearchPage, FfiError> {
        self.engine
            .search(&query.into())
            .map(Into::into)
            .map_err(Into::into)
    }

    pub fn get_item(&self, id: String) -> Result<Option<FfiClipboardDetail>, FfiError> {
        self.engine
            .get_item(&id)
            .map(|opt| opt.map(Into::into))
            .map_err(Into::into)
    }

    pub fn read_blob(&self, hash: String) -> Result<Vec<u8>, FfiError> {
        self.engine.read_blob(&hash).map_err(Into::into)
    }

    pub fn copy_item(&self, id: String, plain_text_only: bool) -> Result<(), FfiError> {
        self.engine
            .copy_item(&id, plain_text_only)
            .map_err(Into::into)
    }

    pub fn paste_item(&self, id: String, plain_text_only: bool) -> Result<(), FfiError> {
        self.engine
            .paste_item(&id, plain_text_only)
            .map_err(Into::into)
    }

    pub fn toggle_pin(&self, id: String) -> Result<FfiClipboardDetail, FfiError> {
        self.engine
            .toggle_pin(&id)
            .map(Into::into)
            .map_err(Into::into)
    }

    pub fn toggle_favorite(&self, id: String) -> Result<FfiClipboardDetail, FfiError> {
        self.engine
            .toggle_favorite(&id)
            .map(Into::into)
            .map_err(Into::into)
    }

    pub fn update_note(
        &self,
        id: String,
        note: Option<String>,
    ) -> Result<FfiClipboardDetail, FfiError> {
        self.engine
            .update_note(&id, note)
            .map(Into::into)
            .map_err(Into::into)
    }

    pub fn assign_group(
        &self,
        id: String,
        group_id: Option<String>,
    ) -> Result<FfiClipboardDetail, FfiError> {
        self.engine
            .assign_group(&id, group_id)
            .map(Into::into)
            .map_err(Into::into)
    }

    pub fn delete_item(&self, id: String) -> Result<bool, FfiError> {
        self.engine.delete_item(&id).map_err(Into::into)
    }

    pub fn clear_history(&self) -> Result<u64, FfiError> {
        self.engine.clear_history().map_err(Into::into)
    }

    pub fn list_groups(&self) -> Result<Vec<FfiGroup>, FfiError> {
        Ok(self
            .engine
            .list_groups()?
            .into_iter()
            .map(Into::into)
            .collect())
    }

    pub fn create_group(&self, name: String, color: Option<String>) -> Result<FfiGroup, FfiError> {
        self.engine
            .create_group(name, color)
            .map(Into::into)
            .map_err(Into::into)
    }

    pub fn delete_group(&self, id: String) -> Result<bool, FfiError> {
        self.engine.delete_group(&id).map_err(Into::into)
    }

    pub fn list_actions(&self, item_id: String) -> Result<Vec<FfiActionDescriptor>, FfiError> {
        Ok(self
            .engine
            .list_actions(&item_id)?
            .into_iter()
            .map(Into::into)
            .collect())
    }

    pub fn run_action(
        &self,
        item_id: String,
        action_id: String,
        copy_result: bool,
    ) -> Result<String, FfiError> {
        let output = self.engine.run_action(&item_id, &action_id, copy_result)?;
        Ok(match output {
            ActionOutput::TransformedText { text } => text,
            ActionOutput::OpenUrl { url } => url,
        })
    }

    pub fn get_settings_json(&self) -> Result<String, FfiError> {
        serde_json::to_string(&self.engine.get_settings()).map_err(|e| FfiError::Internal {
            message: e.to_string(),
        })
    }

    pub fn update_settings_json(&self, settings_json: String) -> Result<String, FfiError> {
        let parsed: Settings =
            serde_json::from_str(&settings_json).map_err(|e| FfiError::InvalidInput {
                message: e.to_string(),
            })?;
        let saved = self.engine.update_settings(parsed)?;
        serde_json::to_string(&saved).map_err(|e| FfiError::Internal {
            message: e.to_string(),
        })
    }

    pub fn export_backup(
        &self,
        output_path: String,
        password: String,
    ) -> Result<FfiBackupInfo, FfiError> {
        self.engine
            .export_backup(output_path, &password)
            .map(Into::into)
            .map_err(Into::into)
    }

    pub fn import_backup(
        &self,
        input_path: String,
        password: String,
    ) -> Result<FfiBackupInfo, FfiError> {
        self.engine
            .import_backup(input_path, &password)
            .map(Into::into)
            .map_err(Into::into)
    }

    pub fn sync_with_directory(
        &self,
        sync_dir: String,
        passphrase: String,
    ) -> Result<FfiSyncReport, FfiError> {
        self.engine
            .sync_with_directory(sync_dir, &passphrase)
            .map(Into::into)
            .map_err(Into::into)
    }

    pub fn run_cas_gc(&self) -> Result<u64, FfiError> {
        let (_count, freed_bytes) = self.engine.run_cas_gc()?;
        Ok(freed_bytes)
    }

    pub fn storage_stats(&self) -> Result<FfiStorageStats, FfiError> {
        self.engine
            .storage_stats()
            .map(Into::into)
            .map_err(Into::into)
    }
}
