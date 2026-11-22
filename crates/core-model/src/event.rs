use serde::{Deserialize, Serialize};

use crate::{ClipboardItemSummary, Settings};

/// Unidirectional events pushed from the Rust Core Engine to any subscribed UI layer.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum EngineEvent {
    ItemCaptured { item: ClipboardItemSummary },
    ItemUpdated { item: ClipboardItemSummary },
    ItemDeleted { id: String },
    ItemsCleared { deleted_count: u64 },
    SettingsUpdated { settings: Settings },
    SyncCompleted { pushed: u64, pulled: u64 },
    Error { message: String },
}
