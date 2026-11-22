//! Windows native desktop integration (single-instance mutex, system tray icon + context menu,
//! global Alt+V hotkey, DWM rounded dark frame, taskbar icon, and focus-restoring hide/show).

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SystemCommand {
    TogglePanel,
    ShowPanel,
    OpenSettings,
    ToggleWatching,
    Quit,
}

#[cfg(target_os = "windows")]
mod imp {
    use super::SystemCommand;
    use std::ffi::c_void;
    use std::mem::size_of;
    use std::sync::atomic::{AtomicIsize, Ordering};
    use std::sync::{mpsc, OnceLock};

    use raw_window_handle::RawWindowHandle;
    use windows::core::PCWSTR;
    use windows::Win32::Foundation::{
        GetLastError, ERROR_ALREADY_EXISTS, HINSTANCE, HWND, LPARAM, LRESULT, POINT, WPARAM,
    };
    use windows::Win32::Graphics::Dwm::{
        DwmSetWindowAttribute, DWMWA_USE_IMMERSIVE_DARK_MODE, DWMWA_WINDOW_CORNER_PREFERENCE,
        DWMWCP_ROUND,
    };
    use windows::Win32::System::LibraryLoader::GetModuleHandleW;
    use windows::Win32::System::Threading::CreateMutexW;
    use windows::Win32::UI::Input::KeyboardAndMouse::{
        RegisterHotKey, UnregisterHotKey, HOT_KEY_MODIFIERS, MOD_ALT, MOD_NOREPEAT,
    };
    use windows::Win32::UI::Shell::{
        Shell_NotifyIconW, NIF_ICON, NIF_MESSAGE, NIF_TIP, NIM_ADD, NIM_DELETE, NOTIFYICONDATAW,
    };
    use windows::Win32::UI::WindowsAndMessaging::{
        AppendMenuW, CreatePopupMenu, CreateWindowExW, DefWindowProcW, DestroyMenu, DestroyWindow,
        DispatchMessageW, FindWindowW, GetCursorPos, GetMessageW, IsWindowVisible, LoadImageW,
        PostMessageW, PostQuitMessage, RegisterClassW, SendMessageW, SetForegroundWindow,
        SetWindowPos, ShowWindow, TrackPopupMenu, TranslateMessage, HICON, HWND_MESSAGE,
        HWND_TOPMOST, ICON_BIG, ICON_SMALL, IMAGE_ICON, LR_DEFAULTSIZE, LR_SHARED, MF_SEPARATOR,
        MF_STRING, MSG, SWP_NOMOVE, SWP_NOSIZE, SWP_SHOWWINDOW, SW_HIDE, SW_RESTORE, SW_SHOW,
        TPM_BOTTOMALIGN, TPM_LEFTALIGN, TPM_RETURNCMD, WM_DESTROY, WM_HOTKEY, WM_LBUTTONUP,
        WM_RBUTTONUP, WM_SETICON, WM_USER, WNDCLASSW,
    };

    const HOTKEY_ID: i32 = 0xEC01;
    const VK_V: u32 = 0x56;
    const WM_TRAYICON: u32 = WM_USER + 0x101;
    const WM_SHOW_EXISTING: u32 = WM_USER + 0x102;
    const TRAY_UID: u32 = 1;

    const MENU_TOGGLE: usize = 1001;
    const MENU_SETTINGS: usize = 1002;
    const MENU_WATCH: usize = 1003;
    const MENU_QUIT: usize = 1004;

    static CMD_TX: OnceLock<mpsc::Sender<SystemCommand>> = OnceLock::new();
    static MAIN_HWND: AtomicIsize = AtomicIsize::new(0);
    static HELPER_HWND: AtomicIsize = AtomicIsize::new(0);
    static SINGLE_INSTANCE_MUTEX: AtomicIsize = AtomicIsize::new(0);

    fn wide(s: &str) -> Vec<u16> {
        s.encode_utf16().chain(std::iter::once(0)).collect()
    }

