pub mod error;
pub mod event;
pub mod hlc;
pub mod item;
pub mod query;
pub mod settings;

pub use error::{CoreError, CoreResult};
pub use event::EngineEvent;
pub use hlc::{HlcClock, HlcTimestamp};
pub use item::{
    BlobRef, ClipboardGroup, ClipboardItem, ClipboardItemSummary, ContentKind, IncomingPayload,
    SourceApp, StorageStats,
};
pub use query::{SearchPage, SearchQuery};
pub use settings::{
    GeneralSettings, PrivacySettings, RetentionSettings, Settings, SyncSettings,
};

/// Generate a time-ordered globally unique identifier (ULID).
pub fn new_id() -> String {
    ulid::Ulid::new().to_string()
}

/// Current UNIX timestamp in milliseconds.
pub fn now_ms() -> i64 {
    chrono::Utc::now().timestamp_millis()
}

/// Compute BLAKE3 hex digest for deduplication and content-addressable storage.
pub fn blake3_hex(bytes: &[u8]) -> String {
    blake3::hash(bytes).to_hex().to_string()
}
