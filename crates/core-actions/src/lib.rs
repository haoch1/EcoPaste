//! Extensible Action / Transform pipeline for clipboard items.
//! Turns raw clipboard history into a composable developer/productivity workflow.

use std::sync::{Arc, OnceLock};

use base64::engine::general_purpose::STANDARD as BASE64_STD;
use base64::Engine;
use ecopaste_core_model::{ClipboardItem, CoreError, CoreResult};
use regex::Regex;
use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ActionDescriptor {
    pub id: String,
    pub title: String,
    pub description: String,
    pub category: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum ActionOutput {
    /// Transformed text ready to copy/paste or inspect.
    TransformedText { text: String },
    /// Resolved URL suitable for opening in the default browser.
    OpenUrl { url: String },
}

pub trait ClipboardAction: Send + Sync {
    fn descriptor(&self) -> ActionDescriptor;
    fn matches(&self, item: &ClipboardItem) -> bool;
    fn execute(&self, item: &ClipboardItem) -> CoreResult<ActionOutput>;
}

pub struct ActionRegistry {
    actions: Vec<Arc<dyn ClipboardAction>>,
}

impl Default for ActionRegistry {
    fn default() -> Self {
        Self::with_builtins()
    }
}

impl ActionRegistry {
    pub fn with_builtins() -> Self {
        let mut reg = Self {
            actions: Vec::new(),
        };
        reg.register(Arc::new(PlainTextAction));
        reg.register(Arc::new(FormatJsonAction));
        reg.register(Arc::new(MinifyJsonAction));
        reg.register(Arc::new(CleanUrlAction));
        reg.register(Arc::new(Base64DecodeAction));
        reg.register(Arc::new(Base64EncodeAction));
        reg.register(Arc::new(RedactSecretsAction));
        reg.register(Arc::new(ExtractOcrTextAction));
        reg
    }

    pub fn register(&mut self, action: Arc<dyn ClipboardAction>) {
        self.actions.push(action);
    }

    pub fn applicable_actions(&self, item: &ClipboardItem) -> Vec<ActionDescriptor> {
        self.actions
            .iter()
            .filter(|a| a.matches(item))
            .map(|a| a.descriptor())
            .collect()
    }

    pub fn execute(&self, action_id: &str, item: &ClipboardItem) -> CoreResult<ActionOutput> {
        let action = self
            .actions
            .iter()
            .find(|a| a.descriptor().id == action_id)
            .ok_or_else(|| CoreError::NotFound(format!("action `{action_id}` not found")))?;
        if !action.matches(item) {
            return Err(CoreError::Action(format!(
                "action `{action_id}` is not applicable to item {}",
                item.id
            )));
        }
        action.execute(item)
    }
}

struct PlainTextAction;
impl ClipboardAction for PlainTextAction {
    fn descriptor(&self) -> ActionDescriptor {
        ActionDescriptor {
            id: "plain_text".into(),
            title: "Extract Plain Text".into(),
            description: "Normalize whitespace and strip rich formatting".into(),
            category: "text".into(),
        }
    }

    fn matches(&self, item: &ClipboardItem) -> bool {
        item.plain_text
            .as_deref()
            .map(|t| !t.trim().is_empty())
            .unwrap_or(false)
    }

    fn execute(&self, item: &ClipboardItem) -> CoreResult<ActionOutput> {
        let text = item
            .plain_text
            .as_deref()
            .unwrap_or_default()
            .replace("\r\n", "\n")
            .trim()
            .to_string();
        Ok(ActionOutput::TransformedText { text })
    }
}

struct FormatJsonAction;
impl ClipboardAction for FormatJsonAction {
    fn descriptor(&self) -> ActionDescriptor {
        ActionDescriptor {
            id: "format_json".into(),
            title: "Format JSON".into(),
            description: "Pretty-print valid JSON with 2-space indentation".into(),
            category: "developer".into(),
        }
    }

    fn matches(&self, item: &ClipboardItem) -> bool {
        let Some(text) = item.plain_text.as_deref().map(str::trim) else {
            return false;
        };
        (text.starts_with('{') || text.starts_with('['))
            && serde_json::from_str::<serde_json::Value>(text).is_ok()
    }

    fn execute(&self, item: &ClipboardItem) -> CoreResult<ActionOutput> {
        let raw = item.plain_text.as_deref().unwrap_or_default().trim();
        let val: serde_json::Value =
            serde_json::from_str(raw).map_err(|e| CoreError::Action(e.to_string()))?;
        let pretty =
            serde_json::to_string_pretty(&val).map_err(|e| CoreError::Action(e.to_string()))?;
        Ok(ActionOutput::TransformedText { text: pretty })
    }
}

struct MinifyJsonAction;
impl ClipboardAction for MinifyJsonAction {
    fn descriptor(&self) -> ActionDescriptor {
        ActionDescriptor {
            id: "minify_json".into(),
            title: "Minify JSON".into(),
            description: "Compact valid JSON onto a single line".into(),
            category: "developer".into(),
        }
    }

    fn matches(&self, item: &ClipboardItem) -> bool {
        FormatJsonAction.matches(item)
    }

    fn execute(&self, item: &ClipboardItem) -> CoreResult<ActionOutput> {
        let raw = item.plain_text.as_deref().unwrap_or_default().trim();
        let val: serde_json::Value =
            serde_json::from_str(raw).map_err(|e| CoreError::Action(e.to_string()))?;
        let compact = serde_json::to_string(&val).map_err(|e| CoreError::Action(e.to_string()))?;
        Ok(ActionOutput::TransformedText { text: compact })
    }
}

struct CleanUrlAction;
impl ClipboardAction for CleanUrlAction {
    fn descriptor(&self) -> ActionDescriptor {
        ActionDescriptor {
            id: "clean_url".into(),
            title: "Clean Tracking URL".into(),
            description: "Strip utm_*, fbclid, gclid, and spm query parameters".into(),
            category: "privacy".into(),
        }
    }

    fn matches(&self, item: &ClipboardItem) -> bool {
        item.plain_text
            .as_deref()
            .map(str::trim)
            .map(|t| (t.starts_with("http://") || t.starts_with("https://")) && !t.contains(' '))
            .unwrap_or(false)
    }

    fn execute(&self, item: &ClipboardItem) -> CoreResult<ActionOutput> {
        let raw = item.plain_text.as_deref().unwrap_or_default().trim();
        let cleaned = strip_tracking_params(raw);
        Ok(ActionOutput::TransformedText { text: cleaned })
    }
}

fn strip_tracking_params(raw_url: &str) -> String {
    let (before_hash, fragment) = match raw_url.split_once('#') {
        Some((b, f)) => (b, Some(f)),
        None => (raw_url, None),
    };
    let Some((base, query)) = before_hash.split_once('?') else {
        return raw_url.to_string();
    };

    let kept: Vec<&str> = query
        .split('&')
        .filter(|pair| {
            let key = pair
                .split('=')
                .next()
                .unwrap_or_default()
                .to_ascii_lowercase();
            !key.starts_with("utm_")
                && !matches!(
                    key.as_str(),
                    "fbclid" | "gclid" | "spm" | "ref" | "igshid" | "mc_cid" | "mc_eid"
                )
        })
        .collect();

    let mut out = String::from(base);
    if !kept.is_empty() {
        out.push('?');
        out.push_str(&kept.join("&"));
    }
    if let Some(frag) = fragment {
        out.push('#');
        out.push_str(frag);
    }
    out
}

struct Base64DecodeAction;
impl ClipboardAction for Base64DecodeAction {
    fn descriptor(&self) -> ActionDescriptor {
        ActionDescriptor {
            id: "base64_decode".into(),
            title: "Decode Base64".into(),
            description: "Decode valid Base64 payload into UTF-8 text".into(),
            category: "developer".into(),
        }
    }

    fn matches(&self, item: &ClipboardItem) -> bool {
        let Some(raw) = item.plain_text.as_deref().map(str::trim) else {
            return false;
        };
        if raw.len() < 8 || raw.len() % 4 != 0 || raw.contains(' ') {
            return false;
        }
        BASE64_STD
            .decode(raw)
            .ok()
            .and_then(|bytes| String::from_utf8(bytes).ok())
            .map(|s| !s.is_empty() && s.chars().all(|c| !c.is_control() || c == '\n' || c == '\t'))
            .unwrap_or(false)
    }

    fn execute(&self, item: &ClipboardItem) -> CoreResult<ActionOutput> {
        let raw = item.plain_text.as_deref().unwrap_or_default().trim();
        let bytes = BASE64_STD
            .decode(raw)
            .map_err(|e| CoreError::Action(e.to_string()))?;
        let text = String::from_utf8(bytes).map_err(|e| CoreError::Action(e.to_string()))?;
        Ok(ActionOutput::TransformedText { text })
    }
}

struct Base64EncodeAction;
impl ClipboardAction for Base64EncodeAction {
    fn descriptor(&self) -> ActionDescriptor {
        ActionDescriptor {
            id: "base64_encode".into(),
            title: "Encode Base64".into(),
            description: "Encode plain text into Base64".into(),
            category: "developer".into(),
        }
    }

    fn matches(&self, item: &ClipboardItem) -> bool {
        PlainTextAction.matches(item)
    }

    fn execute(&self, item: &ClipboardItem) -> CoreResult<ActionOutput> {
        let raw = item.plain_text.as_deref().unwrap_or_default();
        Ok(ActionOutput::TransformedText {
            text: BASE64_STD.encode(raw.as_bytes()),
        })
    }
}

struct RedactSecretsAction;
impl ClipboardAction for RedactSecretsAction {
    fn descriptor(&self) -> ActionDescriptor {
        ActionDescriptor {
            id: "redact_secrets".into(),
            title: "Redact Secrets & Tokens".into(),
            description: "Mask API keys, Bearer tokens, and email addresses before sharing".into(),
            category: "privacy".into(),
        }
    }

    fn matches(&self, item: &ClipboardItem) -> bool {
        PlainTextAction.matches(item)
    }

    fn execute(&self, item: &ClipboardItem) -> CoreResult<ActionOutput> {
        static TOKEN_RE: OnceLock<Regex> = OnceLock::new();
        static EMAIL_RE: OnceLock<Regex> = OnceLock::new();

        let token_re = TOKEN_RE.get_or_init(|| {
            Regex::new(
                r"(?i)(Bearer[ \t]+[A-Za-z0-9._\-]+|sk-[A-Za-z0-9]{16,}|ghp_[A-Za-z0-9]{20,})",
            )
            .expect("valid token regex")
        });
        let email_re = EMAIL_RE.get_or_init(|| {
            Regex::new(r"([A-Za-z0-9._%+\-]{1,64})@([A-Za-z0-9.\-]+\.[A-Za-z]{2,})")
                .expect("valid email regex")
        });

        let raw = item.plain_text.as_deref().unwrap_or_default();
        let step1 = token_re.replace_all(raw, "[REDACTED_TOKEN]");
        let step2 = email_re.replace_all(&step1, "[REDACTED_EMAIL]");
        Ok(ActionOutput::TransformedText {
            text: step2.into_owned(),
        })
    }
}

struct ExtractOcrTextAction;
impl ClipboardAction for ExtractOcrTextAction {
    fn descriptor(&self) -> ActionDescriptor {
        ActionDescriptor {
            id: "extract_ocr_text".into(),
            title: "Copy OCR Text".into(),
            description: "Copy recognized text extracted from this image".into(),
            category: "image".into(),
        }
    }

    fn matches(&self, item: &ClipboardItem) -> bool {
        item.ocr_text
            .as_deref()
            .map(|t| !t.trim().is_empty())
            .unwrap_or(false)
    }

    fn execute(&self, item: &ClipboardItem) -> CoreResult<ActionOutput> {
        let text = item.ocr_text.clone().unwrap_or_default();
        Ok(ActionOutput::TransformedText { text })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use ecopaste_core_model::{blake3_hex, new_id, now_ms, ContentKind, HlcTimestamp};

    fn text_item(s: &str) -> ClipboardItem {
        ClipboardItem {
            id: new_id(),
            kind: ContentKind::Text,
            preview_text: s.to_string(),
            plain_text: Some(s.to_string()),
            html_blob: None,
            rtf_blob: None,
            image_blob: None,
            thumbnail_blob: None,
            file_paths: Vec::new(),
            content_hash: blake3_hex(s.as_bytes()),
            source_app: None,
            note: None,
            ocr_text: None,
            pinned: false,
            favorited: false,
            group_id: None,
            char_count: s.chars().count() as u64,
            byte_size: s.len() as u64,
            created_at_ms: now_ms(),
            updated_at_ms: now_ms(),
            deleted_at_ms: None,
            hlc: HlcTimestamp::zero("test"),
        }
    }

    #[test]
    fn json_format_and_clean_url_and_redaction_work() {
        let reg = ActionRegistry::with_builtins();

        let json_item = text_item(r#"{"a":1,"b":[true,false]}"#);
        let out = reg.execute("format_json", &json_item).unwrap();
        assert!(matches!(out, ActionOutput::TransformedText { text } if text.contains("\n")));

        let url_item =
            text_item("https://example.com/post?id=42&utm_source=twitter&fbclid=xyz#top");
        let cleaned = reg.execute("clean_url", &url_item).unwrap();
        assert_eq!(
            cleaned,
            ActionOutput::TransformedText {
                text: "https://example.com/post?id=42#top".to_string()
            }
        );

        let secret_item = text_item("Authorization: Bearer abc.def.ghi contact alice@example.com");
        let redacted = reg.execute("redact_secrets", &secret_item).unwrap();
        assert_eq!(
            redacted,
            ActionOutput::TransformedText {
                text: "Authorization: [REDACTED_TOKEN] contact [REDACTED_EMAIL]".to_string()
            }
        );
    }
}
