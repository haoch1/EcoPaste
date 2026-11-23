use serde::{Deserialize, Serialize};

use crate::{ClipboardItemSummary, ContentKind};

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct SearchQuery {
    pub keyword: Option<String>,
    pub kind: Option<ContentKind>,
    #[serde(default)]
    pub text_group: bool,
    pub group_id: Option<String>,
    pub source_app_id: Option<String>,
    pub only_favorited: bool,
    pub only_pinned: bool,
    pub limit: u32,
    pub offset: u32,
}

impl SearchQuery {
    pub fn normalized_limit(&self) -> u32 {
        if self.limit == 0 {
            50
        } else {
            self.limit.min(500)
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SearchPage {
    pub items: Vec<ClipboardItemSummary>,
    pub total: u64,
    pub has_more: bool,
}
