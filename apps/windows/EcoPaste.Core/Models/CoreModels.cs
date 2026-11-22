using System.Text.Json.Serialization;

namespace EcoPaste.Core.Models;

public sealed record HlcTimestamp(
    [property: JsonPropertyName("physical_ms")] long PhysicalMs,
    [property: JsonPropertyName("logical")] uint Logical,
    [property: JsonPropertyName("node_id")] string NodeId);

public sealed record BlobRef(
    [property: JsonPropertyName("hash")] string Hash,
    [property: JsonPropertyName("byte_size")] ulong ByteSize,
    [property: JsonPropertyName("mime_type")] string MimeType,
    [property: JsonPropertyName("width")] uint? Width,
    [property: JsonPropertyName("height")] uint? Height);

public sealed record SourceApp(
    [property: JsonPropertyName("app_id")] string AppId,
    [property: JsonPropertyName("name")] string Name,
    [property: JsonPropertyName("process_path")] string? ProcessPath);

public sealed record ClipboardItemSummary(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("kind")] string Kind,
    [property: JsonPropertyName("preview_text")] string PreviewText,
    [property: JsonPropertyName("thumbnail_hash")] string? ThumbnailHash,
    [property: JsonPropertyName("image_width")] uint? ImageWidth,
    [property: JsonPropertyName("image_height")] uint? ImageHeight,
    [property: JsonPropertyName("file_count")] uint FileCount,
    [property: JsonPropertyName("source_app_name")] string? SourceAppName,
    [property: JsonPropertyName("source_app_id")] string? SourceAppId,
    [property: JsonPropertyName("note")] string? Note,
    [property: JsonPropertyName("pinned")] bool Pinned,
    [property: JsonPropertyName("favorited")] bool Favorited,
    [property: JsonPropertyName("group_id")] string? GroupId,
    [property: JsonPropertyName("char_count")] ulong CharCount,
    [property: JsonPropertyName("byte_size")] ulong ByteSize,
    [property: JsonPropertyName("created_at_ms")] long CreatedAtMs,
    [property: JsonPropertyName("updated_at_ms")] long UpdatedAtMs);

public sealed record ClipboardItemDetail(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("kind")] string Kind,
    [property: JsonPropertyName("preview_text")] string PreviewText,
    [property: JsonPropertyName("plain_text")] string? PlainText,
    [property: JsonPropertyName("html_blob")] BlobRef? HtmlBlob,
    [property: JsonPropertyName("rtf_blob")] BlobRef? RtfBlob,
    [property: JsonPropertyName("image_blob")] BlobRef? ImageBlob,
    [property: JsonPropertyName("thumbnail_blob")] BlobRef? ThumbnailBlob,
    [property: JsonPropertyName("file_paths")] List<string> FilePaths,
    [property: JsonPropertyName("content_hash")] string ContentHash,
    [property: JsonPropertyName("source_app")] SourceApp? SourceApp,
    [property: JsonPropertyName("note")] string? Note,
    [property: JsonPropertyName("ocr_text")] string? OcrText,
    [property: JsonPropertyName("pinned")] bool Pinned,
    [property: JsonPropertyName("favorited")] bool Favorited,
    [property: JsonPropertyName("group_id")] string? GroupId,
    [property: JsonPropertyName("char_count")] ulong CharCount,
    [property: JsonPropertyName("byte_size")] ulong ByteSize,
    [property: JsonPropertyName("created_at_ms")] long CreatedAtMs,
    [property: JsonPropertyName("updated_at_ms")] long UpdatedAtMs);

public sealed record SearchQueryRequest(
    [property: JsonPropertyName("keyword")] string? Keyword = null,
    [property: JsonPropertyName("kind")] string? Kind = null,
    [property: JsonPropertyName("group_id")] string? GroupId = null,
    [property: JsonPropertyName("source_app_id")] string? SourceAppId = null,
    [property: JsonPropertyName("only_favorited")] bool OnlyFavorited = false,
    [property: JsonPropertyName("only_pinned")] bool OnlyPinned = false,
    [property: JsonPropertyName("limit")] uint Limit = 50,
    [property: JsonPropertyName("offset")] uint Offset = 0);

