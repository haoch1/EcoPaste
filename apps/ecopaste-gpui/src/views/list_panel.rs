use ecopaste_core_model::ContentKind;
use gpui::{div, img, prelude::*, px, uniform_list, Context, SharedString};

use crate::theme::parse_hex_color;
use crate::views::app_view::EcoPasteView;
use crate::views::helpers::{
    format_relative_time, icon_svg, kind_color, kind_icon_path, kind_label,
};

impl EcoPasteView {
    pub(crate) fn render_list_panel(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let theme = self.theme;
        let count = self.items.len();

        div()
            .flex()
            .flex_col()
            .w(px(336.))
            .flex_none()
            .h_full()
            .bg(theme.bg_panel)
            .border_r_1()
            .border_color(theme.border_subtle)
            .child(if count == 0 {
                div()
                    .flex_1()
                    .flex()
                    .flex_col()
                    .items_center()
                    .justify_center()
                    .gap(px(10.))
                    .px(px(24.))
                    .child(icon_svg("icons/clipboard.svg", 34., theme.text_muted))
                    .child(
                        div()
                            .text_size(px(13.5))
                            .font_weight(gpui::FontWeight::MEDIUM)
                            .text_color(theme.text_secondary)
                            .child("暂无匹配的剪贴板记录"),
                    )
                    .child(
                        div()
                            .text_size(px(12.))
                            .text_color(theme.text_muted)
                            .child("复制任意文本、链接、图片或文件后将自动捕获"),
                    )
                    .into_any_element()
            } else {
                uniform_list(
                    "clipboard-items-list",
                    count,
                    cx.processor(|this, range: std::ops::Range<usize>, _window, cx| {
                        let theme = this.theme;
                        let mut rows = Vec::with_capacity(range.len());

                        for ix in range {
                            let item = &this.items[ix];
                            let is_selected = ix == this.selected_idx;
                            let accent_color = kind_color(item.kind, &theme);
                            let time_label = format_relative_time(item.updated_at_ms);
                            let app_name = item
                                .source_app_name
                                .clone()
                                .unwrap_or_else(|| "系统剪贴板".to_string());
                            let preview = truncate_single_line(&item.preview_text, 64);
                            let note_preview = item.note.as_deref().map(|n| truncate_single_line(n, 36));
                            let thumb_path = item
                                .thumbnail_hash
                                .as_deref()
                                .and_then(|h| this.engine.blob_path(h).ok())
                                .filter(|p| p.exists());
                            let swatch = if item.kind == ContentKind::Color {
                                parse_hex_color(&item.preview_text)
                            } else {
                                None
                            };

                            let card_bg = if is_selected {
                                theme.bg_card_selected
                            } else {
                                theme.bg_panel
                            };
                            let border_left_color = if is_selected {
                                theme.accent
                            } else {
                                gpui::transparent_black()
                            };

                            let row = div()
                                .id(("clip-row", ix))
                                .w_full()
                                .h(px(80.))
                                .px(px(10.))
                                .py(px(4.))
                                .cursor_pointer()
                                .on_click(cx.listener(move |view, event: &gpui::ClickEvent, _window, cx| {
                                    view.select_index(ix, cx);
                                    if event.click_count() >= 2 {
                                        view.paste_selected(false, cx);
                                    }
                                }))
                                .child(
                                    div()
                                        .size_full()
                                        .flex()
                                        .flex_row()
                                        .items_center()
                                        .gap(px(10.))
                                        .px(px(10.))
                                        .py(px(8.))
                                        .rounded(px(9.))
                                        .bg(card_bg)
                                        .border_1()
                                        .border_color(if is_selected {
                                            theme.border_focus
                                        } else {
                                            theme.border_subtle
                                        })
                                        .hover(|s| {
                                            if is_selected {
                                                s
                                            } else {
                                                s.bg(theme.bg_card_hover)
                                            }
                                        })
                                        .child(
                                            // Left selection indicator bar
                                            div()
                                                .w(px(3.))
                                                .h(px(40.))
                                                .rounded(px(2.))
                                                .flex_none()
                                                .bg(border_left_color),
                                        )
                                        .when_some(thumb_path, |el, path| {
                                            el.child(
                                                img(path)
                                                    .w(px(46.))
                                                    .h(px(46.))
                                                    .flex_none()
                                                    .rounded(px(6.))
                                                    .object_fit(gpui::ObjectFit::Cover),
                                            )
                                        })
                                        .when_some(swatch, |el, color| {
                                            el.child(
                                                div()
                                                    .w(px(34.))
                                                    .h(px(34.))
                                                    .flex_none()
                                                    .rounded(px(8.))
                                                    .bg(color)
                                                    .border_1()
                                                    .border_color(theme.border_default),
                                            )
                                        })
                                        .child(
                                            div()
                                                .flex_1()
                                                .min_w_0()
                                                .flex()
                                                .flex_col()
                                                .justify_between()
                                                .gap(px(4.))
                                                // Top metadata row
                                                .child(
                                                    div()
                                                        .flex()
                                                        .flex_row()
                                                        .items_center()
                                                        .justify_between()
                                                        .gap(px(6.))
                                                        .child(
                                                            div()
                                                                .flex()
                                                                .flex_row()
                                                                .items_center()
                                                                .gap(px(6.))
                                                                .min_w_0()
                                                                .child(
                                                                    div()
                                                                        .flex()
                                                                        .flex_row()
                                                                        .items_center()
                                                                        .gap(px(3.))
                                                                        .px(px(6.))
                                                                        .py(px(1.))
                                                                        .rounded(px(4.))
                                                                        .bg(accent_color.opacity(0.16))
                                                                        .child(icon_svg(
                                                                            kind_icon_path(item.kind),
                                                                            11.,
                                                                            accent_color,
                                                                        ))
                                                                        .child(
                                                                            div()
                                                                                .text_size(px(10.5))
                                                                                .font_weight(
                                                                                    gpui::FontWeight::SEMIBOLD,
                                                                                )
                                                                                .text_color(accent_color)
                                                                                .child(kind_label(
                                                                                    item.kind,
                                                                                )),
                                                                        ),
                                                                )
                                                                .child(
                                                                    div()
                                                                        .text_size(px(11.))
                                                                        .text_color(theme.text_muted)
                                                                        .overflow_hidden()
                                                                        .whitespace_nowrap()
                                                                        .child(SharedString::from(
                                                                            app_name,
                                                                        )),
                                                                ),
                                                        )
                                                        .child(
                                                            div()
                                                                .flex()
                                                                .flex_row()
                                                                .items_center()
                                                                .gap(px(5.))
                                                                .flex_none()
                                                                .when(item.pinned, |d| {
                                                                    d.child(icon_svg(
                                                                        "icons/pin.svg",
                                                                        11.5,
                                                                        theme.warning,
                                                                    ))
                                                                })
                                                                .when(item.favorited, |d| {
                                                                    d.child(icon_svg(
                                                                        "icons/star-filled.svg",
                                                                        11.5,
                                                                        theme.star,
                                                                    ))
                                                                })
                                                                .child(
                                                                    div()
                                                                        .text_size(px(10.5))
                                                                        .text_color(theme.text_muted)
                                                                        .child(SharedString::from(
                                                                            time_label,
                                                                        )),
                                                                ),
                                                        ),
                                                )
                                                // Main content snippet
                                                .child(
                                                    div()
                                                        .text_size(px(13.))
                                                        .font_weight(if is_selected {
                                                            gpui::FontWeight::MEDIUM
                                                        } else {
                                                            gpui::FontWeight::NORMAL
                                                        })
                                                        .text_color(theme.text_primary)
                                                        .overflow_hidden()
                                                        .whitespace_nowrap()
                                                        .child(SharedString::from(preview)),
                                                )
                                                // Optional note line
                                                .when_some(note_preview, |d, note| {
                                                    d.child(
                                                        div()
                                                            .text_size(px(11.))
                                                            .text_color(theme.accent_text)
                                                            .overflow_hidden()
                                                            .whitespace_nowrap()
                                                            .child(SharedString::from(format!(
                                                                "备注 · {note}"
                                                            ))),
                                                    )
                                                }),
                                        ),
                                );
                            rows.push(row);
                        }
                        rows
                    }),
                )
                .track_scroll(self.list_scroll.clone())
                .flex_1()
                .h_full()
                .py(px(6.))
                .into_any_element()
            })
    }
}

fn truncate_single_line(s: &str, max_chars: usize) -> String {
    let cleaned = s.replace(['\r', '\n', '\t'], " ");
    let trimmed = cleaned.trim();
    let count = trimmed.chars().count();
    if count <= max_chars {
        trimmed.to_string()
    } else {
        let mut out: String = trimmed.chars().take(max_chars).collect();
        out.push('…');
        out
    }
}
