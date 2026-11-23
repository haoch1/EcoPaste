use std::sync::{mpsc, Arc};
use std::time::Duration;

use ecopaste_core_actions::ActionDescriptor;
use ecopaste_core_engine::ClipboardEngine;
use ecopaste_core_model::{
    ClipboardItem, ClipboardItemSummary, ContentKind, CoreError, SearchQuery, Settings,
    StorageStats,
};
use gpui::{
    actions, div, img, prelude::*, px, App, Context, Entity, FocusHandle, Focusable, KeyBinding,
    ScrollStrategy, SharedString, Subscription, UniformListScrollHandle, Window, WindowControlArea,
};

use crate::text_input::{TextInput, TextInputEvent, TextInputStyle};
use crate::theme::{ThemeMode, ThemePalette};
use crate::views::helpers::{icon_svg, kbd_badge};
use crate::win_native::{self, SystemCommand};

actions!(
    ecopaste_app,
    [
        SelectNext,
        SelectPrev,
        PastePrimary,
        PastePlain,
        TogglePinAction,
        ToggleFavAction,
        DeleteSelectedAction,
        FocusSearch,
        ToggleSettings,
        HidePanel,
    ]
);

pub fn bind_app_keys(cx: &mut App) {
    cx.bind_keys([
        KeyBinding::new("down", SelectNext, Some("EcoPasteApp")),
        KeyBinding::new("up", SelectPrev, Some("EcoPasteApp")),
        KeyBinding::new("enter", PastePrimary, Some("EcoPasteApp")),
        KeyBinding::new("shift-enter", PastePlain, Some("EcoPasteApp")),
        KeyBinding::new("ctrl-p", TogglePinAction, Some("EcoPasteApp")),
        KeyBinding::new("ctrl-f", FocusSearch, Some("EcoPasteApp")),
        KeyBinding::new("ctrl-k", FocusSearch, Some("EcoPasteApp")),
        KeyBinding::new("ctrl-d", ToggleFavAction, Some("EcoPasteApp")),
        KeyBinding::new("ctrl-delete", DeleteSelectedAction, Some("EcoPasteApp")),
        KeyBinding::new("ctrl-,", ToggleSettings, Some("EcoPasteApp")),
        KeyBinding::new("escape", HidePanel, Some("EcoPasteApp")),
    ]);
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AppPage {
    Clipboard,
    Settings,
}

pub struct EcoPasteView {
    pub(crate) engine: Arc<ClipboardEngine>,
    pub(crate) theme: ThemePalette,
    pub(crate) active_page: AppPage,
    pub(crate) keyword: String,
    pub(crate) selected_kind: Option<ContentKind>,
    pub(crate) only_favorited: bool,
    pub(crate) items: Vec<ClipboardItemSummary>,
    pub(crate) total_count: u64,
    pub(crate) selected_idx: usize,
    pub(crate) selected_detail: Option<ClipboardItem>,
    pub(crate) available_actions: Vec<ActionDescriptor>,
    pub(crate) action_preview: Option<String>,
    pub(crate) stats: Option<StorageStats>,
    pub(crate) settings: Settings,
    pub(crate) status_toast: String,
    pub(crate) is_watching: bool,
    pub(crate) list_scroll: UniformListScrollHandle,
    pub(crate) search_input: Entity<TextInput>,
    pub(crate) note_input: Entity<TextInput>,
    pub(crate) backup_path_input: Entity<TextInput>,
    pub(crate) backup_pass_input: Entity<TextInput>,
    pub(crate) sync_dir_input: Entity<TextInput>,
    pub(crate) sync_pass_input: Entity<TextInput>,
    paste_in_progress: bool,
    focus_handle: FocusHandle,
    _subscriptions: Vec<Subscription>,
}

impl EcoPasteView {
    pub fn new(
        engine: Arc<ClipboardEngine>,
        sys_rx: mpsc::Receiver<SystemCommand>,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) -> Self {
        let theme = ThemePalette::for_mode(ThemeMode::Dark);
        let settings = engine.get_settings();
        let is_watching = engine.is_watching();

        let search_style = TextInputStyle {
            text_color: theme.text_primary,
            placeholder_color: theme.text_muted,
            cursor_color: theme.accent,
            selection_color: theme.accent_soft,
            font_size: px(13.5),
        };
        let field_style = TextInputStyle {
            font_size: px(12.5),
            ..search_style
        };

        let search_input = cx.new(|cx| {
            TextInput::new(
                cx,
                "搜索剪贴板历史（支持单字 / 拼音 / 首字母 / 备注）...",
                false,
                search_style,
            )
        });

        let note_input = cx
            .new(|cx| TextInput::new(cx, "添加备注（支持拼音与全文检索）...", false, field_style));

        let default_backup_path = default_desktop_child("ecopaste-backup.ecopastebak");
        let backup_path_input = cx.new(|cx| {
            let mut input = TextInput::new(cx, "备份文件路径 (.ecopastebak)", false, field_style);
            input.set_value(default_backup_path, false, cx);
            input
        });

        let backup_pass_input =
            cx.new(|cx| TextInput::new(cx, "输入加密 / 解密密码", true, field_style));

        let default_sync_dir = default_desktop_child("EcoPasteSync");
        let sync_dir_input = cx.new(|cx| {
            let mut input = TextInput::new(
                cx,
                "云盘同步目录路径（如 OneDrive / Syncthing）",
                false,
                field_style,
            );
            input.set_value(default_sync_dir, false, cx);
            input
        });

        let sync_pass_input =
            cx.new(|cx| TextInput::new(cx, "输入端到端同步口令", true, field_style));

        let mut subscriptions = Vec::new();
        subscriptions.push(
            cx.subscribe(&search_input, |this, _, event, cx| match event {
                TextInputEvent::Changed(val) => {
                    this.keyword = val.clone();
                    this.refresh(cx);
                }
                TextInputEvent::Submitted => {
                    this.paste_selected(this.settings.general.paste_as_plain_text_default, cx);
                }
            }),
        );
        subscriptions.push(cx.subscribe(&note_input, |this, _, event, cx| {
            if let TextInputEvent::Submitted = event {
                this.save_note(cx);
            }
        }));

        // Background pump listening for Rust core clipboard events & Windows tray/hotkey signals.
        let mut core_rx = engine.subscribe_events();
        cx.spawn(async move |this, cx| loop {
            cx.background_executor()
                .timer(Duration::from_millis(90))
                .await;

            let mut core_changed = false;
            while core_rx.try_recv().is_ok() {
                core_changed = true;
            }

            let mut cmds = Vec::new();
            while let Ok(cmd) = sys_rx.try_recv() {
                cmds.push(cmd);
            }

            if !core_changed && cmds.is_empty() {
                continue;
            }

            let keep_going = cx
                .update(|cx| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |view, cx| {
                            if core_changed {
                                view.refresh(cx);
                            }
                            for cmd in cmds {
                                view.handle_system_command(cmd, cx);
                            }
                        });
                        true
                    } else {
                        false
                    }
                })
                .unwrap_or(false);

            if !keep_going {
                break;
            }
        })
        .detach();

        let focus_handle = cx.focus_handle();
        search_input.read(cx).focus_handle(cx).focus(window);

        let mut view = Self {
            engine,
            theme,
            active_page: AppPage::Clipboard,
            keyword: String::new(),
            selected_kind: None,
            only_favorited: false,
            items: Vec::new(),
            total_count: 0,
            selected_idx: 0,
            selected_detail: None,
            available_actions: Vec::new(),
            action_preview: None,
            stats: None,
            settings,
            status_toast: "就绪 · 正在监听剪贴板".to_string(),
            is_watching,
            list_scroll: UniformListScrollHandle::new(),
            search_input,
            note_input,
            backup_path_input,
            backup_pass_input,
            sync_dir_input,
            sync_pass_input,
            paste_in_progress: false,
            focus_handle,
            _subscriptions: subscriptions,
        };
        view.refresh(cx);
        view
    }

    pub fn focus_search(&self, window: &mut Window, cx: &mut Context<Self>) {
        self.search_input.read(cx).focus_handle(cx).focus(window);
    }

    fn handle_system_command(&mut self, cmd: SystemCommand, cx: &mut Context<Self>) {
        match cmd {
            SystemCommand::TogglePanel => {
                if win_native::toggle_main_window() {
                    self.active_page = AppPage::Clipboard;
                    self.refresh(cx);
                }
            }
            SystemCommand::ShowPanel => {
                win_native::show_main_window();
                self.refresh(cx);
            }
            SystemCommand::OpenSettings => {
                self.active_page = AppPage::Settings;
                self.refresh(cx);
                win_native::show_main_window();
            }
            SystemCommand::ToggleWatching => {
                self.toggle_watching(cx);
            }
            SystemCommand::Quit => {
                self.engine.stop_watching();
                win_native::shutdown_system_integration();
                cx.quit();
            }
        }
    }

    pub(crate) fn refresh(&mut self, cx: &mut Context<Self>) {
        let trimmed = self.keyword.trim();
        let query = SearchQuery {
            keyword: if trimmed.is_empty() {
                None
            } else {
                Some(trimmed.to_string())
            },
            kind: self.selected_kind,
            group_id: None,
            source_app_id: None,
            only_favorited: self.only_favorited,
            only_pinned: false,
            limit: 200,
            offset: 0,
        };

        let prev_id = self.items.get(self.selected_idx).map(|i| i.id.clone());

        match self.engine.search(&query) {
            Ok(page) => {
                self.items = page.items;
                self.total_count = page.total;
                if self.items.is_empty() {
                    self.selected_idx = 0;
                } else if let Some(pid) = prev_id {
                    self.selected_idx = self.items.iter().position(|i| i.id == pid).unwrap_or(0);
                } else {
                    self.selected_idx = self.selected_idx.min(self.items.len() - 1);
                }
            }
            Err(err) => {
                self.status_toast = format!("查询失败：{err}");
            }
        }

        self.stats = self.engine.storage_stats().ok();
        self.load_selected_detail(cx);
        cx.notify();
    }

    pub(crate) fn select_index(&mut self, ix: usize, cx: &mut Context<Self>) {
        if ix < self.items.len() {
            self.selected_idx = ix;
            self.action_preview = None;
            self.list_scroll.scroll_to_item(ix, ScrollStrategy::Center);
            self.load_selected_detail(cx);
            cx.notify();
        }
    }

    fn load_selected_detail(&mut self, cx: &mut Context<Self>) {
        let Some(summary) = self.items.get(self.selected_idx) else {
            self.selected_detail = None;
            self.available_actions.clear();
            self.action_preview = None;
            return;
        };
        let id = summary.id.clone();
        self.selected_detail = self.engine.get_item(&id).ok().flatten();
        self.available_actions = self.engine.list_actions(&id).unwrap_or_default();
        let note_str = self
            .selected_detail
            .as_ref()
            .and_then(|d| d.note.clone())
            .unwrap_or_default();
        self.note_input.update(cx, |input, cx| {
            input.set_value(note_str, false, cx);
        });
    }

    pub(crate) fn paste_selected(&mut self, plain_text_only: bool, cx: &mut Context<Self>) {
        if self.paste_in_progress {
            return;
        }
        let Some(item) = self.items.get(self.selected_idx) else {
            return;
        };
        let id = item.id.clone();
        let engine = self.engine.clone();

        self.paste_in_progress = true;
        self.status_toast = "正在粘贴…".to_string();
        cx.notify();

        // Allow Windows to restore focus before sending Ctrl+V.
        win_native::hide_main_window();
        cx.spawn(async move |this, cx| {
            let executor = cx.background_executor();
            executor.timer(Duration::from_millis(65)).await;
            let result = executor
                .spawn(async move { engine.paste_item(&id, plain_text_only) })
                .await;

            let _ = this.update(cx, |view, cx| {
                view.paste_in_progress = false;
                let failed = result.is_err();
                view.status_toast = match result {
                    Ok(()) if plain_text_only => "已纯文本粘贴".to_string(),
                    Ok(()) => "已粘贴到原应用".to_string(),
                    Err(CoreError::NoPlainText) => "此记录没有可粘贴的纯文本".to_string(),
                    Err(CoreError::NoClipboardContent) => "此记录的内容已无法读取".to_string(),
                    Err(err) => format!("粘贴失败：{err}"),
                };
                if failed {
                    win_native::show_main_window();
                }
                cx.notify();
            });
        })
        .detach();
    }

    pub(crate) fn copy_selected(&mut self, plain_text_only: bool, cx: &mut Context<Self>) {
        let Some(item) = self.items.get(self.selected_idx) else {
            return;
        };
        match self.engine.copy_item(&item.id, plain_text_only) {
            Ok(()) => self.status_toast = "已复制到系统剪贴板".to_string(),
            Err(err) => self.status_toast = format!("复制失败：{err}"),
        }
        cx.notify();
    }

    pub(crate) fn toggle_pin_selected(&mut self, cx: &mut Context<Self>) {
        let Some(item) = self.items.get(self.selected_idx) else {
            return;
        };
        let id = item.id.clone();
        match self.engine.toggle_pin(&id) {
            Ok(updated) => {
                self.status_toast = if updated.pinned {
                    "已置顶该记录".to_string()
                } else {
                    "已取消置顶".to_string()
                };
                self.refresh(cx);
            }
            Err(err) => {
                self.status_toast = format!("置顶失败：{err}");
                cx.notify();
            }
        }
    }

    pub(crate) fn toggle_favorite_selected(&mut self, cx: &mut Context<Self>) {
        let Some(item) = self.items.get(self.selected_idx) else {
            return;
        };
        let id = item.id.clone();
        match self.engine.toggle_favorite(&id) {
            Ok(updated) => {
                self.status_toast = if updated.favorited {
                    "已加入收藏".to_string()
                } else {
                    "已取消收藏".to_string()
                };
                self.refresh(cx);
            }
            Err(err) => {
                self.status_toast = format!("收藏失败：{err}");
                cx.notify();
            }
        }
    }

    pub(crate) fn delete_selected(&mut self, cx: &mut Context<Self>) {
        let Some(item) = self.items.get(self.selected_idx) else {
            return;
        };
        let id = item.id.clone();
        match self.engine.delete_item(&id) {
            Ok(_) => {
                self.status_toast = "已删除记录".to_string();
                self.refresh(cx);
            }
            Err(err) => {
                self.status_toast = format!("删除失败：{err}");
                cx.notify();
            }
        }
    }

    pub(crate) fn run_action(&mut self, action_id: &str, cx: &mut Context<Self>) {
        let Some(item) = self.items.get(self.selected_idx) else {
            return;
        };
        let id = item.id.clone();
        match self.engine.run_action(&id, action_id, true) {
            Ok(output) => {
                let text = match output {
                    ecopaste_core_actions::ActionOutput::TransformedText { text } => text,
                    ecopaste_core_actions::ActionOutput::OpenUrl { url } => url,
                };
                self.action_preview = Some(text);
                self.status_toast = format!("已执行动作并复制结果：{action_id}");
            }
            Err(err) => {
                self.status_toast = format!("动作执行失败：{err}");
            }
        }
        cx.notify();
    }

    pub(crate) fn save_note(&mut self, cx: &mut Context<Self>) {
        let Some(item) = self.items.get(self.selected_idx) else {
            return;
        };
        let id = item.id.clone();
        let note_text = self.note_input.read(cx).value().to_string();
        match self.engine.update_note(&id, Some(note_text)) {
            Ok(_) => {
                self.status_toast = "备注已保存并更新索引".to_string();
                self.refresh(cx);
            }
            Err(err) => {
                self.status_toast = format!("备注保存失败：{err}");
                cx.notify();
            }
        }
    }

    pub(crate) fn toggle_theme(&mut self, cx: &mut Context<Self>) {
        let next_mode = self.theme.mode.toggled();
        self.theme = ThemePalette::for_mode(next_mode);
        win_native::apply_theme_chrome(next_mode.is_dark());
        let theme = self.theme;
        for input in [
            &self.search_input,
            &self.note_input,
            &self.backup_path_input,
            &self.backup_pass_input,
            &self.sync_dir_input,
            &self.sync_pass_input,
        ] {
            input.update(cx, |i, cx| {
                i.set_colors(
                    theme.text_primary,
                    theme.text_muted,
                    theme.accent,
                    theme.accent_soft,
                    cx,
                );
            });
        }
        cx.notify();
    }

    pub(crate) fn toggle_watching(&mut self, cx: &mut Context<Self>) {
        if self.is_watching {
            self.engine.stop_watching();
            self.is_watching = false;
            self.status_toast = "已暂停剪贴板监听".to_string();
        } else if self.engine.start_watching().is_ok() {
            self.is_watching = true;
            self.status_toast = "已恢复剪贴板监听".to_string();
        }
        cx.notify();
    }

    pub(crate) fn persist_settings(&mut self, cx: &mut Context<Self>) {
        match self.engine.update_settings(self.settings.clone()) {
            Ok(saved) => {
                self.settings = saved;
                self.status_toast = "设置已自动保存".to_string();
            }
            Err(err) => {
                self.status_toast = format!("保存设置失败：{err}");
            }
        }
        cx.notify();
    }

    pub(crate) fn run_cas_gc(&mut self, cx: &mut Context<Self>) {
        match self.engine.run_cas_gc() {
            Ok((count, freed)) => {
                self.status_toast = format!(
                    "CAS 回收完成：清理 {count} 个孤立对象，释放 {}",
                    crate::views::helpers::format_bytes(freed)
                );
                self.stats = self.engine.storage_stats().ok();
            }
            Err(err) => self.status_toast = format!("CAS 回收失败：{err}"),
        }
        cx.notify();
    }

    pub(crate) fn clear_unpinned_history(&mut self, cx: &mut Context<Self>) {
        match self.engine.clear_history() {
            Ok(removed) => {
                self.status_toast = format!("已清理 {removed} 条未置顶记录");
                self.refresh(cx);
            }
            Err(err) => {
                self.status_toast = format!("清理失败：{err}");
                cx.notify();
            }
        }
    }

    pub(crate) fn export_backup(&mut self, cx: &mut Context<Self>) {
        let path = self.backup_path_input.read(cx).value().trim().to_string();
        let password = self.backup_pass_input.read(cx).value().to_string();
        if path.is_empty() || password.is_empty() {
            self.status_toast = "请填写备份路径与加密密码".to_string();
            cx.notify();
            return;
        }
        match self.engine.export_backup(&path, &password) {
            Ok(info) => {
                self.status_toast = format!(
                    "加密导出成功：{} 条记录，{} 个对象",
                    info.item_count, info.blob_count
                );
            }
            Err(err) => self.status_toast = format!("导出失败：{err}"),
        }
        cx.notify();
    }

    pub(crate) fn import_backup(&mut self, cx: &mut Context<Self>) {
        let path = self.backup_path_input.read(cx).value().trim().to_string();
        let password = self.backup_pass_input.read(cx).value().to_string();
        if path.is_empty() || password.is_empty() {
            self.status_toast = "请填写备份路径与解密密码".to_string();
            cx.notify();
            return;
        }
        match self.engine.import_backup(&path, &password) {
            Ok(info) => {
                self.status_toast = format!("解密导入成功：合并 {} 条记录", info.item_count);
                self.refresh(cx);
            }
            Err(err) => {
                self.status_toast = format!("导入失败：{err}");
                cx.notify();
            }
        }
    }

    pub(crate) fn sync_directory(&mut self, cx: &mut Context<Self>) {
        let dir = self.sync_dir_input.read(cx).value().trim().to_string();
        let pass = self.sync_pass_input.read(cx).value().to_string();
        if dir.is_empty() || pass.is_empty() {
            self.status_toast = "请填写同步目录与端到端同步口令".to_string();
            cx.notify();
            return;
        }
        match self.engine.sync_with_directory(&dir, &pass) {
            Ok(report) => {
                self.status_toast = format!(
                    "同步完成：上传 {} 条 / 拉取 {} 条",
                    report.pushed_items, report.pulled_items
                );
                self.refresh(cx);
            }
            Err(err) => {
                self.status_toast = format!("同步失败：{err}");
                cx.notify();
            }
        }
    }

    fn render_titlebar(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let theme = self.theme;
        let is_settings = self.active_page == AppPage::Settings;

        div()
            .flex()
            .flex_row()
            .items_center()
            .justify_between()
            .h(px(40.))
            .px(px(12.))
            .bg(theme.bg_titlebar)
            .border_b_1()
            .border_color(theme.border_subtle)
            .window_control_area(WindowControlArea::Drag)
            // Left brand logo + live status dot
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(img("brand/logo.png").size(px(20.)).rounded(px(4.)))
                    .child(
                        div()
                            .text_size(px(13.))
                            .font_weight(gpui::FontWeight::SEMIBOLD)
                            .text_color(theme.text_primary)
                            .child("EcoPaste"),
                    )
                    .child(
                        div()
                            .id("btn-watch-status")
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(5.))
                            .px(px(7.))
                            .py(px(2.))
                            .rounded(px(10.))
                            .bg(if self.is_watching {
                                theme.accent_soft
                            } else {
                                theme.warning_soft
                            })
                            .cursor_pointer()
                            .on_click(cx.listener(|view, _, _, cx| {
                                view.toggle_watching(cx);
                            }))
                            .child(div().size(px(6.)).rounded(px(3.)).bg(if self.is_watching {
                                theme.accent
                            } else {
                                theme.warning
                            }))
                            .child(
                                div()
                                    .text_size(px(10.5))
                                    .text_color(if self.is_watching {
                                        theme.accent_text
                                    } else {
                                        theme.warning
                                    })
                                    .child(if self.is_watching {
                                        "监听中"
                                    } else {
                                        "已暂停"
                                    }),
                            ),
                    ),
            )
            // Right utility & window controls
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.))
                    .child(
                        div()
                            .id("btn-theme-toggle")
                            .size(px(26.))
                            .flex()
                            .items_center()
                            .justify_center()
                            .rounded(px(6.))
                            .hover(|s| s.bg(theme.bg_card_hover))
                            .cursor_pointer()
                            .on_click(cx.listener(|view, _, _, cx| {
                                view.toggle_theme(cx);
                            }))
                            .child(icon_svg(
                                if theme.mode.is_dark() {
                                    "icons/sun.svg"
                                } else {
                                    "icons/moon.svg"
                                },
                                13.5,
                                theme.text_secondary,
                            )),
                    )
                    .child(
                        div()
                            .id("btn-settings-toggle")
                            .size(px(26.))
                            .flex()
                            .items_center()
                            .justify_center()
                            .rounded(px(6.))
                            .bg(if is_settings {
                                theme.accent_soft
                            } else {
                                gpui::transparent_black()
                            })
                            .hover(|s| s.bg(theme.bg_card_hover))
                            .cursor_pointer()
                            .on_click(cx.listener(|view, _, window, cx| {
                                view.active_page = if view.active_page == AppPage::Settings {
                                    view.focus_search(window, cx);
                                    AppPage::Clipboard
                                } else {
                                    AppPage::Settings
                                };
                                cx.notify();
                            }))
                            .child(icon_svg(
                                "icons/settings.svg",
                                13.5,
                                if is_settings {
                                    theme.accent_text
                                } else {
                                    theme.text_secondary
                                },
                            )),
                    )
                    .child(
                        div()
                            .id("btn-window-hide")
                            .size(px(26.))
                            .flex()
                            .items_center()
                            .justify_center()
                            .rounded(px(6.))
                            .hover(|s| s.bg(theme.bg_card_hover))
                            .cursor_pointer()
                            .on_click(|_, _, _| {
                                win_native::hide_main_window();
                            })
                            .child(icon_svg("icons/minus.svg", 13.5, theme.text_secondary)),
                    )
                    .child(
                        div()
                            .id("btn-window-close-to-tray")
                            .size(px(26.))
                            .flex()
                            .items_center()
                            .justify_center()
                            .rounded(px(6.))
                            .hover(|s| s.bg(theme.danger_soft))
                            .cursor_pointer()
                            .on_click(|_, _, _| {
                                win_native::hide_main_window();
                            })
                            .child(icon_svg("icons/x.svg", 13.5, theme.text_secondary)),
                    ),
            )
    }

    fn render_search_and_filters(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let theme = self.theme;
        let has_keyword = !self.keyword.is_empty();

        let kinds: [(Option<ContentKind>, &'static str); 7] = [
            (None, "全部"),
            (Some(ContentKind::Text), "文本"),
            (Some(ContentKind::Link), "链接"),
            (Some(ContentKind::Image), "图片"),
            (Some(ContentKind::File), "文件"),
            (Some(ContentKind::Color), "色值"),
            (Some(ContentKind::Html), "富文本"),
        ];

        div()
            .flex()
            .flex_col()
            .gap(px(8.))
            .px(px(12.))
            .py(px(10.))
            .bg(theme.bg_panel)
            .border_b_1()
            .border_color(theme.border_subtle)
            // Command search bar
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.))
                    .child(
                        div()
                            .flex_1()
                            .h(px(36.))
                            .px(px(11.))
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(8.))
                            .rounded(px(9.))
                            .bg(theme.bg_input)
                            .border_1()
                            .border_color(theme.border_default)
                            .child(icon_svg("icons/search.svg", 15., theme.text_muted))
                            .child(div().flex_1().min_w_0().child(self.search_input.clone()))
                            .when(has_keyword, |el| {
                                el.child(
                                    div()
                                        .id("btn-clear-search")
                                        .size(px(20.))
                                        .flex()
                                        .items_center()
                                        .justify_center()
                                        .rounded(px(10.))
                                        .hover(|s| s.bg(theme.bg_card_hover))
                                        .cursor_pointer()
                                        .on_click(cx.listener(|view, _, _, cx| {
                                            view.search_input.update(cx, |i, cx| i.clear(cx));
                                        }))
                                        .child(icon_svg("icons/x.svg", 12., theme.text_muted)),
                                )
                            })
                            .child(kbd_badge("Alt+V", &theme)),
                    )
                    .child(
                        div()
                            .id("btn-filter-fav")
                            .h(px(36.))
                            .px(px(11.))
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(5.))
                            .rounded(px(9.))
                            .bg(if self.only_favorited {
                                theme.warning_soft
                            } else {
                                theme.bg_input
                            })
                            .border_1()
                            .border_color(if self.only_favorited {
                                theme.star
                            } else {
                                theme.border_default
                            })
                            .hover(|s| s.bg(theme.bg_card_hover))
                            .cursor_pointer()
                            .on_click(cx.listener(|view, _, _, cx| {
                                view.only_favorited = !view.only_favorited;
                                view.refresh(cx);
                            }))
                            .child(icon_svg(
                                if self.only_favorited {
                                    "icons/star-filled.svg"
                                } else {
                                    "icons/star.svg"
                                },
                                13.5,
                                if self.only_favorited {
                                    theme.star
                                } else {
                                    theme.text_secondary
                                },
                            ))
                            .child(
                                div()
                                    .text_size(px(12.))
                                    .font_weight(gpui::FontWeight::MEDIUM)
                                    .text_color(if self.only_favorited {
                                        theme.star
                                    } else {
                                        theme.text_secondary
                                    })
                                    .child("收藏"),
                            ),
                    ),
            )
            // Filter pills row
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .justify_between()
                    .child(div().flex().flex_row().items_center().gap(px(5.)).children(
                        kinds.into_iter().enumerate().map(|(idx, (kind, label))| {
                            let active = self.selected_kind == kind;
                            div()
                                .id(("kind-pill", idx))
                                .px(px(10.))
                                .py(px(3.))
                                .rounded(px(12.))
                                .bg(if active {
                                    theme.accent_soft
                                } else {
                                    gpui::transparent_black()
                                })
                                .border_1()
                                .border_color(if active {
                                    theme.accent
                                } else {
                                    gpui::transparent_black()
                                })
                                .hover(|s| if active { s } else { s.bg(theme.bg_card_hover) })
                                .cursor_pointer()
                                .on_click(cx.listener(move |view, _, _, cx| {
                                    view.selected_kind = kind;
                                    view.refresh(cx);
                                }))
                                .text_size(px(12.))
                                .font_weight(if active {
                                    gpui::FontWeight::SEMIBOLD
                                } else {
                                    gpui::FontWeight::NORMAL
                                })
                                .text_color(if active {
                                    theme.accent_text
                                } else {
                                    theme.text_secondary
                                })
                                .child(label)
                        }),
                    ))
                    .child(
                        div()
                            .text_size(px(11.5))
                            .text_color(theme.text_muted)
                            .child(SharedString::from(format!("共 {} 条", self.total_count))),
                    ),
            )
    }

    fn render_footer(&self) -> impl IntoElement {
        let theme = self.theme;
        div()
            .flex()
            .flex_row()
            .items_center()
            .justify_between()
            .h(px(30.))
            .px(px(12.))
            .bg(theme.bg_titlebar)
            .border_t_1()
            .border_color(theme.border_subtle)
            .child(
                div()
                    .text_size(px(11.))
                    .text_color(theme.accent_text)
                    .child(SharedString::from(self.status_toast.clone())),
            )
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(10.))
                    .text_size(px(10.5))
                    .text_color(theme.text_muted)
                    .child("↑↓ 选择")
                    .child("Enter 粘贴")
                    .child("Shift+Enter 纯文本")
                    .child("Ctrl+P 置顶")
                    .child("Ctrl+D 收藏")
                    .child("Esc 隐藏"),
            )
    }
}

