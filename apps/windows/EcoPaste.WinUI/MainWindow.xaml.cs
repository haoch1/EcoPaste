using EcoPaste.Core.Interop;
using EcoPaste.Core.Models;
using EcoPaste.Core.ViewModels;
using EcoPaste.WinUI.Helpers;
using Microsoft.UI.Input;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Media.Imaging;
using Windows.System;
using Windows.UI.Core;

namespace EcoPaste.WinUI;

public sealed partial class MainWindow : Window
{
    private readonly EcoPasteClient _client;
    private readonly ClipboardViewModel _viewModel;

    public MainWindow(EcoPasteClient client, ClipboardViewModel viewModel)
    {
        _client = client;
        _viewModel = viewModel;
        InitializeComponent();

        SystemBackdrop = new MicaBackdrop();
        ExtendsContentIntoTitleBar = true;

        NativeWindowHelper.ConfigureFloatingPanel(this, 860, 560);
        NativeWindowHelper.RegisterToggleHotkey(this, ToggleWindowVisibility);
        Closed += (_, _) => NativeWindowHelper.UnregisterToggleHotkey(this);

        ItemsListView.ItemsSource = _viewModel.Items;
        ActionsRepeater.ItemsSource = _viewModel.AvailableActions;
        _viewModel.PropertyChanged += (_, args) =>
        {
            if (args.PropertyName == nameof(ClipboardViewModel.SelectedDetail))
            {
                DispatcherQueue.TryEnqueue(SyncDetailPane);
            }
            else if (args.PropertyName == nameof(ClipboardViewModel.StatusMessage))
            {
                DispatcherQueue.TryEnqueue(() => StatusText.Text = _viewModel.StatusMessage);
            }
        };

        StatusText.Text = _viewModel.StatusMessage;
        SyncDetailPane();
    }

    private void ToggleWindowVisibility()
    {
        DispatcherQueue.TryEnqueue(() =>
        {
            var currentlyVisible = NativeWindowHelper.IsVisible(this);
            NativeWindowHelper.SetVisible(this, !currentlyVisible);
            if (!currentlyVisible)
            {
                _viewModel.RefreshItems();
                SearchBox.Focus(FocusState.Programmatic);
            }
        });
    }

    private void SyncDetailPane()
    {
        var detail = _viewModel.SelectedDetail;
        if (detail is null)
        {
            PreviewTextBox.Text = string.Empty;
            NoteBox.Text = string.Empty;
            PreviewImage.Visibility = Visibility.Collapsed;
            PreviewImage.Source = null;
            return;
        }

        NoteBox.Text = detail.Note ?? string.Empty;

        if (detail.Kind == "image")
        {
            var hash = detail.ThumbnailBlob?.Hash ?? detail.ImageBlob?.Hash;
            var path = hash is not null ? _client.GetBlobPath(hash) : null;
            if (!string.IsNullOrEmpty(path) && File.Exists(path))
            {
                PreviewImage.Source = new BitmapImage(new Uri(path));
                PreviewImage.Visibility = Visibility.Visible;
            }
            else
            {
                PreviewImage.Visibility = Visibility.Collapsed;
            }

            PreviewTextBox.Text = string.IsNullOrWhiteSpace(detail.OcrText)
                ? detail.PreviewText
                : $"[OCR]\n{detail.OcrText}";
        }
        else
        {
            PreviewImage.Visibility = Visibility.Collapsed;
            PreviewImage.Source = null;
            PreviewTextBox.Text = detail.PlainText
                ?? (detail.FilePaths.Count > 0 ? string.Join(Environment.NewLine, detail.FilePaths) : detail.PreviewText);
        }
    }

    private void SearchBox_TextChanged(object sender, TextChangedEventArgs e)
    {
        _viewModel.Keyword = SearchBox.Text;
    }

    private void FavToggle_Click(object sender, RoutedEventArgs e)
    {
        _viewModel.OnlyFavorited = FavToggle.IsChecked == true;
    }

    private void KindFilter_Checked(object sender, RoutedEventArgs e)
    {
        if (sender is RadioButton rb)
        {
            var tag = rb.Tag as string;
            _viewModel.SelectedKind = string.IsNullOrEmpty(tag) ? null : tag;
        }
    }

