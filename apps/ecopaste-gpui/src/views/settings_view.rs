use gpui::{div, prelude::*, px, Context, SharedString};

use crate::views::app_view::{AppPage, EcoPasteView};
use crate::views::helpers::{format_bytes, icon_svg};

impl EcoPasteView {
    pub(crate) fn render_settings_view(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let theme = self.theme;
        let settings = &self.settings;

        let active_count = self
            .stats
            .as_ref()
            .map(|s| s.active_item_count)
            .unwrap_or(0);
        let pinned_count = self
            .stats
            .as_ref()
            .map(|s| s.pinned_item_count)
            .unwrap_or(0);
        let fav_count = self
            .stats
            .as_ref()
            .map(|s| s.favorited_item_count)
            .unwrap_or(0);
        let db_size = format_bytes(self.stats.as_ref().map(|s| s.db_size_bytes).unwrap_or(0));
        let cas_count = self.stats.as_ref().map(|s| s.cas_blob_count).unwrap_or(0);
        let cas_size = format_bytes(self.stats.as_ref().map(|s| s.cas_size_bytes).unwrap_or(0));

        div()
            .id("settings-scroll-container")
            .flex_1()
            .size_full()
            .flex()
            .flex_col()
            .gap(px(14.))
            .p(px(18.))
            .bg(theme.bg_canvas)
            .overflow_y_scroll()
            // Header back row
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .justify_between()
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(10.))
                            .child(
                                div()
                                    .id("btn-settings-back")
                                    .flex()
                                    .flex_row()
                                    .items_center()
                                    .gap(px(4.))
                                    .px(px(10.))
                                    .py(px(5.))
                                    .rounded(px(7.))
                                    .bg(theme.bg_panel)
                                    .border_1()
                                    .border_color(theme.border_default)
                                    .hover(|s| s.bg(theme.bg_card_hover))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, window, cx| {
                                        view.active_page = AppPage::Clipboard;
                                        view.focus_search(window, cx);
                                        cx.notify();
                                    }))
                                    .child(icon_svg("icons/back.svg", 13., theme.text_primary))
                                    .child(
                                        div()
                                            .text_size(px(12.))
                                            .text_color(theme.text_primary)
                                            .child("返回剪贴板"),
                                    ),
                            )
                            .child(
                                div()
                                    .text_size(px(15.))
                                    .font_weight(gpui::FontWeight::SEMIBOLD)
                                    .text_color(theme.text_primary)
                                    .child("偏好设置与数据安全"),
                            ),
                    )
                    .child(
                        div()
                            .text_size(px(11.5))
                            .text_color(theme.text_muted)
                            .child(format!("数据目录：{}", self.engine.data_dir().display())),
                    ),
            )
            // Privacy & capture toggles card
            .child(
                div()
                    .flex()
                    .flex_col()
                    .gap(px(10.))
                    .p(px(14.))
                    .rounded(px(10.))
                    .bg(theme.bg_panel)
                    .border_1()
                    .border_color(theme.border_subtle)
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(6.))
                            .child(icon_svg("icons/shield.svg", 14., theme.accent_text))
                            .child(
                                div()
                                    .text_size(px(13.))
                                    .font_weight(gpui::FontWeight::SEMIBOLD)
                                    .text_color(theme.text_primary)
                                    .child("采集与隐私保护"),
                            ),
                    )
                    .child(self.setting_toggle_row(
                        "toggle-ignore-concealed",
                        "跳过密码管理器与系统隐私标记",
                        "自动拦截 ExcludeClipboardContentFromMonitorProcessing 与 1Password / KeePassXC / Bitwarden",
                        settings.privacy.ignore_concealed,
                        cx.listener(|view, _, _, cx| {
                            view.settings.privacy.ignore_concealed =
                                !view.settings.privacy.ignore_concealed;
                            view.persist_settings(cx);
                        }),
                    ))
                    .child(self.setting_toggle_row(
                        "toggle-deduplicate",
                        "启用 BLAKE3 内容指纹去重",
                        "重复复制相同内容时自动提权到顶部，不产生重复记录",
                        settings.retention.deduplicate,
                        cx.listener(|view, _, _, cx| {
                            view.settings.retention.deduplicate =
                                !view.settings.retention.deduplicate;
                            view.persist_settings(cx);
                        }),
                    ))
                    .child(self.setting_toggle_row(
                        "toggle-plain-default",
                        "回车默认纯文本粘贴",
                        "按下 Enter 时自动去除 HTML / RTF 格式，仅粘贴纯文本",
                        settings.general.paste_as_plain_text_default,
                        cx.listener(|view, _, _, cx| {
                            view.settings.general.paste_as_plain_text_default =
                                !view.settings.general.paste_as_plain_text_default;
                            view.persist_settings(cx);
                        }),
                    )),
            )
            // Storage & CAS metrics card
            .child(
                div()
                    .flex()
                    .flex_col()
                    .gap(px(10.))
                    .p(px(14.))
                    .rounded(px(10.))
                    .bg(theme.bg_panel)
                    .border_1()
                    .border_color(theme.border_subtle)
                    .child(
                        div()
                            .text_size(px(13.))
                            .font_weight(gpui::FontWeight::SEMIBOLD)
                            .text_color(theme.text_primary)
                            .child("本地存储统计（SQLite WAL + BLAKE3 CAS）"),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .gap(px(10.))
                            .child(self.metric_tile("活跃记录", format!("{active_count}")))
                            .child(self.metric_tile(
                                "置顶 / 收藏",
                                format!("{pinned_count} / {fav_count}"),
                            ))
                            .child(self.metric_tile("SQLite 数据库", db_size))
                            .child(self.metric_tile(
                                "CAS 去重对象",
                                format!("{cas_count} ({cas_size})"),
                            )),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .gap(px(8.))
                            .child(
                                div()
                                    .id("btn-cas-gc")
                                    .px(px(12.))
                                    .py(px(6.))
                                    .rounded(px(7.))
                                    .bg(theme.bg_card)
                                    .border_1()
                                    .border_color(theme.border_default)
                                    .hover(|s| s.bg(theme.bg_card_hover))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.run_cas_gc(cx);
                                    }))
                                    .text_size(px(12.))
                                    .text_color(theme.text_primary)
                                    .child("回收孤立 CAS 对象"),
                            )
                            .child(
                                div()
                                    .id("btn-clear-history")
                                    .px(px(12.))
                                    .py(px(6.))
                                    .rounded(px(7.))
                                    .bg(theme.danger_soft)
                                    .border_1()
                                    .border_color(theme.danger)
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.clear_unpinned_history(cx);
                                    }))
                                    .text_size(px(12.))
                                    .text_color(theme.danger)
                                    .child("清空未置顶历史"),
                            ),
                    ),
            )
            // Encrypted Backup card
            .child(
                div()
                    .flex()
                    .flex_col()
                    .gap(px(8.))
                    .p(px(14.))
                    .rounded(px(10.))
                    .bg(theme.bg_panel)
                    .border_1()
                    .border_color(theme.border_subtle)
                    .child(
                        div()
                            .text_size(px(13.))
                            .font_weight(gpui::FontWeight::SEMIBOLD)
                            .text_color(theme.text_primary)
                            .child("加密备份（.ecopastebak · Argon2id + XChaCha20-Poly1305）"),
                    )
                    .child(
                        div()
                            .h(px(32.))
                            .px(px(10.))
                            .flex()
                            .items_center()
                            .rounded(px(7.))
                            .bg(theme.bg_input)
                            .border_1()
                            .border_color(theme.border_default)
                            .child(self.backup_path_input.clone()),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_row()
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
                                    .child(self.backup_pass_input.clone()),
                            )
                            .child(
                                div()
                                    .id("btn-export-backup")
                                    .px(px(12.))
                                    .h(px(32.))
                                    .flex()
                                    .items_center()
                                    .rounded(px(7.))
                                    .bg(theme.accent)
                                    .hover(|s| s.bg(theme.accent_hover))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.export_backup(cx);
                                    }))
                                    .text_size(px(12.))
                                    .font_weight(gpui::FontWeight::MEDIUM)
                                    .text_color(gpui::white())
                                    .child("加密导出"),
                            )
                            .child(
                                div()
                                    .id("btn-import-backup")
                                    .px(px(12.))
                                    .h(px(32.))
                                    .flex()
                                    .items_center()
                                    .rounded(px(7.))
                                    .bg(theme.bg_card)
                                    .border_1()
                                    .border_color(theme.border_default)
                                    .hover(|s| s.bg(theme.bg_card_hover))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.import_backup(cx);
                                    }))
                                    .text_size(px(12.))
                                    .text_color(theme.text_primary)
                                    .child("解密导入"),
                            ),
                    ),
            )
            // E2EE Directory Sync card
            .child(
                div()
                    .flex()
                    .flex_col()
                    .gap(px(8.))
                    .p(px(14.))
                    .rounded(px(10.))
                    .bg(theme.bg_panel)
                    .border_1()
                    .border_color(theme.border_subtle)
                    .child(
                        div()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(6.))
                            .child(icon_svg("icons/cloud.svg", 14., theme.accent_text))
                            .child(
                                div()
                                    .text_size(px(13.))
                                    .font_weight(gpui::FontWeight::SEMIBOLD)
                                    .text_color(theme.text_primary)
                                    .child("零知识端到端目录同步（OneDrive / Syncthing / Dropbox）"),
                            ),
                    )
                    .child(
                        div()
                            .h(px(32.))
                            .px(px(10.))
                            .flex()
                            .items_center()
                            .rounded(px(7.))
                            .bg(theme.bg_input)
                            .border_1()
                            .border_color(theme.border_default)
                            .child(self.sync_dir_input.clone()),
                    )
                    .child(
                        div()
                            .flex()
                            .flex_row()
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
                                    .child(self.sync_pass_input.clone()),
                            )
                            .child(
                                div()
                                    .id("btn-sync-now")
                                    .px(px(14.))
                                    .h(px(32.))
                                    .flex()
                                    .items_center()
                                    .rounded(px(7.))
                                    .bg(theme.accent)
                                    .hover(|s| s.bg(theme.accent_hover))
                                    .cursor_pointer()
                                    .on_click(cx.listener(|view, _, _, cx| {
                                        view.sync_directory(cx);
                                    }))
                                    .text_size(px(12.))
                                    .font_weight(gpui::FontWeight::MEDIUM)
                                    .text_color(gpui::white())
                                    .child("立即双向同步"),
                            ),
                    ),
            )
    }

    fn setting_toggle_row(
        &self,
        id: &'static str,
        title: &'static str,
        desc: &'static str,
        checked: bool,
        on_click: impl Fn(&gpui::ClickEvent, &mut gpui::Window, &mut gpui::App) + 'static,
    ) -> impl IntoElement {
        let theme = self.theme;
        div()
            .id(id)
            .flex()
            .flex_row()
            .items_center()
            .justify_between()
            .gap(px(12.))
            .p(px(10.))
            .rounded(px(8.))
            .bg(theme.bg_canvas)
            .border_1()
            .border_color(theme.border_subtle)
            .hover(|s| s.bg(theme.bg_card_hover))
            .cursor_pointer()
            .on_click(on_click)
            .child(
                div()
                    .flex()
                    .flex_col()
                    .gap(px(2.))
                    .child(
                        div()
                            .text_size(px(12.5))
                            .font_weight(gpui::FontWeight::MEDIUM)
                            .text_color(theme.text_primary)
                            .child(title),
                    )
                    .child(
                        div()
                            .text_size(px(11.))
                            .text_color(theme.text_muted)
                            .child(desc),
                    ),
            )
            .child(
                div()
                    .w(px(38.))
                    .h(px(20.))
                    .p(px(2.))
                    .flex()
                    .items_center()
                    .justify_end()
                    .when(!checked, |d| d.justify_start())
                    .rounded(px(10.))
                    .bg(if checked {
                        theme.accent
                    } else {
                        theme.bg_badge
                    })
                    .child(div().size(px(16.)).rounded(px(8.)).bg(gpui::white())),
            )
    }

    fn metric_tile(&self, label: &'static str, value: String) -> impl IntoElement {
        let theme = self.theme;
        div()
            .flex_1()
            .flex()
            .flex_col()
            .gap(px(4.))
            .p(px(10.))
            .rounded(px(8.))
            .bg(theme.bg_canvas)
            .border_1()
            .border_color(theme.border_subtle)
            .child(
                div()
                    .text_size(px(11.))
                    .text_color(theme.text_muted)
                    .child(label),
            )
            .child(
                div()
                    .text_size(px(13.5))
                    .font_weight(gpui::FontWeight::SEMIBOLD)
                    .text_color(theme.text_primary)
                    .child(SharedString::from(value)),
            )
    }
}
