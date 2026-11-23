//! Windows native desktop integration (single-instance mutex, system tray icon + context menu,
//! global Alt+Q hotkey, HKCU Run auto-start, DWM rounded frame, taskbar icon, and hide/show).

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SystemCommand {
    TogglePanel,
    ShowPanel,
    OpenDataDir,
    Quit,
}

#[cfg(target_os = "windows")]
mod imp {
    use super::SystemCommand;
    use std::ffi::c_void;
    use std::mem::size_of;
    use std::sync::atomic::{AtomicBool, AtomicIsize, Ordering};
    use std::sync::{OnceLock, mpsc};

    use raw_window_handle::RawWindowHandle;
    use windows::Win32::Foundation::{
        ERROR_ALREADY_EXISTS, ERROR_FILE_NOT_FOUND, ERROR_SUCCESS, GetLastError, HINSTANCE, HWND,
        LPARAM, LRESULT, POINT, WPARAM,
    };
    use windows::Win32::Graphics::Dwm::{
        DWMWA_WINDOW_CORNER_PREFERENCE, DWMWCP_ROUND, DwmSetWindowAttribute,
    };
    use windows::Win32::System::LibraryLoader::GetModuleHandleW;
    use windows::Win32::System::Registry::{
        HKEY, HKEY_CURRENT_USER, KEY_READ, KEY_SET_VALUE, REG_SZ, RegCloseKey, RegDeleteValueW,
        RegOpenKeyExW, RegQueryValueExW, RegSetValueExW,
    };
    use windows::Win32::System::Threading::CreateMutexW;
    use windows::Win32::UI::Input::KeyboardAndMouse::{
        HOT_KEY_MODIFIERS, MOD_ALT, MOD_NOREPEAT, RegisterHotKey, UnregisterHotKey,
    };
    use windows::Win32::UI::Shell::{
        NIF_ICON, NIF_MESSAGE, NIF_TIP, NIM_ADD, NIM_DELETE, NOTIFYICONDATAW, Shell_NotifyIconW,
    };
    use windows::Win32::UI::WindowsAndMessaging::{
        AppendMenuW, BringWindowToTop, CreatePopupMenu, CreateWindowExW, DefWindowProcW,
        DestroyMenu, DestroyWindow, DispatchMessageW, FindWindowW, GetCursorPos, GetMessageW,
        HICON, HWND_MESSAGE, HWND_NOTOPMOST, HWND_TOPMOST, ICON_BIG, ICON_SMALL, IMAGE_ICON,
        IsWindowVisible, LR_DEFAULTSIZE, LR_SHARED, LoadImageW, MF_CHECKED, MF_SEPARATOR,
        MF_STRING, MF_UNCHECKED, MSG, PostMessageW, PostQuitMessage, RegisterClassW, SW_HIDE,
        SW_RESTORE, SW_SHOW, SWP_NOACTIVATE, SWP_NOMOVE, SWP_NOSIZE, SWP_SHOWWINDOW, SendMessageW,
        SetForegroundWindow, SetWindowPos, ShowWindow, TPM_BOTTOMALIGN, TPM_LEFTALIGN,
        TPM_RETURNCMD, TrackPopupMenu, TranslateMessage, WM_DESTROY, WM_HOTKEY, WM_LBUTTONUP,
        WM_RBUTTONUP, WM_SETICON, WM_USER, WNDCLASSW,
    };
    use windows::core::PCWSTR;

    const HOTKEY_ID: i32 = 0xEC01;
    const VK_Q: u32 = 0x51;
    const WM_TRAYICON: u32 = WM_USER + 0x101;
    const WM_SHOW_EXISTING: u32 = WM_USER + 0x102;
    const TRAY_UID: u32 = 1;

    const MENU_TOGGLE: usize = 1001;
    const MENU_AUTOSTART: usize = 1002;
    const MENU_DATA_DIR: usize = 1003;
    const MENU_QUIT: usize = 1004;

    const RUN_SUBKEY: &str = "Software\\Microsoft\\Windows\\CurrentVersion\\Run";
    const RUN_VALUE_NAME: &str = "EcoPaste";

    static CMD_TX: OnceLock<mpsc::Sender<SystemCommand>> = OnceLock::new();
    static MAIN_HWND: AtomicIsize = AtomicIsize::new(0);
    static HELPER_HWND: AtomicIsize = AtomicIsize::new(0);
    static SINGLE_INSTANCE_MUTEX: AtomicIsize = AtomicIsize::new(0);
    static ALWAYS_ON_TOP: AtomicBool = AtomicBool::new(true);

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

    pub fn is_auto_start_enabled() -> bool {
        let subkey = wide(RUN_SUBKEY);
        let value = wide(RUN_VALUE_NAME);
        unsafe {
            let mut key = HKEY::default();
            if RegOpenKeyExW(
                HKEY_CURRENT_USER,
                PCWSTR(subkey.as_ptr()),
                0,
                KEY_READ,
                &mut key,
            ) != ERROR_SUCCESS
            {
                return false;
            }
            let exists = RegQueryValueExW(
                key,
                PCWSTR(value.as_ptr()),
                None,
                None,
                None,
                None,
            ) == ERROR_SUCCESS;
            let _ = RegCloseKey(key);
            exists
        }
    }