impl Focusable for EcoPasteView {
    fn focus_handle(&self, _: &App) -> FocusHandle {
        self.focus_handle.clone()
    }
}

impl Render for EcoPasteView {
    fn render(&mut self, _window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let theme = self.theme;

        div()
            .size_full()
            .flex()
            .flex_col()
            .bg(theme.bg_canvas)
            .text_color(theme.text_primary)
            .font_family("Microsoft YaHei UI")
            .key_context("EcoPasteApp")
            .track_focus(&self.focus_handle)
            .on_action(cx.listener(|view, _: &SelectNext, _, cx| {
                if !view.items.is_empty() {
                    let next = (view.selected_idx + 1).min(view.items.len() - 1);
                    view.select_index(next, cx);
                }
            }))
            .on_action(cx.listener(|view, _: &SelectPrev, _, cx| {
                if !view.items.is_empty() {
                    let prev = view.selected_idx.saturating_sub(1);
                    view.select_index(prev, cx);
                }
            }))
            .on_action(cx.listener(|view, _: &PastePrimary, _, cx| {
                if view.active_page == AppPage::Clipboard {
                    let plain = view.settings.general.paste_as_plain_text_default;
                    view.paste_selected(plain, cx);
                }
            }))
            .on_action(cx.listener(|view, _: &PastePlain, _, cx| {
                if view.active_page == AppPage::Clipboard {
                    view.paste_selected(true, cx);
                }
            }))
            .on_action(cx.listener(|view, _: &TogglePinAction, _, cx| {
                if view.active_page == AppPage::Clipboard {
                    view.toggle_pin_selected(cx);
                }
            }))
            .on_action(cx.listener(|view, _: &ToggleFavAction, _, cx| {
                if view.active_page == AppPage::Clipboard {
                    view.toggle_favorite_selected(cx);
                }
            }))
            .on_action(cx.listener(|view, _: &DeleteSelectedAction, _, cx| {
                if view.active_page == AppPage::Clipboard {
                    view.delete_selected(cx);
                }
            }))
            .on_action(cx.listener(|view, _: &FocusSearch, window, cx| {
                view.active_page = AppPage::Clipboard;
                view.focus_search(window, cx);
                cx.notify();
            }))
            .on_action(cx.listener(|view, _: &ToggleSettings, window, cx| {
                view.active_page = if view.active_page == AppPage::Settings {
                    view.focus_search(window, cx);
                    AppPage::Clipboard
                } else {
                    AppPage::Settings
                };
                cx.notify();
            }))
            .on_action(cx.listener(|view, _: &HidePanel, window, cx| {
                if view.active_page == AppPage::Settings {
                    view.active_page = AppPage::Clipboard;
                    view.focus_search(window, cx);
                    cx.notify();
                } else {
                    win_native::hide_main_window();
                }
            }))
            .child(self.render_titlebar(cx))
            .child(match self.active_page {
                AppPage::Clipboard => div()
                    .flex_1()
                    .min_h_0()
                    .flex()
                    .flex_col()
                    .child(self.render_search_and_filters(cx))
                    .child(
                        div()
                            .flex_1()
                            .min_h_0()
                            .flex()
                            .flex_row()
                            .child(self.render_list_panel(cx))
                            .child(self.render_detail_panel(cx)),
                    )
                    .into_any_element(),
                AppPage::Settings => self.render_settings_view(cx).into_any_element(),
            })
            .child(self.render_footer())
    }
}

fn default_desktop_child(file_name: &str) -> String {
    if let Ok(profile) = std::env::var("USERPROFILE") {
        format!("{profile}\\Desktop\\{file_name}")
    } else if let Ok(home) = std::env::var("HOME") {
        format!("{home}/Desktop/{file_name}")
    } else {
        file_name.to_string()
    }
}
