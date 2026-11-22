#if os(macOS)
import Foundation

struct EcoPasteSettings: Codable, Equatable {
    var general: GeneralSettings
    var privacy: PrivacySettings
    var retention: RetentionSettings
    var sync: SyncSettings

    struct GeneralSettings: Codable, Equatable {
        var autoStart: Bool
        var pasteAsPlainTextDefault: Bool
        var soundOnCopy: Bool
        var toggleShortcut: String
        var language: String

        enum CodingKeys: String, CodingKey {
            case autoStart = "auto_start"
            case pasteAsPlainTextDefault = "paste_as_plain_text_default"
            case soundOnCopy = "sound_on_copy"
            case toggleShortcut = "toggle_shortcut"
            case language
        }
    }

    struct PrivacySettings: Codable, Equatable {
        var ignoreConcealed: Bool
        var ignoreTransient: Bool
        var maxPayloadBytes: UInt64
        var ignoredAppIds: [String]

        enum CodingKeys: String, CodingKey {
            case ignoreConcealed = "ignore_concealed"
            case ignoreTransient = "ignore_transient"
            case maxPayloadBytes = "max_payload_bytes"
            case ignoredAppIds = "ignored_app_ids"
        }
    }

    struct RetentionSettings: Codable, Equatable {
        var maxItems: UInt32
        var maxAgeDays: UInt32
        var deduplicate: Bool

        enum CodingKeys: String, CodingKey {
            case maxItems = "max_items"
            case maxAgeDays = "max_age_days"
            case deduplicate
        }
    }

    struct SyncSettings: Codable, Equatable {
        var enabled: Bool
        var deviceName: String
        var endpointUrl: String?

        enum CodingKeys: String, CodingKey {
            case enabled
            case deviceName = "device_name"
            case endpointUrl = "endpoint_url"
        }
    }
}
#endif