    private void ItemsListView_SelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        _viewModel.SelectedSummary = ItemsListView.SelectedItem as ClipboardItemSummary;
    }

    private void ItemsListView_DoubleTapped(object sender, DoubleTappedRoutedEventArgs e)
    {
        _viewModel.PasteSelected(plainTextOnly: false);
        NativeWindowHelper.SetVisible(this, false);
    }

    private void PasteButton_Click(object sender, RoutedEventArgs e)
    {
        _viewModel.PasteSelected(plainTextOnly: false);
        NativeWindowHelper.SetVisible(this, false);
    }

    private void PastePlainButton_Click(object sender, RoutedEventArgs e)
    {
        _viewModel.PasteSelected(plainTextOnly: true);
        NativeWindowHelper.SetVisible(this, false);
    }

    private void PinButton_Click(object sender, RoutedEventArgs e) => _viewModel.TogglePinSelected();

    private void FavoriteButton_Click(object sender, RoutedEventArgs e) => _viewModel.ToggleFavoriteSelected();

    private void DeleteButton_Click(object sender, RoutedEventArgs e) => _viewModel.DeleteSelected();

    private void TransformAction_Click(object sender, RoutedEventArgs e)
    {
        if (sender is Button btn && btn.Tag is string actionId)
        {
            var result = _viewModel.ExecuteAction(actionId, copyResult: true);
            if (!string.IsNullOrEmpty(result))
            {
                PreviewTextBox.Text = result;
            }
        }
    }

    private void SaveNote_Click(object sender, RoutedEventArgs e)
    {
        if (_viewModel.SelectedSummary is null) return;
        _client.UpdateNote(_viewModel.SelectedSummary.Id, NoteBox.Text);
        _viewModel.RefreshItems();
    }

    private async void SettingsButton_Click(object sender, RoutedEventArgs e)
    {
        var stats = _client.GetStorageStats();
        var panel = new StackPanel { Spacing = 10 };
        panel.Children.Add(new TextBlock
        {
            Text = $"活跃记录: {stats.ActiveItemCount} 条 · 置顶: {stats.PinnedItemCount} · 收藏: {stats.FavoritedItemCount}\n" +
                   $"SQLite: {stats.DbSizeBytes / 1024} KB · CAS 对象: {stats.CasBlobCount} 个 ({stats.CasSizeBytes / 1024} KB)"
        });

        var passBox = new PasswordBox { PlaceholderText = "备份 / 同步加密口令" };
        var pathBox = new TextBox
        {
            PlaceholderText = "备份文件路径 (.ecopastebak) 或同步目录路径",
            Text = Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory),
                "ecopaste-backup.ecopastebak")
        };
        panel.Children.Add(pathBox);
        panel.Children.Add(passBox);

        var actionsRow = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        var exportBtn = new Button { Content = "加密导出" };
        exportBtn.Click += (_, _) =>
        {
            if (!string.IsNullOrWhiteSpace(pathBox.Text) && !string.IsNullOrWhiteSpace(passBox.Password))
            {
                _viewModel.ExportBackup(pathBox.Text, passBox.Password);
            }
        };
        var importBtn = new Button { Content = "解密导入" };
        importBtn.Click += (_, _) =>
        {
            if (!string.IsNullOrWhiteSpace(pathBox.Text) && !string.IsNullOrWhiteSpace(passBox.Password))
            {
                _viewModel.ImportBackup(pathBox.Text, passBox.Password);
            }
        };
        var gcBtn = new Button { Content = "回收 CAS 缓存" };
        gcBtn.Click += (_, _) =>
        {
            var freed = _client.RunCasGc();
            StatusText.Text = $"CAS GC freed {freed} bytes";
        };
        var clearBtn = new Button { Content = "清空未置顶历史" };
        clearBtn.Click += (_, _) => _viewModel.ClearHistory();

        actionsRow.Children.Add(exportBtn);
        actionsRow.Children.Add(importBtn);
        actionsRow.Children.Add(gcBtn);
        actionsRow.Children.Add(clearBtn);
        panel.Children.Add(actionsRow);

        var dialog = new ContentDialog
        {
            Title = "设置、加密备份与本地同步",
            Content = panel,
            CloseButtonText = "关闭",
            XamlRoot = RootGrid.XamlRoot
        };
        await dialog.ShowAsync();
    }

    private void RootGrid_KeyDown(object sender, KeyRoutedEventArgs e)
    {
        if (e.Key == VirtualKey.Escape)
        {
            NativeWindowHelper.SetVisible(this, false);
            e.Handled = true;
        }
        else if (e.Key == VirtualKey.Enter && !ReferenceEquals(FocusManager.GetFocusedElement(RootGrid.XamlRoot), NoteBox))
        {
            var shift = InputKeyboardSource.GetKeyStateForCurrentThread(VirtualKey.Shift)
                .HasFlag(CoreVirtualKeyStates.Down);
            _viewModel.PasteSelected(plainTextOnly: shift);
            NativeWindowHelper.SetVisible(this, false);
            e.Handled = true;
        }
        else if (e.Key == VirtualKey.Down && ItemsListView.Items.Count > 0)
        {
            var next = Math.Min(ItemsListView.SelectedIndex + 1, ItemsListView.Items.Count - 1);
            ItemsListView.SelectedIndex = next;
            e.Handled = true;
        }
        else if (e.Key == VirtualKey.Up && ItemsListView.Items.Count > 0)
        {
            var prev = Math.Max(ItemsListView.SelectedIndex - 1, 0);
            ItemsListView.SelectedIndex = prev;
            e.Handled = true;
        }
    }
}