    /// Ensure only one EcoPaste process runs. Returns `false` if another instance is already active
    /// (after signaling it to pop open).
    pub fn ensure_single_instance() -> bool {
        let name = wide("Local\\EcoPasteGpuiSingleInstanceV2");
        unsafe {
            match CreateMutexW(None, true, PCWSTR(name.as_ptr())) {
                Ok(handle) => {
                    if GetLastError() == ERROR_ALREADY_EXISTS {
                        let cls = wide("EcoPasteTrayHelperClass");
                        if let Ok(existing) = FindWindowW(PCWSTR(cls.as_ptr()), PCWSTR::null()) {
                            if !existing.0.is_null() {
                                let _ =
                                    PostMessageW(existing, WM_SHOW_EXISTING, WPARAM(0), LPARAM(0));
                            }
                        }
                        return false;
                    }
                    SINGLE_INSTANCE_MUTEX.store(handle.0 as isize, Ordering::SeqCst);
                    true
                }
                Err(_) => true,
            }
        }
    }

    pub fn register_main_window(raw: RawWindowHandle, dark_mode: bool) {
        if let RawWindowHandle::Win32(h) = raw {
            let hwnd = HWND(h.hwnd.get() as *mut c_void);
            MAIN_HWND.store(hwnd.0 as isize, Ordering::SeqCst);
            apply_window_chrome(hwnd, dark_mode);
            apply_window_icon(hwnd);
        }
    }

    pub fn apply_theme_chrome(dark_mode: bool) {
        let raw = MAIN_HWND.load(Ordering::SeqCst);
        if raw != 0 {
            apply_window_chrome(HWND(raw as *mut c_void), dark_mode);
        }
    }

    fn apply_window_chrome(hwnd: HWND, dark_mode: bool) {
        unsafe {
            let dark: i32 = i32::from(dark_mode);
            let _ = DwmSetWindowAttribute(
                hwnd,
                DWMWA_USE_IMMERSIVE_DARK_MODE,
                &dark as *const i32 as *const c_void,
                size_of::<i32>() as u32,
            );
            let corner = DWMWCP_ROUND;
            let _ = DwmSetWindowAttribute(
                hwnd,
                DWMWA_WINDOW_CORNER_PREFERENCE,
                &corner as *const _ as *const c_void,
                size_of::<u32>() as u32,
            );
            let _ = SetWindowPos(
                hwnd,
                HWND_TOPMOST,
                0,
                0,
                0,
                0,
                SWP_NOMOVE | SWP_NOSIZE | SWP_SHOWWINDOW,
            );
        }
    }

    fn load_embedded_icon(size: i32) -> Option<HICON> {
        unsafe {
            let module = GetModuleHandleW(PCWSTR::null()).ok()?;
            // winresource compiles the first icon at ordinal resource ID 1 (MAKEINTRESOURCEW(1)).
            let handle = LoadImageW(
                HINSTANCE(module.0),
                PCWSTR(std::ptr::without_provenance(1)),
                IMAGE_ICON,
                size,
                size,
                LR_SHARED | LR_DEFAULTSIZE,
            )
            .ok()?;
            Some(HICON(handle.0))
        }
    }

    fn apply_window_icon(hwnd: HWND) {
        unsafe {
            if let Some(big) = load_embedded_icon(32) {
                SendMessageW(
                    hwnd,
                    WM_SETICON,
                    WPARAM(ICON_BIG as usize),
                    LPARAM(big.0 as isize),
                );
            }
            if let Some(small) = load_embedded_icon(16) {
                SendMessageW(
                    hwnd,
                    WM_SETICON,
                    WPARAM(ICON_SMALL as usize),
                    LPARAM(small.0 as isize),
                );
            }
        }
    }

    pub fn show_main_window() {
        let raw = MAIN_HWND.load(Ordering::SeqCst);
        if raw == 0 {
            return;
        }
        let hwnd = HWND(raw as *mut c_void);
        unsafe {
            let _ = ShowWindow(hwnd, SW_SHOW);
            let _ = ShowWindow(hwnd, SW_RESTORE);
            let _ = SetWindowPos(
                hwnd,
                HWND_TOPMOST,
                0,
                0,
                0,
                0,
                SWP_NOMOVE | SWP_NOSIZE | SWP_SHOWWINDOW,
            );
            let _ = SetForegroundWindow(hwnd);
        }
    }

