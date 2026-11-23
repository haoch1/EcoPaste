use std::path::Path;

use ecopaste_core_model::{ClipboardItemSummary, ContentKind};
use gpui_kit::assets::IconName;
use gpui_kit::component::{
    attachment::AttachmentMedia,
    empty::{Empty, EmptyHeader, EmptyMedia, EmptyMediaVariant, EmptyTitle},
    h_flex,
    label::Label,
    list::ListItem,
    tag::Tag,
    toolbar::Toolbar,
    v_flex, ActiveTheme, Icon, Sizable,
};
use gpui_kit::{div, img, list, prelude::*, px, AnyElement, Context, Hsla, Visibility, WeakEntity};

use crate::assets::{self, ecopaste_icon};
use crate::theme::{parse_hex_color, parse_hex_rgba};
use crate::views::app_view::{EcoPasteView, ItemAction};
use crate::views::helpers::{
    file_display_name, file_parent_label, format_bytes, format_exact_time, icon_button, kind_label,
};

impl EcoPasteView {
    pub(super) fn render_list_panel(&self, cx: &Context<Self>) -> AnyElement {
        if self.items.is_empty() {
            let (icon, message) = if !self.keyword.trim().is_empty() {
                (
                    Icon::new(IconName::Search).into_any_element(),
                    "没有找到匹配的记录",
                )
            } else if self.only_favorited {
                (
                    ecopaste_icon(assets::FAVORITES).into_any_element(),
                    "暂无收藏",
                )
            } else {
                (
                    img(assets::LOGO)
                        .size(px(24.))
                        .rounded(px(5.))
                        .into_any_element(),
                    "暂无剪贴板记录",
                )
            };
            return div()
                .flex_1()
                .flex()
                .items_center()
                .justify_center()
                .child(
                    Empty::new().header(
                        EmptyHeader::new()
                            .media(
                                EmptyMedia::new()
                                    .with_variant(EmptyMediaVariant::Icon)
                                    .child(icon),
                            )
                            .title(EmptyTitle::new().child(message)),
                    ),
                )
                .into_any_element();
        }

        let view = cx.entity().downgrade();
        list(self.list_scroll.clone(), move |ix, _, cx| {
            let Some(entity) = view.upgrade() else {
                return div().into_any_element();
            };
            let panel = entity.read(cx);
            panel.items.get(ix).map_or_else(
                || div().into_any_element(),
                |item| {
                    let theme = cx.theme();
                    panel
                        .render_card(ix, item, view.clone(), theme)
                        .into_any_element()
                },
            )
        })
        .flex_1()
        .min_h_0()
        .px(px(16.))
        .py(px(10.))
        .into_any_element()
    }

    fn render_card(
        &self,
        ix: usize,
        item: &ClipboardItemSummary,
        view: WeakEntity<Self>,
        theme: &gpui_kit::component::Theme,
    ) -> impl IntoElement {
        let selected = self.selected_idx == ix;
        let kind = kind_label(item.kind);
        let source_label = item
            .source_app_name
            .as_deref()
            .map(str::trim)
            .filter(|name| !name.is_empty())
            .map_or_else(|| kind.to_string(), |name| format!("{name} · {kind}"));
        let icon = item
            .source_app_path
            .as_deref()
            .and_then(|path| self.source_icons.get(path))
            .and_then(Option::as_ref)
            .map_or_else(|| img(assets::LOGO), |icon| img(icon.clone()));
        let time = format_exact_time(item.updated_at_ms);
        let row_view = view.clone();
        let row_id = item.id.clone();

        div().pb(px(8.)).child(
            ListItem::new(("record", ix))
                .group("clipboard-record")
                .selected(selected)
                .bg(if selected {
                    theme.list_active
                } else {
                    theme.colors.list
                })
                .border_1()
                .border_color(if selected {
                    theme.list_active_border
                } else {
                    theme.border
                })
                .rounded(px(11.))
                .px(px(11.))
                .py(px(8.))
                .cursor_pointer()
                .accessibility_label(format!("{source_label} · {time}"))
                .on_click(move |event, _, cx| {
                    let _ = row_view.update(cx, |panel, cx| {
                        let Some(ix) = panel.items.iter().position(|item| item.id == row_id) else {
                            return;
                        };
                        panel.select_index(ix, cx);
                        if event.click_count() == 2 {
                            panel.paste_default(cx);
                        }
                    });
                })
                .child(
                    v_flex()
                        .w_full()
                        .gap(px(5.))
                        .child(
                            h_flex()
                                .h(px(26.))
                                .gap(px(6.))
                                .child(
                                    h_flex()
                                        .flex_1()
                                        .min_w_0()
                                        .gap(px(6.))
                                        .child(icon.size(px(16.)).flex_none().rounded(px(3.)))
                                        .child(
                                            Label::new(source_label)
                                                .flex_1()
                                                .min_w_0()
                                                .truncate()
                                                .text_size(px(11.5))
                                                .text_color(theme.muted_foreground),
                                        ),
                                )
                                .child(self.card_actions(ix, item, view, selected, theme.primary))
                                .child(
                                    Label::new(time)
                                        .flex_none()
                                        .text_size(px(11.))
                                        .text_color(theme.muted_foreground),
                                ),
                        )
                        .child(self.card_content(item, theme)),
                ),
        )
    }

