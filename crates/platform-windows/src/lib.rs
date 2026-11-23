//! Windows native platform adapter using modern `windows-rs` Win32 bindings
//! (`GetClipboardSequenceNumber`, privacy clipboard formats, foreground process detection, `SendInput`).

use std::sync::Arc;

use ecopaste_core_model::{CoreError, CoreResult, IncomingPayload, SourceApp};
use ecopaste_platform_api::{
    ActiveAppProvider, ClipboardProvider, InputInjector, NoopOcrProvider, OutgoingClipboardWrite,
    PlatformServices,
};

pub struct WindowsPlatform;

impl WindowsPlatform {
    pub fn build_services() -> PlatformServices {
        let p = Arc::new(Self);
        PlatformServices {
            clipboard: p.clone(),
            active_app: p.clone(),
            input: p,
            ocr: Arc::new(NoopOcrProvider),
        }
    }
}

#[cfg(target_os = "windows")]
mod native {
    use super::*;
    use std::path::Path;

    use clipboard_rs::common::{RustImage, RustImageData};
    use clipboard_rs::{Clipboard, ClipboardContent, ClipboardContext, ContentFormat};
    use windows::core::{PCWSTR, PWSTR};
    use windows::Win32::Foundation::CloseHandle;
    use windows::Win32::System::DataExchange::{
        GetClipboardSequenceNumber, IsClipboardFormatAvailable, RegisterClipboardFormatW,
    };
    use windows::Win32::System::Threading::{
        OpenProcess, QueryFullProcessImageNameW, PROCESS_NAME_WIN32,
        PROCESS_QUERY_LIMITED_INFORMATION,
    };
    use windows::Win32::UI::Input::KeyboardAndMouse::{
        SendInput, INPUT, INPUT_0, INPUT_KEYBOARD, KEYBDINPUT, KEYEVENTF_KEYUP, VIRTUAL_KEY,
        VK_CONTROL, VK_V,
    };
    use windows::Win32::UI::WindowsAndMessaging::{GetForegroundWindow, GetWindowThreadProcessId};

    fn to_wide_null(s: &str) -> Vec<u16> {
        s.encode_utf16().chain(std::iter::once(0)).collect()
    }

    fn has_named_clipboard_format(name: &str) -> bool {
        let wide = to_wide_null(name);
        unsafe {
            let fmt = RegisterClipboardFormatW(PCWSTR(wide.as_ptr()));
            fmt != 0 && IsClipboardFormatAvailable(fmt).is_ok()
        }
    }

    pub fn change_count() -> Option<i64> {
        Some(unsafe { GetClipboardSequenceNumber() } as i64)
    }

    pub fn is_concealed_clipboard() -> bool {
        has_named_clipboard_format("ExcludeClipboardContentFromMonitorProcessing")
            || has_named_clipboard_format("Clipboard Viewer Ignore")
    }