    pub fn set_auto_start(enabled: bool) -> bool {
        let subkey = wide(RUN_SUBKEY);
        let value = wide(RUN_VALUE_NAME);
        unsafe {
            let mut key = HKEY::default();
            if RegOpenKeyExW(
                HKEY_CURRENT_USER,
                PCWSTR(subkey.as_ptr()),
                0,
                KEY_SET_VALUE,
                &mut key,
            ) != ERROR_SUCCESS
            {
                return false;
            }

            let ok = if enabled {
                let Some(exe) = std::env::current_exe().ok() else {
                    let _ = RegCloseKey(key);
                    return false;
                };
                let cmd = format!("\"{}\" --silent", exe.display());
                let data = wide(&cmd);
                let bytes = std::slice::from_raw_parts(
                    data.as_ptr() as *const u8,
                    data.len() * size_of::<u16>(),
                );
                RegSetValueExW(key, PCWSTR(value.as_ptr()), 0, REG_SZ, Some(bytes))
                    == ERROR_SUCCESS
            } else {
                let status = RegDeleteValueW(key, PCWSTR(value.as_ptr()));
                status == ERROR_SUCCESS || status == ERROR_FILE_NOT_FOUND
            };

            let _ = RegCloseKey(key);
            ok
        }
    }

    pub fn register_main_window(raw: RawWindowHandle, start_hidden: bool) {
        if let RawWindowHandle::Win32(h) = raw {
            let hwnd = HWND(h.hwnd.get() as *mut c_void);
            MAIN_HWND.store(hwnd.0 as isize, Ordering::SeqCst);
            apply_window_corners(hwnd);
            apply_window_icon(hwnd);
            if start_hidden {
                unsafe {
                    let _ = ShowWindow(hwnd, SW_HIDE);
                }
            } else {
                apply_topmost_state(hwnd, ALWAYS_ON_TOP.load(Ordering::SeqCst), false);
            }
        }
    }

    pub fn set_always_on_top(pinned: bool) {
        ALWAYS_ON_TOP.store(pinned, Ordering::SeqCst);
        let raw = MAIN_HWND.load(Ordering::SeqCst);
        if raw != 0 {
            apply_topmost_state(HWND(raw as *mut c_void), pinned, true);
        }
    }

    fn apply_topmost_state(hwnd: HWND, pinned: bool, no_activate: bool) {
        let insert_after = if pinned { HWND_TOPMOST } else { HWND_NOTOPMOST };
        let flags = if no_activate {
            SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE
        } else {
            SWP_NOMOVE | SWP_NOSIZE | SWP_SHOWWINDOW
        };
        unsafe {
            let _ = SetWindowPos(hwnd, insert_after, 0, 0, 0, 0, flags);
        }
    }

    fn apply_window_corners(hwnd: HWND) {
        unsafe {
            let corner = DWMWCP_ROUND;
            let _ = DwmSetWindowAttribute(
                hwnd,
                DWMWA_WINDOW_CORNER_PREFERENCE,
                &corner as *const _ as *const c_void,
                size_of::<u32>() as u32,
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
            apply_topmost_state(hwnd, ALWAYS_ON_TOP.load(Ordering::SeqCst), false);
            let _ = BringWindowToTop(hwnd);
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

                let _ = RegisterHotKey(
                    hwnd,
                    HOTKEY_ID,
                    HOT_KEY_MODIFIERS(MOD_ALT.0 | MOD_NOREPEAT.0),
                    VK_Q,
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
                let tip = "EcoPaste — 剪贴板管理 (Alt+Q)";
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
        let auto_start = is_auto_start_enabled();
        let t_toggle = wide("打开 / 隐藏剪贴板 (Alt+Q)");
        let t_autostart = wide("开机自启动");
        let t_data_dir = wide("打开数据目录");
        let t_quit = wide("退出 EcoPaste");

        let _ = AppendMenuW(menu, MF_STRING, MENU_TOGGLE, PCWSTR(t_toggle.as_ptr()));
        let _ = AppendMenuW(menu, MF_SEPARATOR, 0, PCWSTR::null());
        let _ = AppendMenuW(
            menu,
            MF_STRING | if auto_start { MF_CHECKED } else { MF_UNCHECKED },
            MENU_AUTOSTART,
            PCWSTR(t_autostart.as_ptr()),
        );
        let _ = AppendMenuW(menu, MF_STRING, MENU_DATA_DIR, PCWSTR(t_data_dir.as_ptr()));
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

        match cmd.0 as usize {
            MENU_TOGGLE => {
                if let Some(tx) = CMD_TX.get() {
                    let _ = tx.send(SystemCommand::TogglePanel);
                }
            }
            MENU_AUTOSTART => {
                let _ = set_auto_start(!auto_start);
            }
            MENU_DATA_DIR => {
                if let Some(tx) = CMD_TX.get() {
                    let _ = tx.send(SystemCommand::OpenDataDir);
                }
            }
            MENU_QUIT => {
                if let Some(tx) = CMD_TX.get() {
                    let _ = tx.send(SystemCommand::Quit);
                }
            }
            _ => {}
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
    pub fn register_main_window(_raw: RawWindowHandle, _start_hidden: bool) {}
    pub fn set_always_on_top(_pinned: bool) {}
    pub fn show_main_window() {}
    pub fn hide_main_window() {}
    pub fn toggle_main_window() -> bool {
        true
    }
    pub fn start_system_integration(_tx: mpsc::Sender<SystemCommand>) {}
    pub fn shutdown_system_integration() {}
}

pub use imp::{
    ensure_single_instance, hide_main_window, register_main_window, set_always_on_top,
    show_main_window, shutdown_system_integration, start_system_integration, toggle_main_window,
};
