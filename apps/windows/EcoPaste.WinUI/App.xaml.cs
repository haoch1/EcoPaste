using EcoPaste.Core.Interop;
using EcoPaste.Core.ViewModels;
using Microsoft.UI.Xaml;

namespace EcoPaste.WinUI;

public partial class App : Application
{
    private MainWindow? _window;
    private EcoPasteClient? _client;
    private ClipboardViewModel? _viewModel;

    public App()
    {
        InitializeComponent();
    }

    protected override void OnLaunched(LaunchActivatedEventArgs args)
    {
        var dataDir = Path.Combine(
            Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
            "EcoPasteNext");
        Directory.CreateDirectory(dataDir);

        _client = new EcoPasteClient(dataDir);
        _viewModel = new ClipboardViewModel(_client);
        _viewModel.Start();

        _window = new MainWindow(_client, _viewModel);
        _window.Closed += OnMainWindowClosed;
        _window.Activate();
    }

    private void OnMainWindowClosed(object sender, WindowEventArgs args)
    {
        _viewModel?.Dispose();
        _client?.Dispose();
    }
}
