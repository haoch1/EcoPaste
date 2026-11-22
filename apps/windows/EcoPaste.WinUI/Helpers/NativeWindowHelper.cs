using System.Runtime.InteropServices;
using Microsoft.UI;
using Microsoft.UI.Windowing;
using Microsoft.UI.Xaml;
using Windows.Graphics;
using WinRT.Interop;

namespace EcoPaste.WinUI.Helpers;

/// <summary>
/// Win32 native window helpers for always-on-top floating panel behavior and global Alt+V hotkey.
/// </summary>
internal static class NativeWindowHelper
{
    private const int HotkeyId = 0xEC01;
    private const uint ModAlt = 0x0001;
    private const uint ModNoRepeat = 0x4000;
    private const uint VkV = 0x56;
    private const uint WmHotkey = 0x0312;
    private const int GwlWndProc = -4;

    private delegate nint WndProcDelegate(nint hWnd, uint msg, nint wParam, nint lParam);

    private static WndProcDelegate? _subclassDelegate;
    private static nint _originalWndProc;

    public static void ConfigureFloatingPanel(Window window, int width, int height)
    {
        var hwnd = WindowNative.GetWindowHandle(window);
        var windowId = Win32Interop.GetWindowIdFromWindow(hwnd);
        var appWindow = AppWindow.GetFromWindowId(windowId);

        appWindow.Resize(new SizeInt32(width, height));
        if (appWindow.Presenter is OverlappedPresenter presenter)
        {
            presenter.IsAlwaysOnTop = true;
            presenter.IsMaximizable = false;
            presenter.IsMinimizable = false;
            presenter.IsResizable = true;
        }

        // Center panel on the active display work area.
        var displayArea = DisplayArea.GetFromWindowId(windowId, DisplayAreaFallback.Primary);
        if (displayArea is not null)
        {
            var work = displayArea.WorkArea;
            var x = work.X + (work.Width - width) / 2;
            var y = work.Y + (work.Height - height) / 3;
            appWindow.Move(new PointInt32(x, y));
        }
    }

    public static void RegisterToggleHotkey(Window window, Action onTriggered)
    {
        var hwnd = WindowNative.GetWindowHandle(window);
        RegisterHotKey(hwnd, HotkeyId, ModAlt | ModNoRepeat, VkV);

        _subclassDelegate = (hWnd, msg, wParam, lParam) =>
        {
            if (msg == WmHotkey && wParam == HotkeyId)
            {
                onTriggered();
                return nint.Zero;
            }
            return CallWindowProc(_originalWndProc, hWnd, msg, wParam, lParam);
        };

        var newProcPtr = Marshal.GetFunctionPointerForDelegate(_subclassDelegate);
        _originalWndProc = SetWindowLongPtr(hwnd, GwlWndProc, newProcPtr);
    }

    public static void UnregisterToggleHotkey(Window window)
    {
        var hwnd = WindowNative.GetWindowHandle(window);
        UnregisterHotKey(hwnd, HotkeyId);
        if (_originalWndProc != nint.Zero)
        {
            SetWindowLongPtr(hwnd, GwlWndProc, _originalWndProc);
            _originalWndProc = nint.Zero;
        }
    }

    public static void SetVisible(Window window, bool visible)
    {
        var hwnd = WindowNative.GetWindowHandle(window);
        var windowId = Win32Interop.GetWindowIdFromWindow(hwnd);
        var appWindow = AppWindow.GetFromWindowId(windowId);
        if (visible)
        {
            appWindow.Show();
            window.Activate();
        }
        else
        {
            appWindow.Hide();
        }
    }

    public static bool IsVisible(Window window)
    {
        var hwnd = WindowNative.GetWindowHandle(window);
        var windowId = Win32Interop.GetWindowIdFromWindow(hwnd);
        var appWindow = AppWindow.GetFromWindowId(windowId);
        return appWindow.IsVisible;
    }

    [DllImport("user32.dll", SetLastError = true)]
    private static extern bool RegisterHotKey(nint hWnd, int id, uint fsModifiers, uint vk);

    [DllImport("user32.dll", SetLastError = true)]
    private static extern bool UnregisterHotKey(nint hWnd, int id);

    [DllImport("user32.dll", EntryPoint = "SetWindowLongPtrW", SetLastError = true)]
    private static extern nint SetWindowLongPtr(nint hWnd, int nIndex, nint dwNewLong);

    [DllImport("user32.dll", EntryPoint = "CallWindowProcW")]
    private static extern nint CallWindowProc(nint lpPrevWndFunc, nint hWnd, uint msg, nint wParam, nint lParam);
}