    pub fn hide_main_window() {
        let raw = MAIN_HWND.load(Ordering::SeqCst);
        if raw == 0 {
            return;
        }
        let hwnd = HWND(raw as *mut c_void);
        unsafe {
            let _ = ShowWindow(hwnd, SW_HIDE);
        }
    }

    pub fn toggle_main_window() -> bool {
        let raw = MAIN_HWND.load(Ordering::SeqCst);
        if raw == 0 {
            return false;
        }
        let hwnd = HWND(raw as *mut c_void);
        unsafe {
            if IsWindowVisible(hwnd).as_bool() {
                let _ = ShowWindow(hwnd, SW_HIDE);
                false
            } else {
                show_main_window();
                true
            }
        }
    }

    pub fn start_system_integration(tx: mpsc::Sender<SystemCommand>) {
        let _ = CMD_TX.set(tx);
        std::thread::Builder::new()
            .name("ecopaste-win32-tray".into())
            .spawn(|| unsafe {
                let Ok(hinstance) = GetModuleHandleW(PCWSTR::null()) else {
                    return;
                };
                let hinst = HINSTANCE(hinstance.0);
                let class_name = wide("EcoPasteTrayHelperClass");
                let wc = WNDCLASSW {
                    lpfnWndProc: Some(helper_wnd_proc),
                    hInstance: hinst,
                    lpszClassName: PCWSTR(class_name.as_ptr()),
                    ..Default::default()
                };
                RegisterClassW(&wc);

                let Ok(hwnd) = CreateWindowExW(
                    Default::default(),
                    PCWSTR(class_name.as_ptr()),
                    PCWSTR(class_name.as_ptr()),
                    Default::default(),
                    0,
                    0,
                    0,
                    0,
                    HWND_MESSAGE,
                    None,
                    hinst,
                    None,
                ) else {
                    return;
                };
                HELPER_HWND.store(hwnd.0 as isize, Ordering::SeqCst);

                // Register global Alt+V hotkey.
                let _ = RegisterHotKey(
                    hwnd,
                    HOTKEY_ID,
                    HOT_KEY_MODIFIERS(MOD_ALT.0 | MOD_NOREPEAT.0),
                    VK_V,
                );

                // Add Windows system tray icon with tooltip.
                let mut nid = NOTIFYICONDATAW {
                    cbSize: size_of::<NOTIFYICONDATAW>() as u32,
                    hWnd: hwnd,
                    uID: TRAY_UID,
                    uFlags: NIF_ICON | NIF_MESSAGE | NIF_TIP,
                    uCallbackMessage: WM_TRAYICON,
                    hIcon: load_embedded_icon(16).unwrap_or_default(),
                    ..Default::default()
                };
                let tip = "EcoPaste — 剪贴板管理 (Alt+V)";
                for (dst, src) in nid.szTip.iter_mut().zip(tip.encode_utf16()) {
                    *dst = src;
                }
                let _ = Shell_NotifyIconW(NIM_ADD, &nid);

                let mut msg = MSG::default();
                while GetMessageW(&mut msg, None, 0, 0).as_bool() {
                    let _ = TranslateMessage(&msg);
                    DispatchMessageW(&msg);
                }

                let _ = Shell_NotifyIconW(NIM_DELETE, &nid);
                let _ = UnregisterHotKey(hwnd, HOTKEY_ID);
            })
            .ok();
    }

    pub fn shutdown_system_integration() {
        let raw = HELPER_HWND.swap(0, Ordering::SeqCst);
        if raw != 0 {
            unsafe {
                let _ = PostMessageW(
                    HWND(raw as *mut c_void),
                    windows::Win32::UI::WindowsAndMessaging::WM_CLOSE,
                    WPARAM(0),
                    LPARAM(0),
                );
            }
        }
    }

