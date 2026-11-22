use std::sync::Arc;

use ecopaste_core_model::{CoreError, CoreResult, IncomingPayload, SourceApp};
use ecopaste_platform_api::{
    ActiveAppProvider, ClipboardProvider, InputInjector, NoopOcrProvider, OutgoingClipboardWrite,
    PlatformServices,
};

pub struct LinuxPlatform;

impl LinuxPlatform {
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

#[cfg(target_os = "linux")]
impl ClipboardProvider for LinuxPlatform {
    fn read_clipboard(&self) -> CoreResult<Option<IncomingPayload>> {
        use clipboard_rs::common::RustImage;
        use clipboard_rs::{Clipboard, ClipboardContext, ContentFormat};

        let Ok(ctx) = ClipboardContext::new() else {
            // Gracefully handle headless environments (no DISPLAY / WAYLAND_DISPLAY).
            return Ok(None);
        };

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
        let image_bytes = if ctx.has(ContentFormat::Image) {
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
            source_app: None,
            is_concealed: false,
            is_transient: false,
        };

        if payload.is_empty() {
            Ok(None)
        } else {
            Ok(Some(payload))
        }
    }

    fn write_clipboard(&self, payload: &OutgoingClipboardWrite) -> CoreResult<()> {
        use clipboard_rs::common::{RustImage, RustImageData};
        use clipboard_rs::{Clipboard, ClipboardContent, ClipboardContext};

        let ctx = ClipboardContext::new()
            .map_err(|e| CoreError::Platform(format!("failed to open Linux clipboard: {e}")))?;

        if payload.plain_text_only {
            if let Some(text) = &payload.plain_text {
                ctx.set_text(text.clone())
                    .map_err(|e| CoreError::Platform(e.to_string()))?;
            }
            return Ok(());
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
        if !contents.is_empty() {
            ctx.set(contents)
                .map_err(|e| CoreError::Platform(e.to_string()))?;
        }
        Ok(())
    }
}

#[cfg(not(target_os = "linux"))]
impl ClipboardProvider for LinuxPlatform {
    fn read_clipboard(&self) -> CoreResult<Option<IncomingPayload>> {
        Err(CoreError::Platform(
            "LinuxPlatform only runs on Linux".into(),
        ))
    }

    fn write_clipboard(&self, _payload: &OutgoingClipboardWrite) -> CoreResult<()> {
        Err(CoreError::Platform(
            "LinuxPlatform only runs on Linux".into(),
        ))
    }
}

impl ActiveAppProvider for LinuxPlatform {
    fn active_app(&self) -> Option<SourceApp> {
        None
    }
}

impl InputInjector for LinuxPlatform {
    fn trigger_paste(&self) -> CoreResult<()> {
        Ok(())
    }
}
