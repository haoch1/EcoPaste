//! Application facade (`ClipboardEngine`) orchestrating storage, search, capture pipeline,
//! transform actions, E2EE sync, and OS platform services behind a single UI-agnostic API.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use std::time::Duration;

use ecopaste_core_actions::{ActionDescriptor, ActionOutput, ActionRegistry};
use ecopaste_core_model::{
    new_id, now_ms, ClipboardGroup, ClipboardItem, CoreError, CoreResult, EngineEvent, HlcClock,
    IncomingPayload, SearchPage, SearchQuery, Settings, SourceApp, StorageStats,
};
use ecopaste_core_pipeline::{
    compute_image_content_hash, compute_text_content_hash, spawn_enrichment_worker,
    CapturePipeline, IngestOutcome, SelfWriteGuard,
};
use ecopaste_core_storage::{BackupInspectInfo, BackupService, CasStore, SqliteStore};
use ecopaste_core_sync::{DirectorySyncTransport, SyncCoordinator, SyncKey, SyncReport};
use ecopaste_platform_api::{OutgoingClipboardWrite, PlatformServices};
use parking_lot::{Mutex, RwLock};
use tokio::runtime::Runtime;
use tokio::sync::broadcast;
use tracing::{debug, info, warn};

pub struct ClipboardEngine {
    data_dir: PathBuf,
    store: Arc<SqliteStore>,
    cas: Arc<CasStore>,
    clock: Arc<HlcClock>,
    settings: Arc<RwLock<Settings>>,
    guard: Arc<SelfWriteGuard>,
    pipeline: Arc<CapturePipeline>,
    actions: Arc<ActionRegistry>,
    platform: PlatformServices,
    events: broadcast::Sender<EngineEvent>,
    watching: Arc<AtomicBool>,
    watcher_task: Mutex<Option<tokio::task::JoinHandle<()>>>,
    _enrich_task: tokio::task::JoinHandle<()>,
    runtime: Runtime,
}

impl ClipboardEngine {
    /// Open or initialize the engine in `data_dir` using the native platform services
    /// for the current operating system.
    pub fn open(data_dir: impl AsRef<Path>) -> CoreResult<Self> {
        let platform = default_platform_services();
        Self::open_with_platform(data_dir, platform)
    }

    /// Open the engine with explicitly injected platform services (ideal for testing).
    pub fn open_with_platform(
        data_dir: impl AsRef<Path>,
        platform: PlatformServices,
    ) -> CoreResult<Self> {
        let data_dir = data_dir.as_ref().to_path_buf();
        std::fs::create_dir_all(&data_dir)?;

        let store = Arc::new(SqliteStore::open(data_dir.join("ecopaste.db"))?);
        let cas = Arc::new(CasStore::open(data_dir.join("cas"))?);
        let device_id = store.get_or_create_device_id()?;
        let clock = Arc::new(HlcClock::new(device_id));
        let settings = Arc::new(RwLock::new(store.load_settings()?));
        let guard = Arc::new(SelfWriteGuard::default());
        let (events, _) = broadcast::channel(256);

        let (pipeline, enrich_rx) = CapturePipeline::new(
            store.clone(),
            cas.clone(),
            clock.clone(),
            guard.clone(),
            events.clone(),
        );
        let pipeline = Arc::new(pipeline);
        let actions = Arc::new(ActionRegistry::with_builtins());

        let runtime = tokio::runtime::Builder::new_multi_thread()
            .worker_threads(2)
            .thread_name("ecopaste-core")
            .enable_all()
            .build()
            .map_err(|e| CoreError::Platform(format!("failed to create tokio runtime: {e}")))?;

        let enrich_task = {
            let _enter = runtime.enter();
            spawn_enrichment_worker(
                enrich_rx,
                store.clone(),
                cas.clone(),
                clock.clone(),
                platform.ocr.clone(),
                events.clone(),
            )
        };

        info!(dir = %data_dir.display(), "EcoPaste core engine initialized");

        Ok(Self {
            data_dir,
            store,
            cas,
            clock,
            settings,
            guard,
            pipeline,
            actions,
            platform,
            events,
            watching: Arc::new(AtomicBool::new(false)),
            watcher_task: Mutex::new(None),
            _enrich_task: enrich_task,
            runtime,
        })
    }

    pub fn data_dir(&self) -> &Path {
        &self.data_dir
    }

    pub fn subscribe_events(&self) -> broadcast::Receiver<EngineEvent> {
        self.events.subscribe()
    }

