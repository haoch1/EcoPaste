//! Two-stage clipboard capture & enrichment pipeline:
//! 1. Hot-path synchronous ingest (< 10ms): privacy guard, self-write suppression,
//!    type detection, BLAKE3 deduplication, CAS offload, and SQLite commit.
//! 2. Background async worker: thumbnail generation, native OCR extraction,
//!    and retention cleanup without blocking UI or clipboard feel.

use std::io::Cursor;
use std::sync::{Arc, OnceLock};

use ecopaste_core_model::{
    blake3_hex, new_id, now_ms, ClipboardItem, ContentKind, CoreResult, EngineEvent, HlcClock,
    IncomingPayload, Settings,
};
use ecopaste_core_storage::{CasStore, SqliteStore};
use ecopaste_platform_api::OcrProvider;
use image::ImageFormat;
use parking_lot::Mutex;
use regex::Regex;
use tokio::sync::{broadcast, mpsc};
use tracing::{debug, warn};

const MAX_PREVIEW_CHARS: usize = 240;
const THUMB_MAX_DIM: u32 = 320;

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum IngestOutcome {
    Captured(ClipboardItem),
    Deduplicated(ClipboardItem),
    Skipped(SkipReason),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum SkipReason {
    Empty,
    Concealed,
    Transient,
    IgnoredApp(String),
    ExceedsSizeLimit,
    SelfWriteSuppressed,
}

#[derive(Debug, Clone)]
pub struct EnrichmentJob {
    pub item_id: String,
    pub image_blob_hash: String,
}

/// Suppresses capture echoes triggered by EcoPaste writing back to the OS clipboard.
#[derive(Default)]
pub struct SelfWriteGuard {
    suppressed_hashes: Mutex<Vec<String>>,
    suppressed_change_counts: Mutex<Vec<i64>>,
}

impl SelfWriteGuard {
    pub fn suppress_once(&self, content_hash: String) {
        let mut guard = self.suppressed_hashes.lock();
        if guard.len() > 16 {
            guard.clear();
        }
        guard.push(content_hash);
    }

    pub fn consume_if_suppressed(&self, content_hash: &str) -> bool {
        let mut guard = self.suppressed_hashes.lock();
        if let Some(pos) = guard.iter().position(|h| h == content_hash) {
            guard.remove(pos);
            return true;
        }
        false
    }

    pub fn suppress_change_count(&self, change_count: i64) {
        let mut guard = self.suppressed_change_counts.lock();
        if guard.len() > 16 {
            guard.clear();
        }
        if !guard.contains(&change_count) {
            guard.push(change_count);
        }
    }

    pub fn consume_change_count(&self, change_count: i64) -> bool {
        let mut guard = self.suppressed_change_counts.lock();
        if let Some(pos) = guard.iter().position(|&seq| seq == change_count) {
            guard.remove(pos);
            return true;
        }
        false
    }
}

pub struct CapturePipeline {
    store: Arc<SqliteStore>,
    cas: Arc<CasStore>,
    clock: Arc<HlcClock>,
    guard: Arc<SelfWriteGuard>,
    events: broadcast::Sender<EngineEvent>,
    enrich_tx: mpsc::UnboundedSender<EnrichmentJob>,
}

impl CapturePipeline {
    pub fn new(
        store: Arc<SqliteStore>,
        cas: Arc<CasStore>,
        clock: Arc<HlcClock>,
        guard: Arc<SelfWriteGuard>,
        events: broadcast::Sender<EngineEvent>,
    ) -> (Self, mpsc::UnboundedReceiver<EnrichmentJob>) {
        let (enrich_tx, enrich_rx) = mpsc::unbounded_channel();
        let pipeline = Self {
            store,
            cas,
            clock,
            guard,
            events,
            enrich_tx,
        };
        (pipeline, enrich_rx)
    }

    /// Execute the fast-path ingest for an incoming clipboard snapshot.
    pub fn ingest(
        &self,
        payload: IncomingPayload,
        settings: &Settings,
    ) -> CoreResult<IngestOutcome> {
        if let Some(reason) = check_privacy_and_limits(&payload, settings) {
            debug!(?reason, "clipboard payload skipped by privacy/limit filter");
            return Ok(IngestOutcome::Skipped(reason));
        }

        let content_hash = compute_payload_hash(&payload);
        if self.guard.consume_if_suppressed(&content_hash) {
            return Ok(IngestOutcome::Skipped(SkipReason::SelfWriteSuppressed));
        }

        let now = now_ms();
        if settings.retention.deduplicate {
            if let Some(existing) = self.store.find_active_by_content_hash(&content_hash)? {
                if let Some(updated) = self.store.update_active_item(&existing.id, |item| {
                    item.updated_at_ms = now_ms();
                    item.hlc = self.clock.tick();
                    if payload.source_app.is_some() {
                        item.source_app.clone_from(&payload.source_app);
                    }
                    true
                })? {
                    let _ = self.events.send(EngineEvent::ItemUpdated {
                        item: updated.to_summary(),
                    });
                    return Ok(IngestOutcome::Deduplicated(updated));
                }
            }
        }

        let kind = detect_content_kind(&payload);
        let html_blob = match payload.html.as_deref() {
            Some(html) if !html.is_empty() => {
                Some(self.cas.put(html.as_bytes(), "text/html", None, None)?)
            }
            _ => None,
        };
        let rtf_blob = match payload.rtf.as_deref() {
            Some(rtf) if !rtf.is_empty() => {
                Some(
                    self.cas
                        .put(rtf.as_bytes(), "application/rtf", None, None)?,
                )
            }
            _ => None,
        };
        let image_blob = match payload.image_bytes.as_deref() {
            Some(bytes) if !bytes.is_empty() => {
                let mime = payload
                    .image_mime
                    .clone()
                    .unwrap_or_else(|| "image/png".to_string());
                let dims = image::ImageReader::new(Cursor::new(bytes))
                    .with_guessed_format()
                    .ok()
                    .and_then(|reader| reader.into_dimensions().ok());
                let (w, h) = dims
                    .map(|(w, h)| (Some(w), Some(h)))
                    .unwrap_or((None, None));
                Some(self.cas.put(bytes, mime, w, h)?)
            }
            _ => None,
        };

        let preview_text = build_preview_text(kind, &payload, image_blob.as_ref());
        let char_count = match kind {
            ContentKind::File => payload.file_paths.len() as u64,
            _ => payload
                .plain_text
                .as_deref()
                .map(|t| t.chars().count() as u64)
                .unwrap_or(0),
        };
        let byte_size = estimate_payload_bytes(&payload);

        let item = ClipboardItem {
            id: new_id(),
            kind,
            preview_text,
            plain_text: payload.plain_text,
            html_blob,
            rtf_blob,
            image_blob: image_blob.clone(),
            thumbnail_blob: None,
            file_paths: payload.file_paths,
            content_hash,
            source_app: payload.source_app,
            note: None,
            ocr_text: None,
            pinned: false,
            favorited: false,
            group_id: None,
            char_count,
            byte_size,
            created_at_ms: now,
            updated_at_ms: now,
            deleted_at_ms: None,
            hlc: self.clock.tick(),
        };

        self.store.upsert_item(&item)?;
        let _ = self.events.send(EngineEvent::ItemCaptured {
            item: item.to_summary(),
        });

        // Dispatch heavy image enrichment (thumbnail + OCR) off the hot path.
        if let Some(img) = image_blob {
            let _ = self.enrich_tx.send(EnrichmentJob {
                item_id: item.id.clone(),
                image_blob_hash: img.hash,
            });
        }

        // Apply retention policy if configured.
        if settings.retention.max_items > 0 || settings.retention.max_age_days > 0 {
            let clock = &self.clock;
            let _ = self.store.apply_retention_policy(
                settings.retention.max_items,
                settings.retention.max_age_days,
                || clock.tick(),
            );
        }

        Ok(IngestOutcome::Captured(item))
    }
}

/// Process a single background enrichment job (thumbnail generation + optional native OCR).
pub fn run_enrichment_job(
    job: &EnrichmentJob,
    store: &SqliteStore,
    cas: &CasStore,
    clock: &HlcClock,
    ocr: &dyn OcrProvider,
    events: &broadcast::Sender<EngineEvent>,
) -> CoreResult<bool> {
    let Some(item) = store.get_item(&job.item_id)? else {
        return Ok(false);
    };
    if item.deleted_at_ms.is_some()
        || item.image_blob.as_ref().map(|blob| &blob.hash) != Some(&job.image_blob_hash)
    {
        return Ok(false);
    }

    let raw_bytes = cas.get(&job.image_blob_hash)?;
    let thumbnail = match image::load_from_memory(&raw_bytes) {
        Ok(decoded) => {
            let thumb = decoded.thumbnail(THUMB_MAX_DIM, THUMB_MAX_DIM);
            let mut buf = Cursor::new(Vec::new());
            if thumb.write_to(&mut buf, ImageFormat::Png).is_ok() {
                let blob = cas.put(
                    buf.get_ref(),
                    "image/png",
                    Some(thumb.width()),
                    Some(thumb.height()),
                )?;
                Some((blob, decoded.width(), decoded.height()))
            } else {
                None
            }
        }
        Err(_) => None,
    };

    let ocr_text = match ocr.recognize_text(&raw_bytes) {
        Ok(text) => text
            .as_deref()
            .map(str::trim)
            .filter(|text| !text.is_empty())
            .map(str::to_owned),
        Err(err) => {
            warn!(item_id = %job.item_id, %err, "OCR enrichment failed");
            None
        }
    };
    if thumbnail.is_none() && ocr_text.is_none() {
        return Ok(false);
    }

    let updated = store.update_active_item(&job.item_id, |item| {
        let Some(image) = item
            .image_blob
            .as_mut()
            .filter(|blob| blob.hash == job.image_blob_hash)
        else {
            return false;
        };
        if let Some((blob, width, height)) = thumbnail {
            image.width = Some(width);
            image.height = Some(height);
            item.thumbnail_blob = Some(blob);
        }
        if let Some(text) = ocr_text {
            item.ocr_text = Some(text);
        }
        item.updated_at_ms = now_ms();
        item.hlc = clock.tick();
        true
    })?;
    if let Some(item) = updated {
        let _ = events.send(EngineEvent::ItemUpdated {
            item: item.to_summary(),
        });
        Ok(true)
    } else {
        Ok(false)
    }
}

/// Spawn the background enrichment loop on a Tokio runtime.
pub fn spawn_enrichment_worker(
    mut rx: mpsc::UnboundedReceiver<EnrichmentJob>,
    store: Arc<SqliteStore>,
    cas: Arc<CasStore>,
    clock: Arc<HlcClock>,
    ocr: Arc<dyn OcrProvider>,
    events: broadcast::Sender<EngineEvent>,
) -> tokio::task::JoinHandle<()> {
    tokio::spawn(async move {
        while let Some(job) = rx.recv().await {
            let store = store.clone();
            let cas = cas.clone();
            let clock = clock.clone();
            let ocr = ocr.clone();
            let events = events.clone();
            let _ = tokio::task::spawn_blocking(move || {
                if let Err(err) =
                    run_enrichment_job(&job, &store, &cas, &clock, ocr.as_ref(), &events)
                {
                    warn!(item_id = %job.item_id, %err, "enrichment worker error");
                }
            })
            .await;
        }
    })
}

fn check_privacy_and_limits(payload: &IncomingPayload, settings: &Settings) -> Option<SkipReason> {
    if payload.is_concealed && settings.privacy.ignore_concealed {
        return Some(SkipReason::Concealed);
    }
    if payload.is_transient && settings.privacy.ignore_transient {
        return Some(SkipReason::Transient);
    }
    if payload.is_empty() {
        return Some(SkipReason::Empty);
    }
    if let Some(app) = &payload.source_app {
        if settings.privacy.ignored_app_ids.iter().any(|ignored| {
            ignored.eq_ignore_ascii_case(&app.app_id) || ignored.eq_ignore_ascii_case(&app.name)
        }) {
            return Some(SkipReason::IgnoredApp(app.app_id.clone()));
        }
    }
    let max_payload_bytes = settings.privacy.max_payload_bytes;
    let max_image_bytes = settings.privacy.max_image_bytes;
    if max_image_bytes > 0
        && payload
            .image_bytes
            .as_ref()
            .is_some_and(|image| image.len() as u64 > max_image_bytes)
    {
        return Some(SkipReason::ExceedsSizeLimit);
    }
    if max_payload_bytes > 0
        && (estimate_payload_bytes(payload) > max_payload_bytes
            || payload.file_paths.iter().any(|path| {
                std::fs::metadata(path)
                    .is_ok_and(|metadata| metadata.is_file() && metadata.len() > max_payload_bytes)
            }))
    {
        return Some(SkipReason::ExceedsSizeLimit);
    }
    None
}

pub fn compute_payload_hash(payload: &IncomingPayload) -> String {
    let mut hasher = blake3::Hasher::new();
    if let Some(img) = &payload.image_bytes {
        hasher.update(b"img:");
        hasher.update(img);
    } else if !payload.file_paths.is_empty() {
        hasher.update(b"files:");
        for p in &payload.file_paths {
            hasher.update(p.as_bytes());
            hasher.update(b"\0");
        }
    } else {
        if let Some(text) = &payload.plain_text {
            hasher.update(b"txt:");
            hasher.update(text.as_bytes());
        }
        if let Some(html) = &payload.html {
            hasher.update(b"html:");
            hasher.update(html.as_bytes());
        }
        if let Some(rtf) = &payload.rtf {
            hasher.update(b"rtf:");
            hasher.update(rtf.as_bytes());
        }
    }
    hasher.finalize().to_hex().to_string()
}

pub fn compute_text_content_hash(text: &str) -> String {
    let mut hasher = blake3::Hasher::new();
    hasher.update(b"txt:");
    hasher.update(text.as_bytes());
    hasher.finalize().to_hex().to_string()
}

pub fn compute_image_content_hash(bytes: &[u8]) -> String {
    let mut hasher = blake3::Hasher::new();
    hasher.update(b"img:");
    hasher.update(bytes);
    hasher.finalize().to_hex().to_string()
}

fn detect_content_kind(payload: &IncomingPayload) -> ContentKind {
    if payload
        .image_bytes
        .as_ref()
        .map(|b| !b.is_empty())
        .unwrap_or(false)
    {
        return ContentKind::Image;
    }
    if !payload.file_paths.is_empty() {
        return ContentKind::File;
    }
    if payload
        .html
        .as_deref()
        .map(|s| !s.is_empty())
        .unwrap_or(false)
    {
        return ContentKind::Html;
    }
    if payload
        .rtf
        .as_deref()
        .map(|s| !s.is_empty())
        .unwrap_or(false)
    {
        return ContentKind::Rtf;
    }
    if let Some(text) = payload.plain_text.as_deref().map(str::trim) {
        if is_single_url(text) {
            return ContentKind::Link;
        }
        if is_color_literal(text) {
            return ContentKind::Color;
        }
    }
    ContentKind::Text
}

fn is_single_url(s: &str) -> bool {
    (s.starts_with("http://") || s.starts_with("https://"))
        && !s.contains(char::is_whitespace)
        && s.len() > 10
}

fn is_color_literal(s: &str) -> bool {
    static HEX_COLOR: OnceLock<Regex> = OnceLock::new();
    let re = HEX_COLOR.get_or_init(|| {
        Regex::new(r"^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$").expect("valid hex regex")
    });
    re.is_match(s)
}

fn build_preview_text(
    kind: ContentKind,
    payload: &IncomingPayload,
    image_blob: Option<&ecopaste_core_model::BlobRef>,
) -> String {
    match kind {
        ContentKind::Image => match image_blob.and_then(|b| b.width.zip(b.height)) {
            Some((w, h)) => format!("Image ({w} × {h})"),
            None => "Image".to_string(),
        },
        ContentKind::File => {
            if payload.file_paths.len() == 1 {
                payload.file_paths[0].clone()
            } else {
                format!(
                    "{} (+{} files)",
                    payload.file_paths[0],
                    payload.file_paths.len() - 1
                )
            }
        }
        _ => {
            let raw = payload.plain_text.as_deref().unwrap_or_default();
            let preview = build_collapsed_preview(raw, MAX_PREVIEW_CHARS);
            if preview.is_empty() {
                blake3_hex(b"empty")[..8].to_string()
            } else {
                preview
            }
        }
    }
}

fn build_collapsed_preview(raw: &str, max_chars: usize) -> String {
    let mut preview = String::with_capacity(max_chars.min(raw.len()));
    let mut count = 0usize;
    let mut pending_space = false;

    for ch in raw.trim().chars() {
        if ch.is_whitespace() {
            if count > 0 {
                pending_space = true;
            }
            continue;
        }
        if pending_space {
            if count >= max_chars {
                preview.push('…');
                return preview;
            }
            preview.push(' ');
            count += 1;
            pending_space = false;
        }
        if count >= max_chars {
            preview.push('…');
            return preview;
        }
        preview.push(ch);
        count += 1;
    }

    preview
}

fn estimate_payload_bytes(payload: &IncomingPayload) -> u64 {
    let mut total = 0u64;
    if let Some(t) = &payload.plain_text {
        total += t.len() as u64;
    }
    if let Some(h) = &payload.html {
        total += h.len() as u64;
    }
    if let Some(r) = &payload.rtf {
        total += r.len() as u64;
    }
    if let Some(i) = &payload.image_bytes {
        total += i.len() as u64;
    }
    for f in &payload.file_paths {
        total += f.len() as u64;
    }
    total
}

#[cfg(test)]
mod tests {
    use super::*;
    use ecopaste_core_model::SourceApp;
    use ecopaste_platform_api::MockPlatform;
    use image::{Rgba, RgbaImage};
    use tempfile::{tempdir, NamedTempFile};

    #[test]
    fn collapsed_preview_and_change_count_guard_work() {
        assert_eq!(
            build_collapsed_preview("  hello\n\t world  ", 20),
            "hello world"
        );
        assert_eq!(build_collapsed_preview("abcdef", 4), "abcd…");
        assert_eq!(build_collapsed_preview("   \n\t  ", 10), "");

        let guard = SelfWriteGuard::default();
        guard.suppress_change_count(42);
        assert!(guard.consume_change_count(42));
        assert!(!guard.consume_change_count(42));
    }

    #[test]
    fn file_size_limit_checks_original_file_metadata() {
        let mut settings = Settings::default();
        settings.privacy.max_payload_bytes = 4096;
        let file = NamedTempFile::new().unwrap();
        let payload = IncomingPayload {
            file_paths: vec![file.path().to_string_lossy().into_owned()],
            ..IncomingPayload::text("")
        };

        file.as_file().set_len(4096).unwrap();
        assert_eq!(check_privacy_and_limits(&payload, &settings), None);
        file.as_file().set_len(4097).unwrap();
        assert_eq!(
            check_privacy_and_limits(&payload, &settings),
            Some(SkipReason::ExceedsSizeLimit)
        );
    }

    #[test]
    fn privacy_filter_blocks_concealed_and_password_managers() {
        let dir = tempdir().unwrap();
        let store = Arc::new(SqliteStore::open(dir.path().join("db.sqlite")).unwrap());
        let cas = Arc::new(CasStore::open(dir.path().join("cas")).unwrap());
        let clock = Arc::new(HlcClock::new("test"));
        let guard = Arc::new(SelfWriteGuard::default());
        let (tx, _rx) = broadcast::channel(16);
        let (pipeline, _erx) = CapturePipeline::new(store, cas, clock, guard, tx);
        let settings = Settings::default();

        let mut concealed = IncomingPayload::text("super-secret-password");
        concealed.is_concealed = true;
        assert_eq!(
            pipeline.ingest(concealed, &settings).unwrap(),
            IngestOutcome::Skipped(SkipReason::Concealed)
        );

        let mut from_1p = IncomingPayload::text("another-secret");
        from_1p.source_app = Some(SourceApp {
            app_id: "com.1password.1password".into(),
            name: "1Password".into(),
            process_path: None,
        });
        assert!(matches!(
            pipeline.ingest(from_1p, &settings).unwrap(),
            IngestOutcome::Skipped(SkipReason::IgnoredApp(_))
        ));
    }

    #[test]
    fn image_ingest_and_async_enrichment_generate_thumbnail_and_ocr() {
        let dir = tempdir().unwrap();
        let store = Arc::new(SqliteStore::open(dir.path().join("db.sqlite")).unwrap());
        let cas = Arc::new(CasStore::open(dir.path().join("cas")).unwrap());
        let clock = Arc::new(HlcClock::new("test"));
        let guard = Arc::new(SelfWriteGuard::default());
        let (tx, _rx) = broadcast::channel(16);
        let (pipeline, mut erx) =
            CapturePipeline::new(store.clone(), cas.clone(), clock.clone(), guard, tx.clone());

        let img = RgbaImage::from_pixel(640, 480, Rgba([40, 120, 220, 255]));
        let mut png_bytes = Cursor::new(Vec::new());
        img.write_to(&mut png_bytes, ImageFormat::Png).unwrap();

        let payload = IncomingPayload {
            plain_text: None,
            html: None,
            rtf: None,
            image_bytes: Some(png_bytes.into_inner()),
            image_mime: Some("image/png".into()),
            file_paths: Vec::new(),
            source_app: None,
            is_concealed: false,
            is_transient: false,
        };

        let outcome = pipeline.ingest(payload, &Settings::default()).unwrap();
        let IngestOutcome::Captured(item) = outcome else {
            panic!("expected captured image item");
        };
        assert_eq!(item.kind, ContentKind::Image);
        assert!(item.thumbnail_blob.is_none());

        let job = erx.try_recv().expect("expected queued enrichment job");
        let mock_platform = MockPlatform::new();
        mock_platform.set_mock_ocr_text(Some("Invoice #2026".into()));
        assert!(
            run_enrichment_job(&job, &store, &cas, &clock, mock_platform.as_ref(), &tx).unwrap()
        );

        let updated = store.get_item(&item.id).unwrap().unwrap();
        let thumb = updated
            .thumbnail_blob
            .expect("thumbnail should be generated");
        assert!(thumb.width.unwrap() <= THUMB_MAX_DIM);
        assert_eq!(updated.ocr_text.as_deref(), Some("Invoice #2026"));
    }
}
