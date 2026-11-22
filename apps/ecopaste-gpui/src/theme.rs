use gpui::{rgba, Hsla};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ThemeMode {
    Dark,
    Light,
}

impl ThemeMode {
    pub fn toggled(self) -> Self {
        match self {
            Self::Dark => Self::Light,
            Self::Light => Self::Dark,
        }
    }

    pub fn is_dark(self) -> bool {
        matches!(self, Self::Dark)
    }
}

/// Curated Raycast / Linear / Zed-inspired color system with emerald EcoPaste accents.
#[derive(Debug, Clone, Copy)]
pub struct ThemePalette {
    pub mode: ThemeMode,
    pub bg_canvas: Hsla,
    pub bg_titlebar: Hsla,
    pub bg_panel: Hsla,
    pub bg_card: Hsla,
    pub bg_card_hover: Hsla,
    pub bg_card_selected: Hsla,
    pub bg_input: Hsla,
    pub bg_badge: Hsla,
    pub bg_code: Hsla,
    pub border_subtle: Hsla,
    pub border_default: Hsla,
    pub border_focus: Hsla,
    pub text_primary: Hsla,
    pub text_secondary: Hsla,
    pub text_muted: Hsla,
    pub accent: Hsla,
    pub accent_hover: Hsla,
    pub accent_soft: Hsla,
    pub accent_text: Hsla,
    pub warning: Hsla,
    pub warning_soft: Hsla,
    pub star: Hsla,
    pub danger: Hsla,
    pub danger_soft: Hsla,
    // Semantic content-kind badge colors
    pub kind_text: Hsla,
    pub kind_link: Hsla,
    pub kind_image: Hsla,
    pub kind_file: Hsla,
    pub kind_html: Hsla,
    pub kind_color: Hsla,
}

impl ThemePalette {
    pub fn for_mode(mode: ThemeMode) -> Self {
        match mode {
            ThemeMode::Dark => Self::dark(),
            ThemeMode::Light => Self::light(),
        }
    }

    pub fn dark() -> Self {
        Self {
            mode: ThemeMode::Dark,
            bg_canvas: rgba(0x111418FF).into(),
            bg_titlebar: rgba(0x0D1014FF).into(),
            bg_panel: rgba(0x161B22FF).into(),
            bg_card: rgba(0x1B212AFF).into(),
            bg_card_hover: rgba(0x222936FF).into(),
            bg_card_selected: rgba(0x10B98124).into(),
            bg_input: rgba(0x0E1217FF).into(),
            bg_badge: rgba(0x262E3BFF).into(),
            bg_code: rgba(0x0C1015FF).into(),
            border_subtle: rgba(0x242C38FF).into(),
            border_default: rgba(0x303A49FF).into(),
            border_focus: rgba(0x10B981CC).into(),
            text_primary: rgba(0xF1F5F9FF).into(),
            text_secondary: rgba(0x94A3B8FF).into(),
            text_muted: rgba(0x64748BFF).into(),
            accent: rgba(0x10B981FF).into(),
            accent_hover: rgba(0x059669FF).into(),
            accent_soft: rgba(0x10B98126).into(),
            accent_text: rgba(0x34D399FF).into(),
            warning: rgba(0xF59E0BFF).into(),
            warning_soft: rgba(0xF59E0B24).into(),
            star: rgba(0xFBBF24FF).into(),
            danger: rgba(0xF43F5EFF).into(),
            danger_soft: rgba(0xF43F5E24).into(),
            kind_text: rgba(0x60A5FAFF).into(),
            kind_link: rgba(0x38BDF8FF).into(),
            kind_image: rgba(0xC084FCFF).into(),
            kind_file: rgba(0xFBBF24FF).into(),
            kind_html: rgba(0xFB923CFF).into(),
            kind_color: rgba(0x34D399FF).into(),
        }
    }

    pub fn light() -> Self {
        Self {
            mode: ThemeMode::Light,
            bg_canvas: rgba(0xF6F8FAFF).into(),
            bg_titlebar: rgba(0xEEF2F6FF).into(),
            bg_panel: rgba(0xFFFFFFFF).into(),
            bg_card: rgba(0xFFFFFFFF).into(),
            bg_card_hover: rgba(0xF1F5F9FF).into(),
            bg_card_selected: rgba(0x10B9811F).into(),
            bg_input: rgba(0xFFFFFFFF).into(),
            bg_badge: rgba(0xE2E8F0FF).into(),
            bg_code: rgba(0xF8FAFCFF).into(),
            border_subtle: rgba(0xE2E8F0FF).into(),
            border_default: rgba(0xCBD5E1FF).into(),
            border_focus: rgba(0x059669CC).into(),
            text_primary: rgba(0x0F172AFF).into(),
            text_secondary: rgba(0x475569FF).into(),
            text_muted: rgba(0x64748BFF).into(),
            accent: rgba(0x059669FF).into(),
            accent_hover: rgba(0x047857FF).into(),
            accent_soft: rgba(0x10B9811F).into(),
            accent_text: rgba(0x047857FF).into(),
            warning: rgba(0xD97706FF).into(),
            warning_soft: rgba(0xF59E0B22).into(),
            star: rgba(0xD97706FF).into(),
            danger: rgba(0xE11D48FF).into(),
            danger_soft: rgba(0xF43F5E1E).into(),
            kind_text: rgba(0x2563EBFF).into(),
            kind_link: rgba(0x0284C7FF).into(),
            kind_image: rgba(0x9333EAFF).into(),
            kind_file: rgba(0xB45309FF).into(),
            kind_html: rgba(0xEA580CFF).into(),
            kind_color: rgba(0x059669FF).into(),
        }
    }
}

/// Parse `#RGB`, `#RRGGBB`, or `#RRGGBBAA` hex color strings into GPUI `Hsla`.
pub fn parse_hex_color(raw: &str) -> Option<Hsla> {
    let hex = raw.trim().strip_prefix('#')?;
    let val = match hex.len() {
        3 => {
            let r = u8::from_str_radix(&hex[0..1], 16).ok()? * 17;
            let g = u8::from_str_radix(&hex[1..2], 16).ok()? * 17;
            let b = u8::from_str_radix(&hex[2..3], 16).ok()? * 17;
            ((r as u32) << 24) | ((g as u32) << 16) | ((b as u32) << 8) | 0xFF
        }
        6 => {
            let rgb = u32::from_str_radix(hex, 16).ok()?;
            (rgb << 8) | 0xFF
        }
        8 => u32::from_str_radix(hex, 16).ok()?,
        _ => return None,
    };
    Some(rgba(val).into())
}