    /// Start background OS clipboard monitoring using zero-allocation `change_count` gating.
    pub fn start_watching(&self) -> CoreResult<()> {
        if self.watching.swap(true, Ordering::SeqCst) {
            return Ok(());
        }

        let watching = self.watching.clone();
        let platform = self.platform.clone();
        let pipeline = self.pipeline.clone();
        let settings = self.settings.clone();
        let guard = self.guard.clone();

        let handle = self.runtime.spawn(async move {
            let mut last_change_count = platform.clipboard.change_count();
            let mut last_fallback_hash: Option<String> = None;
            let mut interval = tokio::time::interval(Duration::from_millis(250));
            interval.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);

            while watching.load(Ordering::SeqCst) {
                interval.tick().await;
                let current_count = platform.clipboard.change_count();
                if current_count.is_some() && current_count == last_change_count {
                    continue;
                }
                last_change_count = current_count;
                if let Some(seq) = current_count {
                    if guard.consume_change_count(seq) {
                        continue;
                    }
                }

                let p = platform.clone();
                let read_res =
                    tokio::task::spawn_blocking(move || p.clipboard.read_clipboard()).await;

                let payload = match read_res {
                    Ok(Ok(Some(p))) => p,
                    Ok(Ok(None)) => continue,
                    Ok(Err(err)) => {
                        debug!(%err, "clipboard read returned error");
                        continue;
                    }
                    Err(err) => {
                        warn!(%err, "clipboard read task join error");
                        continue;
                    }
                };

                // When OS has no monotonic change_count (e.g. generic Linux), deduplicate consecutive polls.
                if current_count.is_none() {
                    let hash = ecopaste_core_pipeline::compute_payload_hash(&payload);
                    if last_fallback_hash.as_deref() == Some(hash.as_str()) {
                        continue;
                    }
                    last_fallback_hash = Some(hash);
                }

                let snapshot = settings.read().clone();
                if let Err(err) = pipeline.ingest(payload, &snapshot) {
                    warn!(%err, "clipboard ingest failed");
                }
            }
        });