public sealed record SearchPageResult(
    [property: JsonPropertyName("items")] List<ClipboardItemSummary> Items,
    [property: JsonPropertyName("total")] ulong Total,
    [property: JsonPropertyName("has_more")] bool HasMore);

public sealed record ClipboardGroupModel(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("name")] string Name,
    [property: JsonPropertyName("color")] string? Color,
    [property: JsonPropertyName("sort_order")] int SortOrder);

public sealed record ActionDescriptorModel(
    [property: JsonPropertyName("id")] string Id,
    [property: JsonPropertyName("title")] string Title,
    [property: JsonPropertyName("description")] string Description,
    [property: JsonPropertyName("category")] string Category);

public sealed record ActionOutputModel(
    [property: JsonPropertyName("type")] string Type,
    [property: JsonPropertyName("text")] string? Text,
    [property: JsonPropertyName("url")] string? Url);

public sealed record StorageStatsModel(
    [property: JsonPropertyName("active_item_count")] ulong ActiveItemCount,
    [property: JsonPropertyName("pinned_item_count")] ulong PinnedItemCount,
    [property: JsonPropertyName("favorited_item_count")] ulong FavoritedItemCount,
    [property: JsonPropertyName("db_size_bytes")] ulong DbSizeBytes,
    [property: JsonPropertyName("cas_blob_count")] ulong CasBlobCount,
    [property: JsonPropertyName("cas_size_bytes")] ulong CasSizeBytes);

public sealed record BackupInspectModel(
    [property: JsonPropertyName("version")] byte Version,
    [property: JsonPropertyName("exported_at_ms")] long ExportedAtMs,
    [property: JsonPropertyName("item_count")] ulong ItemCount,
    [property: JsonPropertyName("group_count")] ulong GroupCount,
    [property: JsonPropertyName("blob_count")] ulong BlobCount);

public sealed record SyncReportModel(
    [property: JsonPropertyName("pushed_items")] ulong PushedItems,
    [property: JsonPropertyName("pulled_items")] ulong PulledItems,
    [property: JsonPropertyName("uploaded_blobs")] ulong UploadedBlobs,
    [property: JsonPropertyName("downloaded_blobs")] ulong DownloadedBlobs);

public sealed record GeneralSettingsModel(
    [property: JsonPropertyName("auto_start")] bool AutoStart,
    [property: JsonPropertyName("paste_as_plain_text_default")] bool PasteAsPlainTextDefault,
    [property: JsonPropertyName("sound_on_copy")] bool SoundOnCopy,
    [property: JsonPropertyName("toggle_shortcut")] string ToggleShortcut,
    [property: JsonPropertyName("language")] string Language);

public sealed record PrivacySettingsModel(
    [property: JsonPropertyName("ignore_concealed")] bool IgnoreConcealed,
    [property: JsonPropertyName("ignore_transient")] bool IgnoreTransient,
    [property: JsonPropertyName("max_payload_bytes")] ulong MaxPayloadBytes,
    [property: JsonPropertyName("ignored_app_ids")] List<string> IgnoredAppIds);

public sealed record RetentionSettingsModel(
    [property: JsonPropertyName("max_items")] uint MaxItems,
    [property: JsonPropertyName("max_age_days")] uint MaxAgeDays,
    [property: JsonPropertyName("deduplicate")] bool Deduplicate);

public sealed record SyncSettingsModel(
    [property: JsonPropertyName("enabled")] bool Enabled,
    [property: JsonPropertyName("device_name")] string DeviceName,
    [property: JsonPropertyName("endpoint_url")] string? EndpointUrl);

public sealed record SettingsModel(
    [property: JsonPropertyName("general")] GeneralSettingsModel General,
    [property: JsonPropertyName("privacy")] PrivacySettingsModel Privacy,
    [property: JsonPropertyName("retention")] RetentionSettingsModel Retention,
    [property: JsonPropertyName("sync")] SyncSettingsModel Sync);