    fn card_actions(
        &self,
        ix: usize,
        item: &ClipboardItemSummary,
        view: WeakEntity<Self>,
        selected: bool,
        accent: Hsla,
    ) -> impl IntoElement {
        let commands = [
            (
                ItemAction::Copy,
                "copy",
                Icon::new(IconName::Copy),
                "复制",
                false,
            ),
            (
                ItemAction::Favorite,
                "favorite",
                Icon::new(IconName::Star),
                if item.favorited {
                    "取消收藏"
                } else {
                    "收藏"
                },
                item.favorited,
            ),
            (
                ItemAction::Pin,
                "pin",
                ecopaste_icon(assets::RECORD_PIN),
                if item.pinned {
                    "取消置顶"
                } else {
                    "置顶记录"
                },
                item.pinned,
            ),
            (
                ItemAction::Delete,
                "delete",
                Icon::new(IconName::Trash),
                "删除",
                false,
            ),
        ];
        div()
            .relative()
            .flex_none()
            .w(px(108.))
            .h_full()
            .when(!selected && (item.pinned || item.favorited), |el| {
                el.child(
                    h_flex()
                        .absolute()
                        .inset_0()
                        .justify_end()
                        .gap(px(6.))
                        .group_hover("clipboard-record", |mut style| {
                            style.visibility = Some(Visibility::Hidden);
                            style
                        })
                        .when(item.favorited, |el| {
                            el.child(Icon::new(IconName::Star).size(px(13.)).text_color(accent))
                        })
                        .when(item.pinned, |el| {
                            el.child(
                                ecopaste_icon(assets::RECORD_PIN)
                                    .size(px(13.))
                                    .text_color(accent),
                            )
                        }),
                )
            })
            .child(
                h_flex()
                    .justify_end()
                    .when(!selected, |mut el| {
                        el.style().visibility = Some(Visibility::Hidden);
                        el.group_hover("clipboard-record", |mut style| {
                            style.visibility = Some(Visibility::Visible);
                            style
                        })
                    })
                    .child(
                        Toolbar::new(("record-actions", ix))
                            .xsmall()
                            .p_0()
                            .gap(px(1.))
                            .children(commands.map(|(action, id, icon, label, active)| {
                                let view = view.clone();
                                let record_id = item.id.clone();
                                icon_button((id, ix), icon, label, active).on_click(
                                    move |_, _, cx| {
                                        cx.stop_propagation();
                                        let _ = view.update(cx, |panel, cx| {
                                            if let Some(ix) = panel
                                                .items
                                                .iter()
                                                .position(|item| item.id == record_id)
                                            {
                                                panel.item_action(ix, action, cx);
                                            }
                                        });
                                    },
                                )
                            })),
                    ),
            )
    }

