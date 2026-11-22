use ecopaste_core_model::ContentKind;
use gpui::{div, img, prelude::*, px, Context, SharedString};

use crate::theme::parse_hex_color;
use crate::views::app_view::EcoPasteView;
use crate::views::helpers::{
    format_bytes, format_relative_time, icon_svg, kind_color, kind_icon_path, kind_label,
};

impl EcoPasteView {
    pub(crate) fn render_detail_panel(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let theme = self.theme;

        let Some(detail) = self.selected_detail.as_ref() else {
            return div()
                .flex_1()
                .h_full()
                .flex()
                .flex_col()
                .items_center()
                .justify_center()
                .gap(px(12.))
                .bg(theme.bg_canvas)
                .child(img("brand/logo.png").size(px(56.)).opacity(0.85))
                .child(
                    div()
                        .text_size(px(14.))
                        .font_weight(gpui::FontWeight::MEDIUM)
                        .text_color(theme.text_secondary)
                        .child("选择左侧记录以预览内容或执行智能转换"),
                )
                .child(
                    div()
                        .text_size(px(12.))
                        .text_color(theme.text_muted)
                        .child("支持 JSON 格式化 · 链接去追踪 · Token 脱敏 · Base64 · 加密备份"),
                )
                .into_any_element();
        };

        let item_id = detail.id.clone();
        let is_pinned = detail.pinned;
        let is_fav = detail.favorited;
        let accent_kind = kind_color(detail.kind, &theme);

        let image_path = detail
            .image_blob
            .as_ref()
            .or(detail.thumbnail_blob.as_ref())
            .and_then(|b| self.engine.blob_path(&b.hash).ok())
            .filter(|p| p.exists());

        let swatch_color = if detail.kind == ContentKind::Color {
            parse_hex_color(&detail.preview_text)
        } else {
            None
        };

        let body_text = self
            .action_preview
            .clone()
            .or_else(|| detail.plain_text.clone())
            .or_else(|| {
                if detail.file_paths.is_empty() {
                    None
                } else {
                    Some(detail.file_paths.join("\n"))
                }
            })
            .or_else(|| detail.ocr_text.clone())
            .unwrap_or_else(|| detail.preview_text.clone());

        let display_lines: Vec<String> = body_text
            .lines()
            .take(80)
            .map(|l| {
                if l.chars().count() > 220 {
                    let mut s: String = l.chars().take(220).collect();
                    s.push('…');
                    s
                } else {
                    l.to_string()
                }
            })
            .collect();

        let meta_app = detail
            .source_app
            .as_ref()
            .map(|a| a.name.clone())
            .unwrap_or_else(|| "未知来源".to_string());
        let meta_size = format_bytes(detail.byte_size);
        let meta_time = format_relative_time(detail.updated_at_ms);
        let meta_chars = detail.char_count;
        let img_dims = detail
            .image_blob
            .as_ref()
            .and_then(|b| b.width.zip(b.height))
            .map(|(w, h)| format!("{w} × {h}"));

        div()
            .flex_1()
            .min_w_0()
            .h_full()
            .flex()
            .flex_col()
            .bg(theme.bg_canvas)
            .p(px(14.))
            .gap(px(12.))
            // Top primary action bar
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .justify_between()
                    .gap(px(8.))
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(
                                div()
                                    .id("btn-paste-primary")
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(6.))
                                    .px(px(12.))
                                    .py(px(6.))
                                    .rounded(px(7.))
                                    .bg(theme.accent)
                                    .hover(|s| s.bg(theme.accent_hover))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.paste_selected(false, cx);
                                    }))
                                    .child(icon_svg("icons/clipboard.svg", 13., gpui::white()))
                                    .child(
                                        div()
                                            .text_size(px(12.5))
                                            .font_weight(gpui::FontWeight::SEMIBOLD)
                                            .text_color(gpui::white())
                                            .child("粘贴"),
                                    ),
                            )
                            .child(
                                div()
                                    .id("btn-paste-plain")
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(5.))
                                    .px(px(10.))
                                    .py(px(6.))
                                    .rounded(px(7.))
                                    .bg(theme.bg_panel)
                                    .border_1()
                                    .border_color(theme.border_default)
                                    .hover(|s| s.bg(theme.bg_card_hover))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.paste_selected(true, cx);
                                    }))
                                    .child(
                                        div()
                                            .text_size(px(12.))
                                            .text_color(theme.text_primary)
                                            .child("纯文本粘贴"),
                                    ),
                            )
                            .child(
                                div()
                                    .id("btn-copy-only")
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(5.))
                                    .px(px(10.))
                                    .py(px(6.))
                                    .rounded(px(7.))
                                    .bg(theme.bg_panel)
                                    .border_1()
                                    .border_color(theme.border_default)
                                    .hover(|s| s.bg(theme.bg_card_hover))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.copy_selected(false, cx);
                                    }))
                                    .child(icon_svg("icons/copy.svg", 12.5, theme.text_secondary))
                                    .child(
                                        div()
                                            .text_size(px(12.))
                                            .text_color(theme.text_primary)
                                            .child("复制"),
                                    ),
                            ),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(6.))
                            .child(
                                div()
                                    .id("btn-toggle-pin")
                                    .size(px(30.))
                                    .flex()
                                    .items_center()
                                    .justify_center()
                                    .rounded(px(7.))
                                    .bg(if is_pinned {
                                        theme.warning_soft
                                    } else {
                                        theme.bg_panel
                                    })
                                    .border_1()
                                    .border_color(if is_pinned {
                                        theme.warning
                                    } else {
                                        theme.border_default
                                    })
                                    .hover(|s| s.bg(theme.bg_card_hover))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.toggle_pin_selected(cx);
                                    }))
                                    .child(icon_svg(
                                        "icons/pin.svg",
                                        14.,
                                        if is_pinned {
                                            theme.warning
                                        } else {
                                            theme.text_secondary
                                        },
                                    )),
                            )
                            .child(
                                div()
                                    .id("btn-toggle-fav")
                                    .size(px(30.))
                                    .flex()
                                    .items_center()
                                    .justify_center()
                                    .rounded(px(7.))
                                    .bg(if is_fav {
                                        theme.warning_soft
                                    } else {
                                        theme.bg_panel
                                    })
                                    .border_1()
                                    .border_color(if is_fav {
                                        theme.star
                                    } else {
                                        theme.border_default
                                    })
                                    .hover(|s| s.bg(theme.bg_card_hover))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.toggle_favorite_selected(cx);
                                    }))
                                    .child(icon_svg(
                                        if is_fav {
                                            "icons/star-filled.svg"
                                        } else {
                                            "icons/star.svg"
                                        },
                                        14.,
                                        if is_fav {
                                            theme.star
                                        } else {
                                            theme.text_secondary
                                        },
                                    )),
                            )
                            .child(
                                div()
                                    .id("btn-delete-item")
                                    .size(px(30.))
                                    .flex()
                                    .items_center()
                                    .justify_center()
                                    .rounded(px(7.))
                                    .bg(theme.bg_panel)
                                    .border_1()
                                    .border_color(theme.border_default)
                                    .hover(|s| s.bg(theme.danger_soft).border_color(theme.danger))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.delete_selected(cx);
                                    }))
                                    .child(icon_svg("icons/trash.svg", 14., theme.danger)),
                            ),
                    ),
            )
            // Content preview surface
            .child(
                div()
                    .id("detail-preview-scroll")
                    .flex_1()
                    .min_h_0()
                    .w_full()
                    .flex()
                    .flex_col()
                    .gap(px(10.))
                    .p(px(14.))
                    .rounded(px(10.))
                    .bg(theme.bg_code)
                    .border_1()
                    .border_color(theme.border_subtle)
                    .overflow_y_scroll()
                    // Color swatch hero card
                    .when_some(swatch_color, |el, color| {
                        el.child(
                            div()
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(14.))
                                .p(px(12.))
                                .rounded(px(9.))
                                .bg(theme.bg_panel)
                                .border_1()
                                .border_color(theme.border_subtle)
                                .child(
                                    div()
                                        .size(px(64.))
                                        .rounded(px(10.))
                                        .bg(color)
                                        .border_1()
                                        .border_color(theme.border_default),
                                )
                                .child(
                                    div()
                                        .flex()
                                        .flex_col()
                                        .gap(px(4.))
                                        .child(
                                            div()
                                                .text_size(px(16.))
                                                .font_weight(gpui::FontWeight::SEMIBOLD)
                                                .text_color(theme.text_primary)
                                                .child(SharedString::from(
                                                    detail.preview_text.clone(),
                                                )),
                                        )
                                        .child(
                                            div()
                                                .text_size(px(12.))
                                                .text_color(theme.text_secondary)
                                                .child("色值色卡预览 · 按 Enter 立即粘贴"),
                                        ),
                                ),
                        )
                    })
                    // Image preview
                    .when_some(image_path, |el, path| {
                        el.child(
                            div()
                                .w_full()
                                .flex()
                                .items_center()
                                .justify_center()
                                .p(px(8.))
                                .rounded(px(8.))
                                .bg(theme.bg_panel)
                                .child(
                                    img(path)
                                        .max_w_full()
                                        .max_h(px(260.))
                                        .rounded(px(6.))
                                        .object_fit(gpui::ObjectFit::Contain),
                                ),
                        )
                    })
                    // Action result banner when transformed
                    .when(self.action_preview.is_some(), |el| {
                        el.child(
                            div()
                                .flex()
                                .flex_row()
                                .items_center()
                                .justify_between()
                                .px(px(10.))
                                .py(px(5.))
                                .rounded(px(6.))
                                .bg(theme.accent_soft)
                                .child(
                                    div()
                                        .text_size(px(11.5))
                                        .font_weight(gpui::FontWeight::MEDIUM)
                                        .text_color(theme.accent_text)
                                        .child("已显示智能转换结果（并已同步复制到剪贴板）"),
                                )
                                .child(
                                    div()
                                        .id("btn-reset-action-preview")
                                        .text_size(px(11.))
                                        .text_color(theme.text_secondary)
                                        .cursor_pointer()
                                        .on_click(cx.listener(|view, _, _, cx| {
                                            view.action_preview = None;
                                            cx.notify();
                                        }))
                                        .child("恢复原文"),
                                ),
                        )
                    })
                    // Text / code body lines
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .gap(px(2.))
                            .font_family("Cascadia Code")
                            .text_size(px(12.5))
                            .line_height(px(20.))
                            .text_color(theme.text_primary)
                            .children(display_lines.into_iter().map(|line| {
                                div().w_full().child(SharedString::from(if line.is_empty() {
                                    " ".to_string()
                                } else {
                                    line
                                }))
                            })),
                    ),
            )
            // Smart transform actions strip
            .when(!self.available_actions.is_empty(), |el| {
                let actions = self.available_actions.clone();
                el.child(
                    div()
                        .flex()
                        .flex_col()
                        .gap(px(6.))
                        .child(
                            div()
                                .flex()
                                .flex_row()
                                .items_center()
                                .gap(px(5.))
                                .child(icon_svg("icons/sparkles.svg", 12., theme.accent_text))
                                .child(
                                    div()
                                        .text_size(px(11.5))
                                        .font_weight(gpui::FontWeight::MEDIUM)
                                        .text_color(theme.text_secondary)
                                        .child("智能转换动作"),
                                ),
                        )
                        .child(div().flex().flex_row().flex_wrap().gap(px(6.)).children(
                            actions.into_iter().enumerate().map(|(idx, act)| {
                                let action_id = act.id.clone();
                                let label = localize_action_title(&act.id, &act.title);
                                div()
                                    .id(("action-chip", idx))
                                    .px(px(10.))
                                    .py(px(4.))
                                    .rounded(px(6.))
                                    .bg(theme.bg_panel)
                                    .border_1()
                                    .border_color(theme.border_default)
                                    .hover(|s| s.bg(theme.accent_soft).border_color(theme.accent))
                                    .cursor_pointer()
                                    .on_click(cx.listener(move |view, _, _, cx| {
                                        view.run_action(&action_id, cx);
                                    }))
                                    .text_size(px(11.5))
                                    .text_color(theme.text_primary)
                                    .child(SharedString::from(label))
                            }),
                        )),
                )
            })
            // Inline note editor
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(
                        div()
                            .flex_1()
                            .h(px(32.))
                            .px(px(10.))
                            .flex()
                            .items_center()
                            .rounded(px(7.))
                            .bg(theme.bg_input)
                            .border_1()
                            .border_color(theme.border_default)
                            .child(self.note_input.clone()),
                    )
                    .child(
                        div()
                            .id(("btn-save-note", item_id.len()))
                            .px(px(12.))
                            .h(px(32.))
                            .flex()
                            .items_center()
                            .justify_center()
                            .rounded(px(7.))
                            .bg(theme.bg_panel)
                            .border_1()
                            .border_color(theme.border_default)
                            .hover(|s| s.bg(theme.bg_card_hover))
                            .cursor_pointer()
                            .on_click(cx.listener(|view, _, _, cx| {
                                view.save_note(cx);
                            }))
                            .text_size(px(12.))
                            .text_color(theme.text_primary)
                            .child("保存备注"),
                    ),
            )
            // Compact metadata footer
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .justify_between()
                    .text_size(px(11.))
                    .text_color(theme.text_muted)
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .child(
                                div()
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(4.))
                                    .child(icon_svg(kind_icon_path(detail.kind), 11., accent_kind))
                                    .child(kind_label(detail.kind)),
                            )
                            .child(format!("来源：{meta_app}"))
                            .child(format!("时间：{meta_time}")),
                    )
                    .child(match img_dims {
                        Some(dims) => format!("{dims} · {meta_size}"),
                        None => format!("{meta_chars} 字符 · {meta_size}"),
                    }),
            )
            .into_any_element()
    }
}

fn localize_action_title(id: &str, fallback: &str) -> String {
    match id {
        "plain_text" => "提取纯文本".to_string(),
        "format_json" => "格式化 JSON".to_string(),
        "minify_json" => "压缩 JSON".to_string(),
        "clean_url" => "清洗追踪链接".to_string(),
        "base64_decode" => "Base64 解码".to_string(),
        "base64_encode" => "Base64 编码".to_string(),
        "redact_secrets" => "脱敏 Token / 邮箱".to_string(),
        "extract_ocr_text" => "复制 OCR 文字".to_string(),
        _ => fallback.to_string(),
    }
}
