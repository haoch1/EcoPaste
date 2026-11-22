using System.Reflection;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;
using EcoPaste.Core.Models;

namespace EcoPaste.Core.Interop;

public sealed class EcoPasteCoreException : Exception
{
    public EcoPasteCoreException(string message) : base(message) { }
}

internal sealed class FfiEnvelope<T>
{
    [JsonPropertyName("ok")]
    public bool Ok { get; init; }

    [JsonPropertyName("data")]
    public T? Data { get; init; }

    [JsonPropertyName("error")]
    public string? Error { get; init; }
}

/// <summary>
/// Thread-safe, strongly typed .NET 8 P/Invoke client wrapping `ecopaste_ffi` C ABI.
/// </summary>
public sealed class EcoPasteClient : IDisposable
{
    private const string LibraryName = "ecopaste_ffi";
    private static int _resolverRegistered;

    private static readonly JsonSerializerOptions JsonOptions = new()
    {
        PropertyNameCaseInsensitive = true
    };

    private nint _handle;
    private bool _disposed;

    static EcoPasteClient()
    {
        EnsureResolver();
    }

    private static void EnsureResolver()
    {
        if (Interlocked.Exchange(ref _resolverRegistered, 1) != 0)
        {
            return;
        }

        NativeLibrary.SetDllImportResolver(typeof(EcoPasteClient).Assembly, ResolveLibrary);
    }

    private static nint ResolveLibrary(string libraryName, Assembly assembly, DllImportSearchPath? searchPath)
    {
        if (libraryName != LibraryName)
        {
            return nint.Zero;
        }

        var overridePath = Environment.GetEnvironmentVariable("ECOPASTE_FFI_LIB_PATH");
        if (!string.IsNullOrWhiteSpace(overridePath) && File.Exists(overridePath))
        {
            if (NativeLibrary.TryLoad(overridePath, out var overrideHandle))
            {
                return overrideHandle;
            }
        }

        var candidateFileName = OperatingSystem.IsWindows()
            ? "ecopaste_ffi.dll"
            : OperatingSystem.IsMacOS()
                ? "libecopaste_ffi.dylib"
                : "libecopaste_ffi.so";

        var baseDir = AppContext.BaseDirectory;
        var localCandidate = Path.Combine(baseDir, candidateFileName);
        if (File.Exists(localCandidate) && NativeLibrary.TryLoad(localCandidate, out var localHandle))
        {
            return localHandle;
        }

        return NativeLibrary.TryLoad(libraryName, assembly, searchPath, out var defaultHandle)
            ? defaultHandle
            : nint.Zero;
    }

    public EcoPasteClient(string dataDirectory)
    {
        if (string.IsNullOrWhiteSpace(dataDirectory))
        {
            throw new ArgumentException("Data directory must not be empty.", nameof(dataDirectory));
        }

        var dirBytes = ToNullTerminatedUtf8(dataDirectory);
        _handle = ecopaste_engine_new(dirBytes);
        if (_handle == nint.Zero)
        {
            throw new EcoPasteCoreException($"Failed to initialize EcoPaste core engine at '{dataDirectory}'.");
        }
    }

    public void StartWatching() => Invoke<JsonElement>("start_watching");

    public void StopWatching() => Invoke<JsonElement>("stop_watching");

    public ClipboardItemDetail? IngestText(string text, string? sourceAppName = null) =>
        Invoke<ClipboardItemDetail?>("ingest_text", new { text, source_app_name = sourceAppName });

    public SearchPageResult Search(SearchQueryRequest query) =>
        Invoke<SearchPageResult>("search", query)
        ?? new SearchPageResult([], 0, false);

    public ClipboardItemDetail? GetItem(string id) =>
        Invoke<ClipboardItemDetail?>("get_item", new { id });

    public string? GetBlobPath(string hash)
    {
        var doc = Invoke<JsonElement>("read_blob_path", new { hash });
        return doc.TryGetProperty("path", out var prop) ? prop.GetString() : null;
    }

    public void CopyItem(string id, bool plainTextOnly = false) =>
        Invoke<JsonElement>("copy_item", new { id, plain_text_only = plainTextOnly });

    public void PasteItem(string id, bool plainTextOnly = false) =>
        Invoke<JsonElement>("paste_item", new { id, plain_text_only = plainTextOnly });

    public ClipboardItemDetail TogglePin(string id) =>
        Invoke<ClipboardItemDetail>("toggle_pin", new { id })
        ?? throw new EcoPasteCoreException("Empty response from toggle_pin.");

    public ClipboardItemDetail ToggleFavorite(string id) =>
        Invoke<ClipboardItemDetail>("toggle_favorite", new { id })
        ?? throw new EcoPasteCoreException("Empty response from toggle_favorite.");

    public ClipboardItemDetail UpdateNote(string id, string? note) =>
        Invoke<ClipboardItemDetail>("update_note", new { id, note })
        ?? throw new EcoPasteCoreException("Empty response from update_note.");

    public ClipboardItemDetail AssignGroup(string id, string? groupId) =>
        Invoke<ClipboardItemDetail>("assign_group", new { id, group_id = groupId })
        ?? throw new EcoPasteCoreException("Empty response from assign_group.");

    public bool DeleteItem(string id)
    {
        var doc = Invoke<JsonElement>("delete_item", new { id });
        return doc.TryGetProperty("deleted", out var prop) && prop.GetBoolean();
    }

    public ulong ClearHistory()
    {
        var doc = Invoke<JsonElement>("clear_history");
        return doc.TryGetProperty("deleted_count", out var prop) ? prop.GetUInt64() : 0;
    }

