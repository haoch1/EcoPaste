use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct Settings {
    pub general: GeneralSettings,
    pub privacy: PrivacySettings,
    pub retention: RetentionSettings,
    pub sync: SyncSettings,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct GeneralSettings {
    pub auto_start: bool,
    pub paste_as_plain_text_default: bool,
    pub sound_on_copy: bool,
    pub toggle_shortcut: String,
    pub language: String,
}

impl Default for GeneralSettings {
    fn default() -> Self {
        Self {
            auto_start: false,
            paste_as_plain_text_default: false,
            sound_on_copy: false,
            toggle_shortcut: "Alt+Q".to_string(),
            language: "zh-CN".to_string(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct PrivacySettings {
    /// Respect OS concealed/password-manager clipboard flags (e.g. NSPasteboard ConcealedType).
    pub ignore_concealed: bool,
    /// Ignore transient/auto-generated clipboard writes.
    pub ignore_transient: bool,
    /// Skip payloads larger than this threshold (in bytes) to protect memory/disk.
    pub max_payload_bytes: u64,
    #[serde(default = "default_image_limit")]
    pub max_image_bytes: u64,
    /// Bundle IDs / process names excluded from clipboard capture.
    pub ignored_app_ids: Vec<String>,
}

impl Default for PrivacySettings {
    fn default() -> Self {
        Self {
            ignore_concealed: true,
            ignore_transient: true,
            max_payload_bytes: default_image_limit(),
            max_image_bytes: default_image_limit(),
            ignored_app_ids: vec![
                "com.1password.1password".to_string(),
                "com.agilebits.onepassword7".to_string(),
                "com.bitwarden.desktop".to_string(),
                "org.keepassxc.keepassxc".to_string(),
                "com.apple.keychainaccess".to_string(),
                "KeePassXC.exe".to_string(),
                "1Password.exe".to_string(),
                "Bitwarden.exe".to_string(),
            ],
        }
    }
}

fn default_image_limit() -> u64 {
    50 * 1024 * 1024
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct RetentionSettings {
    /// Maximum unpinned/unfavorited items to retain (0 = unlimited).
    pub max_items: u32,
    /// Maximum retention age in days for unpinned/unfavorited items (0 = unlimited).
    pub max_age_days: u32,
    /// Maximum bytes of captured images and thumbnails (0 = unlimited).
    #[serde(default)]
    pub max_image_cache_bytes: u64,
    /// Deduplicate identical captures by bumping existing item timestamp.
    pub deduplicate: bool,
}

impl Default for RetentionSettings {
    fn default() -> Self {
        Self {
            max_items: 0,
            max_age_days: 0,
            max_image_cache_bytes: 0,
            deduplicate: true,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SyncSettings {
    pub enabled: bool,
    pub device_name: String,
    pub endpoint_url: Option<String>,
}

impl Default for SyncSettings {
    fn default() -> Self {
        Self {
            enabled: false,
            device_name: "My Device".to_string(),
            endpoint_url: None,
        }
    }
}