    pub fn active_app() -> Option<SourceApp> {
        unsafe {
            let hwnd = GetForegroundWindow();
            if hwnd.0.is_null() {
                return None;
            }
            let mut pid: u32 = 0;
            GetWindowThreadProcessId(hwnd, Some(&mut pid));
            if pid == 0 {
                return None;
            }
            let handle = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, false, pid).ok()?;
            let mut buf = vec![0u16; 1024];
            let mut len = buf.len() as u32;
            let ok = QueryFullProcessImageNameW(
                handle,
                PROCESS_NAME_WIN32,
                PWSTR(buf.as_mut_ptr()),
                &mut len,
            )
            .is_ok();
            let _ = CloseHandle(handle);
            if !ok || len == 0 {
                return None;
            }
            let full_path = String::from_utf16_lossy(&buf[..len as usize]);
            let exe_name = Path::new(&full_path)
                .file_name()
                .and_then(|n| n.to_str())
                .unwrap_or("unknown.exe")
                .to_string();
            let display_name = exe_name
                .strip_suffix(".exe")
                .or_else(|| exe_name.strip_suffix(".EXE"))
                .unwrap_or(&exe_name)
                .to_string();
            Some(SourceApp {
                app_id: exe_name,
                name: display_name,
                process_path: Some(full_path),
            })
        }
    }

    fn open_clipboard_with_retry() -> CoreResult<ClipboardContext> {
        let mut last_err = None;
        for attempt in 0..3 {
            match ClipboardContext::new() {
                Ok(ctx) => return Ok(ctx),
                Err(err) => {
                    last_err = Some(err);
                    if attempt < 2 {
                        std::thread::sleep(std::time::Duration::from_millis(15));
                    }
                }
            }
        }
        Err(CoreError::Platform(format!(
            "failed to access Windows clipboard: {}",
            last_err.map(|e| e.to_string()).unwrap_or_default()
        )))
    }

    pub fn read_clipboard() -> CoreResult<Option<IncomingPayload>> {
        let source_app = active_app();
        if is_concealed_clipboard() {
            return Ok(Some(IncomingPayload {
                plain_text: None,
                html: None,
                rtf: None,
                image_bytes: None,
                image_mime: None,
                file_paths: Vec::new(),
                source_app,
                is_concealed: true,
                is_transient: false,
            }));
        }

        let ctx = open_clipboard_with_retry()?;

        let plain_text = ctx.get_text().ok().filter(|s| !s.is_empty());
        let html = if ctx.has(ContentFormat::Html) {
            ctx.get_html().ok().filter(|s| !s.is_empty())
        } else {
            None
        };
        let rtf = if ctx.has(ContentFormat::Rtf) {
            ctx.get_rich_text().ok().filter(|s| !s.is_empty())
        } else {
            None
        };
        let file_paths = if ctx.has(ContentFormat::Files) {
            ctx.get_files().unwrap_or_default()
        } else {
            Vec::new()
        };
        let image_bytes = if ctx.has(ContentFormat::Image) && file_paths.is_empty() {
            ctx.get_image()
                .ok()
                .and_then(|img| img.to_png().ok())
                .map(|buf| buf.get_bytes().to_vec())
        } else {
            None
        };

        let payload = IncomingPayload {
            plain_text,
            html,
            rtf,
            image_mime: image_bytes.as_ref().map(|_| "image/png".to_string()),
            image_bytes,
            file_paths,
            source_app,
            is_concealed: false,
            is_transient: false,
        };

        if payload.is_empty() {
            Ok(None)
        } else {
            Ok(Some(payload))
        }
    }

    pub fn write_clipboard(payload: &OutgoingClipboardWrite) -> CoreResult<()> {
        let ctx = open_clipboard_with_retry()?;

        if payload.plain_text_only {
            let text = payload.plain_text.as_ref().ok_or(CoreError::NoPlainText)?;
            return ctx
                .set_text(text.clone())
                .map_err(|e| CoreError::Platform(e.to_string()));
        }

        if let Some(png) = &payload.image_png_bytes {
            let img =
                RustImageData::from_bytes(png).map_err(|e| CoreError::Platform(e.to_string()))?;
            ctx.set_image(img)
                .map_err(|e| CoreError::Platform(e.to_string()))?;
            return Ok(());
        }

        if !payload.file_paths.is_empty() {
            ctx.set_files(payload.file_paths.clone())
                .map_err(|e| CoreError::Platform(e.to_string()))?;
            return Ok(());
        }

        let mut contents = Vec::new();
        if let Some(text) = &payload.plain_text {
            contents.push(ClipboardContent::Text(text.clone()));
        }
        if let Some(html) = &payload.html {
            contents.push(ClipboardContent::Html(html.clone()));
        }
        if let Some(rtf) = &payload.rtf {
            contents.push(ClipboardContent::Rtf(rtf.clone()));
        }
        if contents.is_empty() {
            return Err(CoreError::NoClipboardContent);
        }
        ctx.set(contents)
            .map_err(|e| CoreError::Platform(e.to_string()))
    }

    pub fn trigger_paste() -> CoreResult<()> {
        let make_key = |vk: VIRTUAL_KEY, key_up: bool| INPUT {
            r#type: INPUT_KEYBOARD,
            Anonymous: INPUT_0 {
                ki: KEYBDINPUT {
                    wVk: vk,
                    wScan: 0,
                    dwFlags: if key_up {
                        KEYEVENTF_KEYUP
                    } else {
                        Default::default()
                    },
                    time: 0,
                    dwExtraInfo: 0,
                },
            },
        };

        let inputs = [
            make_key(VK_CONTROL, false),
            make_key(VK_V, false),
            make_key(VK_V, true),
            make_key(VK_CONTROL, true),
        ];

        let sent = unsafe { SendInput(&inputs, std::mem::size_of::<INPUT>() as i32) };
        if sent != inputs.len() as u32 {
            return Err(CoreError::Platform("SendInput failed for Ctrl+V".into()));
        }
        Ok(())
    }
}

impl ClipboardProvider for WindowsPlatform {
    fn change_count(&self) -> Option<i64> {
        #[cfg(target_os = "windows")]
        {
            native::change_count()
        }
        #[cfg(not(target_os = "windows"))]
        {
            None
        }
    }

    fn read_clipboard(&self) -> CoreResult<Option<IncomingPayload>> {
        #[cfg(target_os = "windows")]
        {
            native::read_clipboard()
        }
        #[cfg(not(target_os = "windows"))]
        {
            Err(CoreError::Platform(
                "WindowsPlatform requires Windows".into(),
            ))
        }
    }

    fn write_clipboard(&self, payload: &OutgoingClipboardWrite) -> CoreResult<()> {
        #[cfg(target_os = "windows")]
        {
            native::write_clipboard(payload)
        }
        #[cfg(not(target_os = "windows"))]
        {
            let _ = payload;
            Err(CoreError::Platform(
                "WindowsPlatform requires Windows".into(),
            ))
        }
    }
}

impl ActiveAppProvider for WindowsPlatform {
    fn active_app(&self) -> Option<SourceApp> {
        #[cfg(target_os = "windows")]
        {
            native::active_app()
        }
        #[cfg(not(target_os = "windows"))]
        {
            None
        }
    }
}

impl InputInjector for WindowsPlatform {
    fn trigger_paste(&self) -> CoreResult<()> {
        #[cfg(target_os = "windows")]
        {
            native::trigger_paste()
        }
        #[cfg(not(target_os = "windows"))]
        {
            Err(CoreError::Platform(
                "WindowsPlatform requires Windows".into(),
            ))
        }
    }
}
