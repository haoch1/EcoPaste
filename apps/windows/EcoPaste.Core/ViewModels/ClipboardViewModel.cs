using System.Collections.ObjectModel;
using System.ComponentModel;
using System.Runtime.CompilerServices;
using EcoPaste.Core.Interop;
using EcoPaste.Core.Models;

namespace EcoPaste.Core.ViewModels;

/// <summary>
/// Thin UI-agnostic MVVM ViewModel consumed by EcoPaste.WinUI.
/// Delegates all persistence, multilingual search, actions, backup, and sync to the Rust core.
/// </summary>
public sealed class ClipboardViewModel : INotifyPropertyChanged, IDisposable
{
    private readonly EcoPasteClient _client;
    private readonly CancellationTokenSource _eventLoopCts = new();
    private readonly SynchronizationContext? _uiContext;

    private string _keyword = string.Empty;
    private string? _selectedKind;
    private bool _onlyFavorited;
    private ClipboardItemSummary? _selectedSummary;
    private ClipboardItemDetail? _selectedDetail;
    private StorageStatsModel? _stats;
    private string _statusMessage = "Ready";

    public ObservableCollection<ClipboardItemSummary> Items { get; } = [];
    public ObservableCollection<ActionDescriptorModel> AvailableActions { get; } = [];

    public event PropertyChangedEventHandler? PropertyChanged;

    public ClipboardViewModel(EcoPasteClient client)
    {
        _client = client;
        _uiContext = SynchronizationContext.Current;
    }

    public string Keyword
    {
        get => _keyword;
        set
        {
            if (SetField(ref _keyword, value))
            {
                RefreshItems();
            }
        }
    }

    public string? SelectedKind
    {
        get => _selectedKind;
        set
        {
            if (SetField(ref _selectedKind, value))
            {
                RefreshItems();
            }
        }
    }

    public bool OnlyFavorited
    {
        get => _onlyFavorited;
        set
        {
            if (SetField(ref _onlyFavorited, value))
            {
                RefreshItems();
            }
        }
    }

    public ClipboardItemSummary? SelectedSummary
    {
        get => _selectedSummary;
        set
        {
            if (SetField(ref _selectedSummary, value))
            {
                LoadSelectedDetail(value?.Id);
            }
        }
    }

    public ClipboardItemDetail? SelectedDetail
    {
        get => _selectedDetail;
        private set => SetField(ref _selectedDetail, value);
    }

    public StorageStatsModel? Stats
    {
        get => _stats;
        private set => SetField(ref _stats, value);
    }

    public string StatusMessage
    {
        get => _statusMessage;
        private set => SetField(ref _statusMessage, value);
    }

    public void Start()
    {
        _client.StartWatching();
        RefreshItems();
        StartEventPump();
    }

    public void RefreshItems()
    {
        var page = _client.Search(new SearchQueryRequest(
            Keyword: string.IsNullOrWhiteSpace(_keyword) ? null : _keyword,
            Kind: _selectedKind,
            OnlyFavorited: _onlyFavorited,
            Limit: 100,
            Offset: 0));

        Items.Clear();
        foreach (var item in page.Items)
        {
            Items.Add(item);
        }

        Stats = _client.GetStorageStats();
        StatusMessage = $"{page.Total} items";

        if (Items.Count > 0 && (SelectedSummary is null || Items.All(i => i.Id != SelectedSummary.Id)))
        {
            SelectedSummary = Items[0];
        }
        else if (Items.Count == 0)
        {
            SelectedSummary = null;
        }
    }

    public void PasteSelected(bool plainTextOnly = false)
    {
        if (SelectedSummary is null) return;
        _client.PasteItem(SelectedSummary.Id, plainTextOnly);
        StatusMessage = plainTextOnly ? "Pasted as plain text" : "Pasted";
    }

    public void CopySelected(bool plainTextOnly = false)
    {
        if (SelectedSummary is null) return;
        _client.CopyItem(SelectedSummary.Id, plainTextOnly);
        StatusMessage = "Copied to clipboard";
    }

    public void TogglePinSelected()
    {
        if (SelectedSummary is null) return;
        _client.TogglePin(SelectedSummary.Id);
        RefreshItems();
    }

    public void ToggleFavoriteSelected()
    {
        if (SelectedSummary is null) return;
        _client.ToggleFavorite(SelectedSummary.Id);
        RefreshItems();
    }

    public void DeleteSelected()
    {
        if (SelectedSummary is null) return;
        _client.DeleteItem(SelectedSummary.Id);
        RefreshItems();
    }

    public string? ExecuteAction(string actionId, bool copyResult = true)
    {
        if (SelectedSummary is null) return null;
        var output = _client.RunAction(SelectedSummary.Id, actionId, copyResult);
        StatusMessage = $"Executed action: {actionId}";
        return output.Text ?? output.Url;
    }

    public void ClearHistory()
    {
        var removed = _client.ClearHistory();
        StatusMessage = $"Cleared {removed} unpinned items";
        RefreshItems();
    }

    public void ExportBackup(string path, string password)
    {
        var info = _client.ExportBackup(path, password);
        StatusMessage = $"Exported {info.ItemCount} items ({info.BlobCount} blobs)";
    }

    public void ImportBackup(string path, string password)
    {
        var info = _client.ImportBackup(path, password);
        StatusMessage = $"Imported {info.ItemCount} items";
        RefreshItems();
    }

    public void SyncDirectory(string syncDir, string passphrase)
    {
        var report = _client.SyncWithDirectory(syncDir, passphrase);
        StatusMessage = $"Synced: ↑{report.PushedItems} ↓{report.PulledItems}";
        RefreshItems();
    }

    private void LoadSelectedDetail(string? id)
    {
        AvailableActions.Clear();
        if (string.IsNullOrEmpty(id))
        {
            SelectedDetail = null;
            return;
        }

        SelectedDetail = _client.GetItem(id);
        foreach (var act in _client.ListActions(id))
        {
            AvailableActions.Add(act);
        }
    }

    private void StartEventPump()
    {
        _ = Task.Run(() =>
        {
            while (!_eventLoopCts.IsCancellationRequested)
            {
                var ev = _client.PollEventJson(250);
                if (ev is null) continue;

                if (_uiContext is not null)
                {
                    _uiContext.Post(_ => RefreshItems(), null);
                }
                else
                {
                    RefreshItems();
                }
            }
        }, _eventLoopCts.Token);
    }

    private bool SetField<T>(ref T field, T value, [CallerMemberName] string? propertyName = null)
    {
        if (EqualityComparer<T>.Default.Equals(field, value))
        {
            return false;
        }
        field = value;
        PropertyChanged?.Invoke(this, new PropertyChangedEventArgs(propertyName));
        return true;
    }

    public void Dispose()
    {
        _eventLoopCts.Cancel();
        _client.StopWatching();
        _eventLoopCts.Dispose();
    }
}