    fn card_content(
        &self,
        item: &ClipboardItemSummary,
        theme: &gpui_kit::component::Theme,
    ) -> AnyElement {
        let text = |value: String| Label::new(value).text_size(px(13.5)).line_height(px(19.));
        let note = item
            .note
            .as_deref()
            .map(str::trim)
            .filter(|note| !note.is_empty())
            .map(str::to_owned);

        match item.kind {
            ContentKind::Image => {
                let Some(path) = [item.thumbnail_hash.as_deref(), item.image_hash.as_deref()]
                    .into_iter()
                    .flatten()
                    .filter_map(|hash| self.engine.blob_path(hash).ok())
                    .find(|path| path.is_file())
                else {
                    return Label::new("图片不可用")
                        .text_color(theme.muted_foreground)
                        .into_any_element();
                };
                let ratio = item
                    .image_width
                    .zip(item.image_height)
                    .filter(|&(w, h)| w > 0 && h > 0)
                    .map_or(1.5, |(w, h)| w as f32 / h as f32);
                let height = (236. / ratio).min(112.);
                let width = (height * ratio).max(18.);
                let meta = match item.image_width.zip(item.image_height) {
                    Some((w, h)) if w > 0 && h > 0 => {
                        format!("{w} × {h} · {}", format_bytes(item.byte_size))
                    }
                    _ => format_bytes(item.byte_size),
                };
                v_flex()
                    .items_start()
                    .gap(px(5.))
                    .child(
                        div()
                            .rounded(px(8.))
                            .overflow_hidden()
                            .border_1()
                            .border_color(theme.border)
                            .bg(theme.muted)
                            .child(
                                AttachmentMedia::new()
                                    .src(path)
                                    .w(px(width))
                                    .h(px(height.max(18.)))
                                    .rounded(px(7.)),
                            ),
                    )
                    .child(
                        Label::new(meta)
                            .text_size(px(11.))
                            .text_color(theme.muted_foreground),
                    )
                    .when_some(note, |el, note| {
                        el.child(
                            Label::new(note)
                                .text_size(px(12.))
                                .text_color(theme.primary)
                                .truncate(),
                        )
                    })
                    .into_any_element()
            }
            ContentKind::File => {
                let path = Path::new(
                    item.first_file_path
                        .as_deref()
                        .unwrap_or(&item.preview_text),
                );
                let missing = item.first_file_path.is_some() && !path.exists();
                let extra = item.file_count.saturating_sub(1);
                let parent = file_parent_label(path);
                v_flex()
                    .w_full()
                    .gap(px(3.))
                    .child(
                        h_flex()
                            .gap(px(8.))
                            .child(text(file_display_name(path)).flex_1().min_w_0().truncate())
                            .when(extra > 0, |el| {
                                el.child(Tag::secondary().small().child(format!("+{extra}")))
                            })
                            .when(missing, |el| {
                                el.child(Tag::danger().outline().small().child("文件已失效"))
                            }),
                    )
                    .when_some(parent, |el, dir| {
                        el.child(
                            Label::new(dir)
                                .text_size(px(11.))
                                .text_color(theme.muted_foreground)
                                .truncate(),
                        )
                    })
                    .when_some(note, |el, note| {
                        el.child(
                            Label::new(note)
                                .text_size(px(11.5))
                                .text_color(theme.primary)
                                .truncate(),
                        )
                    })
                    .into_any_element()
            }
            ContentKind::Color => {
                let rgb_label = parse_hex_rgba(&item.preview_text).map(|(r, g, b, a)| {
                    if a == 0xff {
                        format!("RGB({r}, {g}, {b})")
                    } else {
                        format!("RGBA({r}, {g}, {b}, {:.2})", f32::from(a) / 255.0)
                    }
                });
                v_flex()
                    .w_full()
                    .gap(px(3.))
                    .child(
                        h_flex()
                            .gap(px(8.))
                            .when_some(parse_hex_color(&item.preview_text), |el, color| {
                                el.child(
                                    div()
                                        .size(px(20.))
                                        .flex_none()
                                        .rounded(px(5.))
                                        .bg(color)
                                        .border_1()
                                        .border_color(theme.border),
                                )
                            })
                            .child(text(item.preview_text.trim().to_uppercase()).truncate())
                            .when_some(rgb_label, |el, rgb| {
                                el.child(
                                    Label::new(rgb)
                                        .flex_none()
                                        .text_size(px(11.5))
                                        .text_color(theme.muted_foreground),
                                )
                            }),
                    )
                    .when_some(note, |el, note| {
                        el.child(
                            Label::new(note)
                                .text_size(px(11.5))
                                .text_color(theme.primary)
                                .truncate(),
                        )
                    })
                    .into_any_element()
            }
            _ => v_flex()
                .w_full()
                .gap(px(3.))
                .child(
                    text(item.preview_text.clone())
                        .line_clamp(2)
                        .when(item.kind == ContentKind::Link, |el| {
                            el.text_color(theme.link)
                        }),
                )
                .when_some(note, |el, note| {
                    el.child(
                        Label::new(note)
                            .text_size(px(11.5))
                            .text_color(theme.primary)
                            .truncate(),
                    )
                })
                .into_any_element(),
        }
    }
}