    public List<ClipboardGroupModel> ListGroups() =>
        Invoke<List<ClipboardGroupModel>>("list_groups") ?? [];

    public ClipboardGroupModel CreateGroup(string name, string? color = null) =>
        Invoke<ClipboardGroupModel>("create_group", new { name, color })
        ?? throw new EcoPasteCoreException("Empty response from create_group.");

    public bool DeleteGroup(string id)
    {
        var doc = Invoke<JsonElement>("delete_group", new { id });
        return doc.TryGetProperty("deleted", out var prop) && prop.GetBoolean();
    }

    public List<ActionDescriptorModel> ListActions(string itemId) =>
        Invoke<List<ActionDescriptorModel>>("list_actions", new { id = itemId }) ?? [];

    public ActionOutputModel RunAction(string itemId, string actionId, bool copyResult = false) =>
        Invoke<ActionOutputModel>("run_action", new { item_id = itemId, action_id = actionId, copy_result = copyResult })
        ?? throw new EcoPasteCoreException("Empty response from run_action.");

    public SettingsModel GetSettings() =>
        Invoke<SettingsModel>("get_settings")
        ?? throw new EcoPasteCoreException("Empty response from get_settings.");

    public SettingsModel UpdateSettings(SettingsModel settings) =>
        Invoke<SettingsModel>("update_settings", settings)
        ?? throw new EcoPasteCoreException("Empty response from update_settings.");

    public BackupInspectModel ExportBackup(string path, string password) =>
        Invoke<BackupInspectModel>("export_backup", new { path, password })
        ?? throw new EcoPasteCoreException("Empty response from export_backup.");

    public BackupInspectModel ImportBackup(string path, string password) =>
        Invoke<BackupInspectModel>("import_backup", new { path, password })
        ?? throw new EcoPasteCoreException("Empty response from import_backup.");

    public SyncReportModel SyncWithDirectory(string syncDir, string passphrase) =>
        Invoke<SyncReportModel>("sync_with_directory", new { sync_dir = syncDir, passphrase })
        ?? throw new EcoPasteCoreException("Empty response from sync_with_directory.");

    public ulong RunCasGc()
    {
        var doc = Invoke<JsonElement>("run_cas_gc");
        return doc.TryGetProperty("freed_bytes", out var prop) ? prop.GetUInt64() : 0;
    }

    public StorageStatsModel GetStorageStats() =>
        Invoke<StorageStatsModel>("storage_stats")
        ?? throw new EcoPasteCoreException("Empty response from storage_stats.");

    public string? PollEventJson(uint timeoutMs = 250)
    {
        ThrowIfDisposed();
        var ptr = ecopaste_engine_poll_event(_handle, timeoutMs);
        if (ptr == nint.Zero)
        {
            return null;
        }

        try
        {
            return Marshal.PtrToStringUTF8(ptr);
        }
        finally
        {
            ecopaste_string_free(ptr);
        }
    }

    private T? Invoke<T>(string method, object? parameters = null)
    {
        ThrowIfDisposed();
        var methodBytes = ToNullTerminatedUtf8(method);
        var paramsJson = parameters is null ? "{}" : JsonSerializer.Serialize(parameters, JsonOptions);
        var paramsBytes = ToNullTerminatedUtf8(paramsJson);

        var respPtr = ecopaste_engine_invoke(_handle, methodBytes, paramsBytes);
        if (respPtr == nint.Zero)
        {
            throw new EcoPasteCoreException($"Null FFI response from method '{method}'.");
        }

        string rawJson;
        try
        {
            rawJson = Marshal.PtrToStringUTF8(respPtr)
                ?? throw new EcoPasteCoreException($"Invalid UTF-8 FFI response from method '{method}'.");
        }
        finally
        {
            ecopaste_string_free(respPtr);
        }

        var envelope = JsonSerializer.Deserialize<FfiEnvelope<T>>(rawJson, JsonOptions)
            ?? throw new EcoPasteCoreException($"Malformed FFI envelope from method '{method}'.");

        if (!envelope.Ok)
        {
            throw new EcoPasteCoreException(envelope.Error ?? $"Rust core error in '{method}'.");
        }

        return envelope.Data;
    }

    private static byte[] ToNullTerminatedUtf8(string value)
    {
        var byteCount = Encoding.UTF8.GetByteCount(value);
        var buffer = new byte[byteCount + 1];
        Encoding.UTF8.GetBytes(value, buffer);
        buffer[byteCount] = 0;
        return buffer;
    }

    private void ThrowIfDisposed()
    {
        ObjectDisposedException.ThrowIf(_disposed, this);
    }

    public void Dispose()
    {
        if (_disposed)
        {
            return;
        }
        _disposed = true;
        if (_handle != nint.Zero)
        {
            ecopaste_engine_free(_handle);
            _handle = nint.Zero;
        }
    }

    [DllImport(LibraryName, CallingConvention = CallingConvention.Cdecl)]
    private static extern nint ecopaste_engine_new(byte[] dataDirUtf8);

    [DllImport(LibraryName, CallingConvention = CallingConvention.Cdecl)]
    private static extern void ecopaste_engine_free(nint ctx);

    [DllImport(LibraryName, CallingConvention = CallingConvention.Cdecl)]
    private static extern nint ecopaste_engine_invoke(nint ctx, byte[] methodUtf8, byte[] paramsJsonUtf8);

    [DllImport(LibraryName, CallingConvention = CallingConvention.Cdecl)]
    private static extern nint ecopaste_engine_poll_event(nint ctx, uint timeoutMs);

    [DllImport(LibraryName, CallingConvention = CallingConvention.Cdecl)]
    private static extern void ecopaste_string_free(nint ptr);
}
