use gpui_kit::component::{Theme, ThemeMode};
use gpui_kit::{px, rgba, white, App, Hsla, Window};

pub(crate) fn apply(window: &mut Window, cx: &mut App) {
    Theme::change(ThemeMode::Light, Some(window), cx);
    Theme::update(cx, |theme| {
        theme.font_size = px(14.);
        theme.radius = px(8.);
        theme.radius_lg = px(14.);
        theme.window_radius = px(14.);
        theme.background = rgba(if cfg!(target_os = "windows") {
            0xEDF4FDE8
        } else {
            0xEDF4FDFF
        })
        .into();
        theme.colors.list = rgba(0xFFFFFFBA).into();
        theme.muted = rgba(0xEDF2F9FF).into();
        theme.muted_foreground = rgba(0x4B596BFF).into();
        theme.foreground = rgba(0x182333FF).into();
        theme.border = rgba(0xDCE7F3FF).into();
        theme.input = rgba(0xCEDBEBFF).into();
        theme.primary = rgba(0x1677FFFF).into();
        theme.primary_hover = rgba(0x4096FFFF).into();
        theme.primary_active = rgba(0x0958D9FF).into();
        theme.primary_foreground = white();
        theme.button_primary = theme.primary;
        theme.button_primary_hover = theme.primary_hover;
        theme.button_primary_active = theme.primary_active;
        theme.button_primary_foreground = theme.primary_foreground;
        theme.link = rgba(0x0958D9FF).into();
        theme.ring = rgba(0x4096FFFF).into();
        theme.list_active = rgba(0xE6F4FFFF).into();
        theme.list_active_border = rgba(0x1677FFFF).into();
        theme.list.active_highlight = true;
    });
}

pub fn parse_hex_rgba(raw: &str) -> Option<(u8, u8, u8, u8)> {
    let hex = raw.trim().strip_prefix('#')?;
    if !hex.bytes().all(|byte| byte.is_ascii_hexdigit()) {
        return None;
    }
    match hex.len() {
        3 => {
            let r = u8::from_str_radix(&hex[0..1], 16).ok()? * 17;
            let g = u8::from_str_radix(&hex[1..2], 16).ok()? * 17;
            let b = u8::from_str_radix(&hex[2..3], 16).ok()? * 17;
            Some((r, g, b, 0xff))
        }
        6 => {
            let r = u8::from_str_radix(&hex[0..2], 16).ok()?;
            let g = u8::from_str_radix(&hex[2..4], 16).ok()?;
            let b = u8::from_str_radix(&hex[4..6], 16).ok()?;
            Some((r, g, b, 0xff))
        }
        8 => {
            let r = u8::from_str_radix(&hex[0..2], 16).ok()?;
            let g = u8::from_str_radix(&hex[2..4], 16).ok()?;
            let b = u8::from_str_radix(&hex[4..6], 16).ok()?;
            let a = u8::from_str_radix(&hex[6..8], 16).ok()?;
            Some((r, g, b, a))
        }
        _ => None,
    }
}

pub fn parse_hex_color(raw: &str) -> Option<Hsla> {
    let (r, g, b, a) = parse_hex_rgba(raw)?;
    let value = (u32::from(r) << 24) | (u32::from(g) << 16) | (u32::from(b) << 8) | u32::from(a);
    Some(rgba(value).into())
}