    unsafe extern "system" fn helper_wnd_proc(
        hwnd: HWND,
        msg: u32,
        wparam: WPARAM,
        lparam: LPARAM,
    ) -> LRESULT {
        match msg {
            WM_HOTKEY if wparam.0 as i32 == HOTKEY_ID => {
                if let Some(tx) = CMD_TX.get() {
                    let _ = tx.send(SystemCommand::TogglePanel);
                }
                LRESULT(0)
            }
            WM_SHOW_EXISTING => {
                if let Some(tx) = CMD_TX.get() {
                    let _ = tx.send(SystemCommand::ShowPanel);
                }
                LRESULT(0)
            }
            WM_TRAYICON => {
                let event = (lparam.0 & 0xFFFF) as u32;
                if event == WM_LBUTTONUP {
                    if let Some(tx) = CMD_TX.get() {
                        let _ = tx.send(SystemCommand::TogglePanel);
                    }
                } else if event == WM_RBUTTONUP {
                    show_tray_menu(hwnd);
                }
                LRESULT(0)
            }
            windows::Win32::UI::WindowsAndMessaging::WM_CLOSE => {
                let _ = DestroyWindow(hwnd);
                LRESULT(0)
            }
            WM_DESTROY => {
                PostQuitMessage(0);
                LRESULT(0)
            }
            _ => DefWindowProcW(hwnd, msg, wparam, lparam),
        }
    }

    unsafe fn show_tray_menu(hwnd: HWND) {
        let Ok(menu) = CreatePopupMenu() else {
            return;
        };
        let t_toggle = wide("打开 / 隐藏剪贴板 (Alt+V)");
        let t_settings = wide("设置与数据管理...");
        let t_watch = wide("暂停 / 恢复监听");
        let t_quit = wide("退出 EcoPaste");

        let _ = AppendMenuW(menu, MF_STRING, MENU_TOGGLE, PCWSTR(t_toggle.as_ptr()));
        let _ = AppendMenuW(menu, MF_STRING, MENU_SETTINGS, PCWSTR(t_settings.as_ptr()));
        let _ = AppendMenuW(menu, MF_STRING, MENU_WATCH, PCWSTR(t_watch.as_ptr()));
        let _ = AppendMenuW(menu, MF_SEPARATOR, 0, PCWSTR::null());
        let _ = AppendMenuW(menu, MF_STRING, MENU_QUIT, PCWSTR(t_quit.as_ptr()));

        let mut pt = POINT::default();
        let _ = GetCursorPos(&mut pt);
        let _ = SetForegroundWindow(hwnd);
        let cmd = TrackPopupMenu(
            menu,
            TPM_LEFTALIGN | TPM_BOTTOMALIGN | TPM_RETURNCMD,
            pt.x,
            pt.y,
            0,
            hwnd,
            None,
        );
        let _ = DestroyMenu(menu);

        if let Some(tx) = CMD_TX.get() {
            match cmd.0 as usize {
                MENU_TOGGLE => {
                    let _ = tx.send(SystemCommand::TogglePanel);
                }
                MENU_SETTINGS => {
                    let _ = tx.send(SystemCommand::OpenSettings);
                }
                MENU_WATCH => {
                    let _ = tx.send(SystemCommand::ToggleWatching);
                }
                MENU_QUIT => {
                    let _ = tx.send(SystemCommand::Quit);
                }
                _ => {}
            }
        }
    }
}

#[cfg(not(target_os = "windows"))]
mod imp {
    use super::SystemCommand;
    use raw_window_handle::RawWindowHandle;
    use std::sync::mpsc;

    pub fn ensure_single_instance() -> bool {
        true
    }
    pub fn register_main_window(_raw: RawWindowHandle, _dark_mode: bool) {}
    pub fn apply_theme_chrome(_dark_mode: bool) {}
    pub fn show_main_window() {}
    pub fn hide_main_window() {}
    pub fn toggle_main_window() -> bool {
        true
    }
    pub fn start_system_integration(_tx: mpsc::Sender<SystemCommand>) {}
    pub fn shutdown_system_integration() {}
}

pub use imp::{
    apply_theme_chrome, ensure_single_instance, hide_main_window, register_main_window,
    show_main_window, shutdown_system_integration, start_system_integration, toggle_main_window,
};
