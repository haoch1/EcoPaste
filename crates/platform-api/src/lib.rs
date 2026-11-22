//! Trait-driven platform abstraction boundary (Hexagonal Ports).
//! Isolates OS-specific clipboard, focus/app detection, paste injection, and OCR APIs.

use std::sync::Arc;

use ecopaste_core_model::{CoreResult, IncomingPayload, SourceApp};
use parking_lot::Mutex;

/// Payload written back to the system clipboard when the user selects an item.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct OutgoingClipboardWrite {
    pub plain_text: Option<String>,
    pub html: Option<String>,
    pub rtf: Option<String>,
    pub image_png_bytes: Option<Vec<u8>>,
    pub file_paths: Vec<String>,
    pub plain_text_only: bool,
}

/// System clipboard read/write abstraction.
pub trait ClipboardProvider: Send + Sync {
    /// Monotonic OS change counter (when supported) to skip redundant reads.
    fn change_count(&self) -> Option<i64> {
        None
    }

    /// Snapshot the current OS clipboard contents including privacy markers.
    fn read_clipboard(&self) -> CoreResult<Option<IncomingPayload>>;

    /// Write an item back to the OS clipboard.
    fn write_clipboard(&self, payload: &OutgoingClipboardWrite) -> CoreResult<()>;
}

/// Detects the currently focused foreground application.
pub trait ActiveAppProvider: Send + Sync {
    fn active_app(&self) -> Option<SourceApp>;
}

/// Synthesizes an OS-native paste keystroke (`Cmd+V` on macOS, `Ctrl+V` on Windows/Linux).
pub trait InputInjector: Send + Sync {
    fn trigger_paste(&self) -> CoreResult<()>;
}

/// Optional native OCR engine (Apple Vision on macOS, Windows.Media.Ocr on Windows).
pub trait OcrProvider: Send + Sync {
    fn recognize_text(&self, image_bytes: &[u8]) -> CoreResult<Option<String>>;
}

/// No-op OCR provider used when native OCR is unavailable or disabled.
pub struct NoopOcrProvider;
impl OcrProvider for NoopOcrProvider {
    fn recognize_text(&self, _image_bytes: &[u8]) -> CoreResult<Option<String>> {
        Ok(None)
    }
}

/// Aggregated runtime handles to OS services injected into `ClipboardEngine`.
#[derive(Clone)]
pub struct PlatformServices {
    pub clipboard: Arc<dyn ClipboardProvider>,
    pub active_app: Arc<dyn ActiveAppProvider>,
    pub input: Arc<dyn InputInjector>,
    pub ocr: Arc<dyn OcrProvider>,
}

/// Deterministic in-memory mock platform for unit and integration tests.
pub struct MockPlatform {
    state: Mutex<MockPlatformState>,
}

#[derive(Default)]
struct MockPlatformState {
    change_count: i64,
    current_incoming: Option<IncomingPayload>,
    last_written: Option<OutgoingClipboardWrite>,
    active_app: Option<SourceApp>,
    paste_count: u32,
    mock_ocr_text: Option<String>,
}

impl MockPlatform {
    pub fn new() -> Arc<Self> {
        Arc::new(Self {
            state: Mutex::new(MockPlatformState::default()),
        })
    }

    pub fn set_clipboard(&self, payload: IncomingPayload) {
        let mut s = self.state.lock();
        s.change_count += 1;
        s.current_incoming = Some(payload);
    }

    pub fn set_active_app(&self, app: Option<SourceApp>) {
        self.state.lock().active_app = app;
    }

    pub fn set_mock_ocr_text(&self, text: Option<String>) {
        self.state.lock().mock_ocr_text = text;
    }

    pub fn last_written(&self) -> Option<OutgoingClipboardWrite> {
        self.state.lock().last_written.clone()
    }

    pub fn paste_count(&self) -> u32 {
        self.state.lock().paste_count
    }

    pub fn into_services(self: &Arc<Self>) -> PlatformServices {
        PlatformServices {
            clipboard: self.clone(),
            active_app: self.clone(),
            input: self.clone(),
            ocr: self.clone(),
        }
    }
}

impl ClipboardProvider for MockPlatform {
    fn change_count(&self) -> Option<i64> {
        Some(self.state.lock().change_count)
    }

    fn read_clipboard(&self) -> CoreResult<Option<IncomingPayload>> {
        Ok(self.state.lock().current_incoming.clone())
    }

    fn write_clipboard(&self, payload: &OutgoingClipboardWrite) -> CoreResult<()> {
        let mut s = self.state.lock();
        s.change_count += 1;
        s.last_written = Some(payload.clone());
        Ok(())
    }
}

impl ActiveAppProvider for MockPlatform {
    fn active_app(&self) -> Option<SourceApp> {
        self.state.lock().active_app.clone()
    }
}

impl InputInjector for MockPlatform {
    fn trigger_paste(&self) -> CoreResult<()> {
        self.state.lock().paste_count += 1;
        Ok(())
    }
}

impl OcrProvider for MockPlatform {
    fn recognize_text(&self, _image_bytes: &[u8]) -> CoreResult<Option<String>> {
        Ok(self.state.lock().mock_ocr_text.clone())
    }
}