        *self.watcher_task.lock() = Some(handle);
        Ok(())
    }

    pub fn stop_watching(&self) {
        self.watching.store(false, Ordering::SeqCst);
        if let Some(handle) = self.watcher_task.lock().take() {
            handle.abort();
        }
    }

    pub fn is_watching(&self) -> bool {
        self.watching.load(Ordering::SeqCst)
    }

    /// Manually capture a raw payload through the full pipeline (useful for tests or external triggers).
    pub fn ingest_payload(&self, payload: IncomingPayload) -> CoreResult<IngestOutcome> {
        let snapshot = self.settings.read().clone();
        self.pipeline.ingest(payload, &snapshot)
    }

    /// Convenience helper to capture a plain text snippet directly.
    pub fn ingest_text(
        &self,
        text: impl Into<String>,
        source_app_name: Option<String>,
    ) -> CoreResult<IngestOutcome> {
        let mut payload = IncomingPayload::text(text);
        if let Some(name) = source_app_name {
            payload.source_app = Some(SourceApp {
                app_id: name.clone(),
                name,
                process_path: None,
            });
        }
        self.ingest_payload(payload)
    }

    pub fn search(&self, query: &SearchQuery) -> CoreResult<SearchPage> {
        self.store.query_items(query)
    }

    pub fn get_item(&self, id: &str) -> CoreResult<Option<ClipboardItem>> {
        self.store.get_item(id)
    }

    pub fn read_blob(&self, hash: &str) -> CoreResult<Vec<u8>> {
        self.cas.get(hash)
    }

    pub fn blob_path(&self, hash: &str) -> CoreResult<PathBuf> {
        self.cas.blob_path(hash)
    }

    /// Write an item back to the OS clipboard while suppressing the watcher echo.
    pub fn copy_item(&self, id: &str, plain_text_only: bool) -> CoreResult<()> {
        let item = self
            .store
            .get_item(id)?
            .filter(|item| item.deleted_at_ms.is_none())
            .ok_or_else(|| CoreError::NotFound(format!("clipboard item {id} not found")))?;

        let plain_text = item.plain_text.filter(|text| !text.is_empty());
        if plain_text_only {
            let text = plain_text.ok_or(CoreError::NoPlainText)?;
            self.guard.suppress_once(compute_text_content_hash(&text));
            self.platform
                .clipboard
                .write_clipboard(&OutgoingClipboardWrite {
                    plain_text: Some(text),
                    plain_text_only: true,
                    ..Default::default()
                })?;
            if let Some(seq) = self.platform.clipboard.change_count() {
                self.guard.suppress_change_count(seq);
            }
            return Ok(());
        }

        let html = match &item.html_blob {
            Some(b) => self
                .cas
                .get(&b.hash)
                .ok()
                .and_then(|v| String::from_utf8(v).ok())
                .filter(|text| !text.is_empty()),
            _ => None,
        };
        let rtf = match &item.rtf_blob {
            Some(b) => self
                .cas
                .get(&b.hash)
                .ok()
                .and_then(|v| String::from_utf8(v).ok())
                .filter(|text| !text.is_empty()),
            _ => None,
        };
        let image_png_bytes = match &item.image_blob {
            Some(b) => self.cas.get(&b.hash).ok().filter(|bytes| !bytes.is_empty()),
            _ => None,
        };

        if plain_text.is_none()
            && html.is_none()
            && rtf.is_none()
            && image_png_bytes.is_none()
            && item.file_paths.is_empty()
        {
            return Err(CoreError::NoClipboardContent);
        }

        // Suppress echo before writing to OS clipboard.
        if let Some(img) = &image_png_bytes {
            self.guard.suppress_once(compute_image_content_hash(img));
        } else {
            self.guard.suppress_once(item.content_hash);
        }

        let write_req = OutgoingClipboardWrite {
            plain_text,
            html,
            rtf,
            image_png_bytes,
            file_paths: item.file_paths,
            plain_text_only: false,
        };
        self.platform.clipboard.write_clipboard(&write_req)?;
        if let Some(seq) = self.platform.clipboard.change_count() {
            self.guard.suppress_change_count(seq);
        }
        Ok(())
    }

    /// Inject an OS-native paste command into the currently focused application.
    pub fn trigger_paste(&self) -> CoreResult<()> {
        self.platform.input.trigger_paste()
    }

    /// Copy an item to the OS clipboard and inject an OS-native paste command.
    pub fn paste_item(&self, id: &str, plain_text_only: bool) -> CoreResult<()> {
        self.copy_item(id, plain_text_only)?;
        self.trigger_paste()
    }

    pub fn toggle_pin(&self, id: &str) -> CoreResult<ClipboardItem> {
        self.edit_active_item(id, |item| item.pinned = !item.pinned)
    }

    pub fn toggle_favorite(&self, id: &str) -> CoreResult<ClipboardItem> {
        self.edit_active_item(id, |item| item.favorited = !item.favorited)
    }

    pub fn update_note(&self, id: &str, note: Option<String>) -> CoreResult<ClipboardItem> {
        let note = note
            .as_deref()
            .map(str::trim)
            .filter(|text| !text.is_empty())
            .map(str::to_owned);
        self.edit_active_item(id, |item| item.note = note)
    }

    pub fn assign_group(&self, id: &str, group_id: Option<String>) -> CoreResult<ClipboardItem> {
        self.edit_active_item(id, |item| item.group_id = group_id)
    }

    fn edit_active_item(
        &self,
        id: &str,
        edit: impl FnOnce(&mut ClipboardItem),
    ) -> CoreResult<ClipboardItem> {
        let item = self
            .store
            .update_active_item(id, |item| {
                edit(item);
                item.updated_at_ms = now_ms();
                item.hlc = self.clock.tick();
                true
            })?
            .ok_or_else(|| CoreError::NotFound(format!("active clipboard item {id} not found")))?;
        let _ = self.events.send(EngineEvent::ItemUpdated {
            item: item.to_summary(),
        });
        Ok(item)
    }

    pub fn delete_item(&self, id: &str) -> CoreResult<bool> {
        let hlc = self.clock.tick();
        let deleted = self.store.soft_delete_item(id, &hlc)?;
        if deleted {
            let _ = self
                .events
                .send(EngineEvent::ItemDeleted { id: id.to_string() });
        }
        Ok(deleted)
    }

    pub fn clear_history(&self) -> CoreResult<u64> {
        let clock = &self.clock;
        let count = self.store.clear_unpinned_items(|| clock.tick())?;
        let _ = self.events.send(EngineEvent::ItemsCleared {
            deleted_count: count,
        });
        Ok(count)
    }

    pub fn list_groups(&self) -> CoreResult<Vec<ClipboardGroup>> {
        self.store.list_groups()
    }

    pub fn create_group(&self, name: String, color: Option<String>) -> CoreResult<ClipboardGroup> {
        let trimmed = name.trim();
        if trimmed.is_empty() {
            return Err(CoreError::InvalidInput(
                "group name must not be empty".into(),
            ));
        }
        let now = now_ms();
        let existing = self.store.list_groups()?;
        let group = ClipboardGroup {
            id: new_id(),
            name: trimmed.to_string(),
            color,
            sort_order: existing.len() as i32,
            created_at_ms: now,
            updated_at_ms: now,
            deleted_at_ms: None,
            hlc: self.clock.tick(),
        };
        self.store.upsert_group(&group)?;
        Ok(group)
    }

    pub fn delete_group(&self, id: &str) -> CoreResult<bool> {
        let hlc = self.clock.tick();
        self.store.soft_delete_group(id, &hlc)
    }

    pub fn list_actions(&self, item_id: &str) -> CoreResult<Vec<ActionDescriptor>> {
        let item = self
            .store
            .get_item(item_id)?
            .ok_or_else(|| CoreError::NotFound(format!("clipboard item {item_id} not found")))?;
        Ok(self.actions.applicable_actions(&item))
    }

    pub fn run_action(
        &self,
        item_id: &str,
        action_id: &str,
        copy_result: bool,
    ) -> CoreResult<ActionOutput> {
        let item = self
            .store
            .get_item(item_id)?
            .ok_or_else(|| CoreError::NotFound(format!("clipboard item {item_id} not found")))?;
        let output = self.actions.execute(action_id, &item)?;
        if copy_result {
            if let ActionOutput::TransformedText { text } = &output {
                self.guard.suppress_once(compute_text_content_hash(text));
                self.platform
                    .clipboard
                    .write_clipboard(&OutgoingClipboardWrite {
                        plain_text: Some(text.clone()),
                        plain_text_only: true,
                        ..Default::default()
                    })?;
            }
        }
        Ok(output)
    }

    pub fn get_settings(&self) -> Settings {
        self.settings.read().clone()
    }

    pub fn update_settings(&self, new_settings: Settings) -> CoreResult<Settings> {
        self.store.save_settings(&new_settings)?;
        *self.settings.write() = new_settings.clone();
        let _ = self.events.send(EngineEvent::SettingsUpdated {
            settings: new_settings.clone(),
        });
        Ok(new_settings)
    }

    pub fn export_backup(
        &self,
        output_path: impl AsRef<Path>,
        password: &str,
    ) -> CoreResult<BackupInspectInfo> {
        BackupService::export_encrypted(&self.store, &self.cas, password, output_path)
    }

    pub fn import_backup(
        &self,
        input_path: impl AsRef<Path>,
        password: &str,
    ) -> CoreResult<BackupInspectInfo> {
        BackupService::import_encrypted(&self.store, &self.cas, password, input_path)
    }

    pub fn sync_with_directory(
        &self,
        sync_dir: impl AsRef<Path>,
        passphrase: &str,
    ) -> CoreResult<SyncReport> {
        let transport = DirectorySyncTransport::open(sync_dir)?;
        let key = SyncKey::derive_from_passphrase(passphrase)?;
        let report =
            SyncCoordinator::sync_once(&self.store, &self.cas, &self.clock, &transport, &key)?;
        let _ = self.events.send(EngineEvent::SyncCompleted {
            pushed: report.pushed_items,
            pulled: report.pulled_items,
        });
        Ok(report)
    }

    pub fn run_cas_gc(&self) -> CoreResult<(u64, u64)> {
        let live = self.store.all_referenced_blob_hashes()?;
        self.cas.gc(&live)
    }

    pub fn storage_stats(&self) -> CoreResult<StorageStats> {
        self.store.stats(&self.cas)
    }
}

