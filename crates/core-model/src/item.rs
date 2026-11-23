use serde::{Deserialize, Serialize};

use crate::HlcTimestamp;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ContentKind {
    Text,
    Html,
    Rtf,
    Image,
    File,
    Link,
    Color,
}

impl ContentKind {
    pub fn as_str(&self) -> &'static str {
        match self {
            Self::Text => "text",
            Self::Html => "html",
            Self::Rtf => "rtf",
            Self::Image => "image",
            Self::File => "file",
            Self::Link => "link",
            Self::Color => "color",
        }
    }

    pub fn parse(s: &str) -> Option<Self> {
        match s {
            "text" => Some(Self::Text),
            "html" => Some(Self::Html),
            "rtf" => Some(Self::Rtf),
            "image" => Some(Self::Image),
            "file" => Some(Self::File),
            "link" => Some(Self::Link),
            "color" => Some(Self::Color),
            _ => None,
        }
    }
}

/// Content-Addressable Storage (CAS) reference to a binary or large text payload.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct BlobRef {
    pub hash: String,
    pub byte_size: u64,
    pub mime_type: String,
    pub width: Option<u32>,
    pub height: Option<u32>,
}

/// Application that originated a clipboard capture.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SourceApp {
    pub app_id: String,
    pub name: String,
    pub process_path: Option<String>,
}

/// Full clipboard record persisted in SQLite with binary/large fields offloaded to CAS.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ClipboardItem {
    pub id: String,
    pub kind: ContentKind,
    /// Short truncated preview optimized for instant list rendering.
    pub preview_text: String,
    /// Full plain text representation (if applicable).
    pub plain_text: Option<String>,
    /// Optional CAS blobs for rich formats and images.
    pub html_blob: Option<BlobRef>,
    pub rtf_blob: Option<BlobRef>,
    pub image_blob: Option<BlobRef>,
    pub thumbnail_blob: Option<BlobRef>,
    /// File paths for `ContentKind::File`.
    pub file_paths: Vec<String>,
    /// BLAKE3 fingerprint for exact content deduplication.
    pub content_hash: String,
    /// Source application metadata if available.
    pub source_app: Option<SourceApp>,
    /// User-defined note attached to this item.
    pub note: Option<String>,
    /// Asynchronously extracted OCR text for image items.
    pub ocr_text: Option<String>,
    pub pinned: bool,
    pub favorited: bool,
    pub group_id: Option<String>,
    /// Character count for text items or file count for file items.
    pub char_count: u64,
    /// Total byte size across text and blobs.
    pub byte_size: u64,
    pub created_at_ms: i64,
    pub updated_at_ms: i64,
    /// Tombstone timestamp for soft-delete & sync propagation.
    pub deleted_at_ms: Option<i64>,
    /// HLC timestamp for deterministic multi-device conflict resolution.
    pub hlc: HlcTimestamp,
}

impl ClipboardItem {
    pub fn to_summary(&self) -> ClipboardItemSummary {
        ClipboardItemSummary {
            id: self.id.clone(),
            kind: self.kind,
            preview_text: self.preview_text.clone(),
            thumbnail_hash: self.thumbnail_blob.as_ref().map(|b| b.hash.clone()),
            image_hash: self.image_blob.as_ref().map(|b| b.hash.clone()),
            image_width: self.image_blob.as_ref().and_then(|b| b.width),
            image_height: self.image_blob.as_ref().and_then(|b| b.height),
            file_count: self.file_paths.len() as u32,
            first_file_path: self.file_paths.first().cloned(),
            source_app_name: self.source_app.as_ref().map(|a| a.name.clone()),
            source_app_id: self.source_app.as_ref().map(|a| a.app_id.clone()),
            source_app_path: self
                .source_app
                .as_ref()
                .and_then(|a| a.process_path.clone()),
            note: self.note.clone(),
            pinned: self.pinned,
            favorited: self.favorited,
            group_id: self.group_id.clone(),
            char_count: self.char_count,
            byte_size: self.byte_size,
            created_at_ms: self.created_at_ms,
            updated_at_ms: self.updated_at_ms,
        }
    }
}

/// Lightweight list projection sent to UI windows for high-FPS virtualized rendering.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ClipboardItemSummary {
    pub id: String,
    pub kind: ContentKind,
    pub preview_text: String,
    pub thumbnail_hash: Option<String>,
    pub image_hash: Option<String>,
    pub image_width: Option<u32>,
    pub image_height: Option<u32>,
    pub file_count: u32,
    pub first_file_path: Option<String>,
    pub source_app_name: Option<String>,
    pub source_app_id: Option<String>,
    pub source_app_path: Option<String>,
    pub note: Option<String>,
    pub pinned: bool,
    pub favorited: bool,
    pub group_id: Option<String>,
    pub char_count: u64,
    pub byte_size: u64,
    pub created_at_ms: i64,
    pub updated_at_ms: i64,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ClipboardGroup {
    pub id: String,
    pub name: String,
    pub color: Option<String>,
    pub sort_order: i32,
    pub created_at_ms: i64,
    pub updated_at_ms: i64,
    pub deleted_at_ms: Option<i64>,
    pub hlc: HlcTimestamp,
}

/// Raw capture payload emitted by a platform ClipboardProvider into the Core Pipeline.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct IncomingPayload {
    pub plain_text: Option<String>,
    pub html: Option<String>,
    pub rtf: Option<String>,
    /// Encoded PNG/JPEG/WebP image bytes.
    pub image_bytes: Option<Vec<u8>>,
    pub image_mime: Option<String>,
    pub file_paths: Vec<String>,
    pub source_app: Option<SourceApp>,
    /// Set to true if the OS clipboard carried a concealed/password-manager marker.
    pub is_concealed: bool,
    /// Set to true if the OS clipboard carried a transient/auto-generated marker.
    pub is_transient: bool,
}

impl IncomingPayload {
    pub fn text(text: impl Into<String>) -> Self {
        Self {
            plain_text: Some(text.into()),
            html: None,
            rtf: None,
            image_bytes: None,
            image_mime: None,
            file_paths: Vec::new(),
            source_app: None,
            is_concealed: false,
            is_transient: false,
        }
    }

    pub fn is_empty(&self) -> bool {
        self.plain_text
            .as_deref()
            .map(str::is_empty)
            .unwrap_or(true)
            && self.html.as_deref().map(str::is_empty).unwrap_or(true)
            && self.rtf.as_deref().map(str::is_empty).unwrap_or(true)
            && self.image_bytes.as_ref().map(Vec::is_empty).unwrap_or(true)
            && self.file_paths.is_empty()
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct StorageStats {
    pub active_item_count: u64,
    pub pinned_item_count: u64,
    pub favorited_item_count: u64,
    pub db_size_bytes: u64,
    pub cas_blob_count: u64,
    pub cas_size_bytes: u64,
}
