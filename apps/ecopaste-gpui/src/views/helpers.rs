use std::path::Path;

use chrono::{Datelike, Local, TimeZone};
use ecopaste_core_model::ContentKind;
use gpui_kit::{ElementId, prelude::*};
use gpui_kit::component::{
    Icon, Sizable,
    button::{Button, ButtonVariants},
};

pub(super) fn icon_button(
    id: impl Into<ElementId>,
    icon: Icon,
    label: &'static str,
    selected: bool,
) -> Button {
    Button::new(id)
        .small()
        .when(selected, |button| button.primary())
        .when(!selected, |button| button.ghost())
        .toggled(selected)
        .icon(icon)
        .accessibility_label(label)
        .tooltip(label)
}

pub(super) fn kind_label(kind: ContentKind) -> &'static str {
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

pub(super) fn format_exact_time(timestamp_ms: i64) -> String {
    let Some(dt) = Local.timestamp_millis_opt(timestamp_ms).single() else {
        return "--:--".to_string();
    };
    let now = Local::now();
    if dt.date_naive() == now.date_naive() {
        dt.format("%H:%M").to_string()
    } else if dt.year() == now.year() {
        dt.format("%m-%d %H:%M").to_string()
    } else {
        dt.format("%Y-%m-%d %H:%M").to_string()
    }
}

pub(super) fn file_display_name(path: &Path) -> String {
    path.file_name()
        .map(|name| name.to_string_lossy())
        .unwrap_or_else(|| path.as_os_str().to_string_lossy())
        .into_owned()
}

pub(super) fn file_parent_label(path: &Path) -> Option<String> {
    let parent = path.parent()?.to_string_lossy();
    let trimmed = parent.trim();
    (!trimmed.is_empty()).then(|| trimmed.to_string())
}

pub(super) fn format_bytes(bytes: u64) -> String {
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