impl Drop for ClipboardEngine {
    fn drop(&mut self) {
        self.stop_watching();
    }
}

fn default_platform_services() -> PlatformServices {
    #[cfg(target_os = "windows")]
    {
        ecopaste_platform_windows::WindowsPlatform::build_services()
    }
    #[cfg(not(target_os = "windows"))]
    {
        ecopaste_platform_api::MockPlatform::new().into_services()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use ecopaste_platform_api::MockPlatform;
    use tempfile::tempdir;

    #[test]
    fn plain_text_paste_of_file_leaves_the_clipboard_untouched() {
        let dir = tempdir().unwrap();
        let mock = MockPlatform::new();
        let engine = ClipboardEngine::open_with_platform(dir.path(), mock.into_services()).unwrap();
        let IngestOutcome::Captured(text) = engine.ingest_text("old text", None).unwrap() else {
            panic!("expected captured text");
        };
        engine.copy_item(&text.id, true).unwrap();
        let previous_write = mock.last_written().unwrap();
        assert_eq!(previous_write.plain_text.as_deref(), Some("old text"));

        let IngestOutcome::Captured(file) = engine
            .ingest_payload(IncomingPayload {
                plain_text: None,
                file_paths: vec!["example.txt".into()],
                ..IncomingPayload::text("")
            })
            .unwrap()
        else {
            panic!("expected captured file");
        };
        assert!(matches!(
            engine.paste_item(&file.id, true),
            Err(CoreError::NoPlainText)
        ));
        assert_eq!(mock.last_written(), Some(previous_write));
        assert_eq!(mock.paste_count(), 0);

        engine.paste_item(&file.id, false).unwrap();
        assert_eq!(mock.last_written().unwrap().file_paths, file.file_paths);
        assert_eq!(mock.paste_count(), 1);
    }

    #[test]
    fn paste_of_missing_rich_content_does_not_inject_a_keystroke() {
        let dir = tempdir().unwrap();
        let mock = MockPlatform::new();
        let engine = ClipboardEngine::open_with_platform(dir.path(), mock.into_services()).unwrap();
        let IngestOutcome::Captured(item) = engine
            .ingest_payload(IncomingPayload {
                html: Some("<b>rich text only</b>".into()),
                ..IncomingPayload::text("")
            })
            .unwrap()
        else {
            panic!("expected captured HTML");
        };
        engine.copy_item(&item.id, false).unwrap();
        let previous_write = mock.last_written().unwrap();
        let blob = item.html_blob.unwrap();
        std::fs::remove_file(engine.blob_path(&blob.hash).unwrap()).unwrap();

        assert!(matches!(
            engine.paste_item(&item.id, false),
            Err(CoreError::NoClipboardContent)
        ));
        assert_eq!(mock.last_written(), Some(previous_write));
        assert_eq!(mock.paste_count(), 0);
    }

    #[test]
    fn deleted_items_cannot_be_pasted() {
        let dir = tempdir().unwrap();
        let mock = MockPlatform::new();
        let engine = ClipboardEngine::open_with_platform(dir.path(), mock.into_services()).unwrap();
        let IngestOutcome::Captured(item) = engine.ingest_text("deleted text", None).unwrap()
        else {
            panic!("expected captured text");
        };
        assert!(engine.delete_item(&item.id).unwrap());

        assert!(matches!(
            engine.paste_item(&item.id, false),
            Err(CoreError::NotFound(_))
        ));
        assert!(mock.last_written().is_none());
        assert_eq!(mock.paste_count(), 0);
    }

    #[test]
    fn capture_search_actions_and_update_metadata() {
        let dir = tempdir().unwrap();
        let mock = MockPlatform::new();
        let engine = ClipboardEngine::open_with_platform(dir.path(), mock.into_services()).unwrap();

        let outcome = engine
            .ingest_text(
                r#"{"project":"剪贴板重构","arch":"rust-core"}"#,
                Some("VSCode".into()),
            )
            .unwrap();
        let IngestOutcome::Captured(item) = outcome else {
            panic!("expected captured item");
        };

        // Search via Pinyin initials ("jtb") and single Chinese character ("剪").
        let page = engine
            .search(&SearchQuery {
                keyword: Some("jtb".into()),
                ..Default::default()
            })
            .unwrap();
        assert_eq!(page.total, 1);
        assert_eq!(page.items[0].id, item.id);

        // Execute Format JSON transform action and copy result.
        let actions = engine.list_actions(&item.id).unwrap();
        assert!(actions.iter().any(|a| a.id == "format_json"));
        let res = engine.run_action(&item.id, "format_json", true).unwrap();
        assert!(matches!(res, ActionOutput::TransformedText { text } if text.contains('\n')));
        assert!(mock.last_written().is_some());

        // Paste item triggers platform clipboard write + paste injection.
        engine.paste_item(&item.id, false).unwrap();
        assert_eq!(mock.paste_count(), 1);

        // Pin & note.
        let pinned = engine.toggle_pin(&item.id).unwrap();
        assert!(pinned.pinned);
        let noted = engine
            .update_note(&item.id, Some("核心 JSON 配置".into()))
            .unwrap();
        assert_eq!(noted.note.as_deref(), Some("核心 JSON 配置"));
        assert!(noted.pinned);
        let favorite = engine.toggle_favorite(&item.id).unwrap();
        assert!(favorite.favorited && favorite.pinned);
        assert_eq!(favorite.note, noted.note);

        // Clear history must preserve pinned item.
        let cleared = engine.clear_history().unwrap();
        assert_eq!(cleared, 0);
        assert_eq!(engine.storage_stats().unwrap().active_item_count, 1);

        assert!(engine.delete_item(&item.id).unwrap());
        assert!(matches!(
            engine.toggle_pin(&item.id),
            Err(CoreError::NotFound(_))
        ));
        assert_eq!(engine.storage_stats().unwrap().active_item_count, 0);
    }
}
