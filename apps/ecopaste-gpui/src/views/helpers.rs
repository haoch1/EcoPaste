use chrono::{Local, TimeZone};
use ecopaste_core_model::ContentKind;
use gpui::{div, prelude::*, px, svg, Hsla, SharedString};

use crate::theme::ThemePalette;

pub fn kind_label(kind: ContentKind) -> &'static str {
    match kind {
        ContentKind::Text => "文本",
        ContentKind::Html => "HTML",
        ContentKind::Rtf => "富文本",
        ContentKind::Image => "图片",
        ContentKind::File => "文件",
        ContentKind::Link => "链接",
        ContentKind::Color => "色值",
    }
}

pub fn kind_icon_path(kind: ContentKind) -> &'static str {
    match kind {
        ContentKind::Text => "icons/text.svg",
        ContentKind::Html | ContentKind::Rtf => "icons/code.svg",
        ContentKind::Image => "icons/image.svg",
        ContentKind::File => "icons/file.svg",
        ContentKind::Link => "icons/link.svg",
        ContentKind::Color => "icons/sparkles.svg",
    }
}

pub fn kind_color(kind: ContentKind, theme: &ThemePalette) -> Hsla {
    match kind {
        ContentKind::Text => theme.kind_text,
        ContentKind::Html | ContentKind::Rtf => theme.kind_html,
        ContentKind::Image => theme.kind_image,
        ContentKind::File => theme.kind_file,
        ContentKind::Link => theme.kind_link,
        ContentKind::Color => theme.kind_color,
    }
}

pub fn format_relative_time(timestamp_ms: i64) -> String {
    let now_ms = chrono::Utc::now().timestamp_millis();
    let diff_secs = ((now_ms - timestamp_ms) / 1000).max(0);
    if diff_secs < 45 {
        "刚刚".to_string()
    } else if diff_secs < 3600 {
        format!("{} 分钟前", diff_secs / 60)
    } else if diff_secs < 86_400 {
        format!("{} 小时前", diff_secs / 3600)
    } else if diff_secs < 172_800 {
        "昨天".to_string()
    } else if let Some(dt) = Local.timestamp_millis_opt(timestamp_ms).single() {
        dt.format("%m-%d %H:%M").to_string()
    } else {
        "较早".to_string()
    }
}

pub fn format_bytes(bytes: u64) -> String {
    const KB: f64 = 1024.0;
    const MB: f64 = KB * 1024.0;
    const GB: f64 = MB * 1024.0;
    let b = bytes as f64;
    if b < KB {
        format!("{bytes} B")
    } else if b < MB {
        format!("{:.1} KB", b / KB)
    } else if b < GB {
        format!("{:.2} MB", b / MB)
    } else {
        format!("{:.2} GB", b / GB)
    }
}

pub fn icon_svg(path: &'static str, size_px: f32, color: Hsla) -> impl IntoElement {
    svg()
        .path(path)
        .size(px(size_px))
        .text_color(color)
        .flex_none()
}

pub fn kbd_badge(label: &'static str, theme: &ThemePalette) -> impl IntoElement {
    div()
        .px(px(6.))
        .py(px(1.))
        .rounded(px(4.))
        .bg(theme.bg_badge)
        .border_1()
        .border_color(theme.border_subtle)
        .text_size(px(10.5))
        .text_color(theme.text_secondary)
        .child(SharedString::from(label))
}
