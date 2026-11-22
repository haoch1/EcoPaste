using EcoPaste.Core.Interop;
using EcoPaste.Core.Models;
using Xunit;

namespace EcoPaste.Core.Tests;

public sealed class RustFfiIntegrationTests
{
    private static string CreateTempDir()
    {
        var path = Path.Combine(Path.GetTempPath(), "ecopaste-dotnet-test-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(path);
        return path;
    }

    [Fact]
    public void FullLifecycle_IngestSearchActionsBackupAndSync_ViaRustFfi()
    {
        var dirA = CreateTempDir();
        var dirB = CreateTempDir();
        var syncDir = CreateTempDir();
        var backupFile = Path.Combine(dirA, "snapshot.ecopastebak");

        try
        {
            using var clientA = new EcoPasteClient(dirA);
            var item = clientA.IngestText("{\"name\":\"剪贴板工具\",\"lang\":\"rust\"}", "Terminal");
            Assert.NotNull(item);
            Assert.Equal("text", item!.Kind);

            // Event pushed across FFI boundary.
            var ev = clientA.PollEventJson(300);
            Assert.NotNull(ev);
            Assert.Contains("item_captured", ev!);

            // Single CJK char & Pinyin initials search via Rust FTS5 engine.
            var byPinyin = clientA.Search(new SearchQueryRequest(Keyword: "jtb"));
            Assert.Equal(1UL, byPinyin.Total);
            Assert.Equal(item.Id, byPinyin.Items[0].Id);

            // Developer Action pipeline execution.
            var actions = clientA.ListActions(item.Id);
            Assert.Contains(actions, a => a.Id == "format_json");
            var formatted = clientA.RunAction(item.Id, "format_json", copyResult: false);
            Assert.Equal("transformed_text", formatted.Type);
            Assert.Contains("\n", formatted.Text);

            // Pin & Backup export.
            var pinned = clientA.TogglePin(item.Id);
            Assert.True(pinned.Pinned);
            var exported = clientA.ExportBackup(backupFile, "test-pass-2026");
            Assert.Equal(1UL, exported.ItemCount);

            // E2EE Directory Sync from Device A -> Device B.
            var pushReport = clientA.SyncWithDirectory(syncDir, "sync-passphrase");
            Assert.Equal(1UL, pushReport.PushedItems);

            using var clientB = new EcoPasteClient(dirB);
            var pullReport = clientB.SyncWithDirectory(syncDir, "sync-passphrase");
            Assert.Equal(1UL, pullReport.PulledItems);

            var syncedItem = clientB.GetItem(item.Id);
            Assert.NotNull(syncedItem);
            Assert.True(syncedItem!.Pinned);
        }
        finally
        {
            Directory.Delete(dirA, recursive: true);
            Directory.Delete(dirB, recursive: true);
            Directory.Delete(syncDir, recursive: true);
        }
    }
}
