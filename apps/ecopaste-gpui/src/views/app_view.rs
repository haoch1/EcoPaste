use std::collections::{HashMap, HashSet};
use std::sync::{Arc, mpsc};
use std::time::Duration;

use ecopaste_core_engine::ClipboardEngine;
use ecopaste_core_model::{ClipboardItemSummary, ContentKind, CoreError, SearchQuery};
use gpui_kit::assets::IconName;
use gpui_kit::component::{
    ActiveTheme, Icon, Sizable,
    alert::Alert,
    h_flex,
    input::{Input, InputEvent, InputState},
    label::Label,
    separator::Separator,
    status_bar::StatusBar,
    toolbar::{Toolbar, ToolbarGroup},
    v_flex,
};
use gpui_kit::{
    App, Context, Entity, FocusHandle, Focusable, Image, KeyBinding, ListAlignment, ListState,
    Subscription, Window, WindowControlArea, actions, img, prelude::*, px, transparent_black,
};

use crate::assets::{self, ecopaste_icon};
use crate::views::helpers::icon_button;
use crate::win_native::{self, SystemCommand};

const INITIAL_PAGE_LIMIT: u32 = 200;
const MAX_PAGE_LIMIT: u32 = 2_000;

actions!(
    clipboard,
    [
        SelectNext,
        SelectPrev,
        PastePrimary,
        PastePlain,
        TogglePinAction,
        ToggleFavAction,
        DeleteSelectedAction,
        FocusSearch,
        HidePanel,
    ]
);

pub fn bind_app_keys(cx: &mut App) {
    let main = Some("EcoPaste");
    let search = Some("EcoPaste > Input");
    cx.bind_keys([
        KeyBinding::new("down", SelectNext, main),
        KeyBinding::new("up", SelectPrev, main),
        KeyBinding::new("enter", PastePrimary, main),
        KeyBinding::new("shift-enter", PastePlain, main),
        KeyBinding::new("down", SelectNext, search),
        KeyBinding::new("up", SelectPrev, search),
        KeyBinding::new("enter", PastePrimary, search),
        KeyBinding::new("shift-enter", PastePlain, search),
        KeyBinding::new("escape", HidePanel, search),
        KeyBinding::new("ctrl-p", TogglePinAction, main),
        KeyBinding::new("ctrl-d", ToggleFavAction, main),
        KeyBinding::new("ctrl-delete", DeleteSelectedAction, main),
        KeyBinding::new("ctrl-f", FocusSearch, main),
        KeyBinding::new("ctrl-k", FocusSearch, main),
        KeyBinding::new("escape", HidePanel, main),
    ]);
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum FilterCategory {
    All,
    Text,
    Image,
    File,
}

#[derive(Clone, Copy)]
pub(super) enum ItemAction {
    Copy,
    Favorite,
    Pin,
    Delete,
}

pub struct EcoPasteView {
    pub(super) engine: Arc<ClipboardEngine>,
    pub(super) items: Vec<ClipboardItemSummary>,
    pub(super) source_icons: HashMap<String, Option<Arc<Image>>>,
    pub(super) selected_idx: usize,
    pub(super) list_scroll: ListState,
    pub(super) keyword: String,
    pub(super) only_favorited: bool,
    filter_category: FilterCategory,
    search_input: Entity<InputState>,
    loaded_limit: u32,
    has_more: bool,
    total_count: u64,
    paste_as_plain_text: bool,
    window_pinned: bool,
    status_notice: Option<String>,
    status_seq: u64,
    error: Option<String>,
    focus_handle: FocusHandle,
    _search_subscription: Subscription,
}

impl EcoPasteView {
    pub fn new(
        engine: Arc<ClipboardEngine>,
        sys_rx: mpsc::Receiver<SystemCommand>,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) -> Self {
        let settings = engine.get_settings();
        let search_input = cx.new(|cx| {
            InputState::new(window, cx).placeholder("搜索剪贴板、拼音或备注...")
        });
        let search_subscription = cx.subscribe(
            &search_input,
            |view, input, event: &InputEvent, cx| {
                if matches!(event, InputEvent::Change) {
                    view.keyword = input.read(cx).value().to_string();
                    view.reset_search(cx);
                }
            },
        );
        search_input.focus_handle(cx).focus(window, cx);

        let mut core_rx = engine.subscribe_events();
        cx.spawn_in(window, async move |this, cx| loop {
            cx.background_executor()
                .timer(Duration::from_millis(90))
                .await;
            let mut core_changed = false;
            while core_rx.try_recv().is_ok() {
                core_changed = true;
            }
            let commands: Vec<_> = sys_rx.try_iter().collect();
            if !core_changed && commands.is_empty() {
                continue;
            }
            let alive = cx.update(|window, cx| {
                let Some(entity) = this.upgrade() else {
                    return false;
                };
                entity.update(cx, |view, cx| {
                    if core_changed {
                        view.refresh(cx);
                    }
                    for command in commands {
                        view.handle_system_command(command, window, cx);
                    }
                });
                true
            });
            if !alive.unwrap_or(false) {
                break;
            }
        })
        .detach();

        let mut view = Self {
            engine,
            items: Vec::new(),
            source_icons: HashMap::new(),
            selected_idx: 0,
            list_scroll: ListState::new(0, ListAlignment::Top, px(240.)),
            keyword: String::new(),
            only_favorited: false,
            filter_category: FilterCategory::All,
            search_input,
            loaded_limit: INITIAL_PAGE_LIMIT,
            has_more: false,
            total_count: 0,
            paste_as_plain_text: settings.general.paste_as_plain_text_default,
            window_pinned: true,
            status_notice: None,
            status_seq: 0,
            error: None,
            focus_handle: cx.focus_handle(),
            _search_subscription: search_subscription,
        };
        view.refresh(cx);
        view
    }

    fn handle_system_command(
        &mut self,
        command: SystemCommand,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) {
        match command {
            SystemCommand::TogglePanel => {
                if win_native::toggle_main_window() {
                    self.focus_search(window, cx);
                    self.refresh(cx);
                }
            }
            SystemCommand::ShowPanel => {
                win_native::show_main_window();
                self.focus_search(window, cx);
                self.refresh(cx);
            }
            SystemCommand::OpenDataDir => {
                self.open_data_dir(cx);
            }
            SystemCommand::Quit => {
                self.engine.stop_watching();
                win_native::shutdown_system_integration();
                cx.quit();
            }
        }
    }

    fn open_data_dir(&mut self, cx: &mut Context<Self>) {
        let dir = self.engine.data_dir().to_path_buf();
        #[cfg(target_os = "windows")]
        let res = std::process::Command::new("explorer").arg(&dir).spawn();
        #[cfg(not(target_os = "windows"))]
        let res = std::process::Command::new("xdg-open").arg(&dir).spawn();

        match res {
            Ok(_) => self.show_notice("已打开数据目录", cx),
            Err(error) => {
                self.error = Some(format!("无法打开数据目录：{error}"));
                cx.notify();
            }
        }
    }

    fn focus_search(&self, window: &mut Window, cx: &mut Context<Self>) {
        self.search_input.focus_handle(cx).focus(window, cx);
    }

    fn show_notice(&mut self, message: impl Into<String>, cx: &mut Context<Self>) {
        self.status_seq = self.status_seq.wrapping_add(1);
        let seq = self.status_seq;
        self.status_notice = Some(message.into());
        cx.notify();
        cx.spawn(async move |view, cx| {
            cx.background_executor()
                .timer(Duration::from_millis(2_200))
                .await;
            let _ = view.update(cx, |panel, cx| {
                if panel.status_seq == seq {
                    panel.status_notice = None;
                    cx.notify();
                }
            });
        })
        .detach();
    }

    fn refresh(&mut self, cx: &mut Context<Self>) {
        let keyword = self.keyword.trim();
        let (kind, text_group) = match self.filter_category {
            FilterCategory::All => (None, false),
            FilterCategory::Text => (None, true),
            FilterCategory::Image => (Some(ContentKind::Image), false),
            FilterCategory::File => (Some(ContentKind::File), false),
        };
        let query = SearchQuery {
            keyword: (!keyword.is_empty()).then(|| keyword.to_string()),
            kind,
            text_group,
            only_favorited: self.only_favorited,
            limit: self.loaded_limit,
            ..SearchQuery::default()
        };
        self.paste_as_plain_text = self
            .engine
            .get_settings()
            .general
            .paste_as_plain_text_default;
        match self.engine.search(&query) {
            Ok(page) => {
                let selected = self.items.get(self.selected_idx).map(|item| &item.id);
                self.selected_idx = selected
                    .and_then(|id| page.items.iter().position(|item| &item.id == id))
                    .unwrap_or_else(|| self.selected_idx.min(page.items.len().saturating_sub(1)));
                if self.items != page.items {
                    let anchor = self.list_scroll.logical_scroll_top();
                    self.list_scroll.reset(page.items.len());
                    if anchor.item_ix < page.items.len() {
                        self.list_scroll.scroll_to(anchor);
                    }
                    self.items = page.items;
                }
                self.load_source_icons(cx);
                self.total_count = page.total;
                self.has_more = page.has_more;
            }
            Err(error) => self.error = Some(format!("查询失败：{error}")),
        }
        cx.notify();
    }

    fn load_source_icons(&mut self, cx: &mut Context<Self>) {
        if !cfg!(target_os = "windows") {
            return;
        }
        let paths: HashSet<_> = self
            .items
            .iter()
            .filter_map(|item| item.source_app_path.as_deref())
            .collect();
        let missing: Vec<_> = paths
            .iter()
            .copied()
            .filter(|path| !self.source_icons.contains_key(*path))
            .map(str::to_owned)
            .collect();
        if missing.is_empty() {
            return;
        }
        if self.source_icons.len() + missing.len() > 256 {
            self.source_icons
                .retain(|path, _| paths.contains(path.as_str()));
        }
        self.source_icons
            .extend(missing.iter().map(|path| (path.clone(), None)));
        let icons = cx.background_executor().spawn(async move {
            missing
                .into_iter()
                .filter_map(|path| {
                    let icon = assets::load_source_icon(&path)?;
                    Some((path, icon))
                })
                .collect::<Vec<_>>()
        });
        cx.spawn(async move |view, cx| {
            let icons = icons.await;
            if icons.is_empty() {
                return;
            }
            let _ = view.update(cx, |panel, cx| {
                for (path, icon) in icons {
                    if let Some(entry) = panel.source_icons.get_mut(&path) {
                        *entry = Some(icon);
                    }
                }
                cx.notify();
            });
        })
        .detach();
    }

    fn reset_search(&mut self, cx: &mut Context<Self>) {
        self.selected_idx = 0;
        self.loaded_limit = INITIAL_PAGE_LIMIT;
        self.has_more = false;
        self.error = None;
        self.items.clear();
        self.list_scroll.reset(0);
        self.refresh(cx);
    }

    pub(super) fn select_index(&mut self, ix: usize, cx: &mut Context<Self>) {
        if ix < self.items.len() {
            self.selected_idx = ix;
            self.list_scroll.scroll_to_reveal_item(ix);
            if self.has_more
                && ix + 15 >= self.items.len()
                && self.loaded_limit < MAX_PAGE_LIMIT
            {
                self.loaded_limit = (self.loaded_limit + INITIAL_PAGE_LIMIT).min(MAX_PAGE_LIMIT);
                self.refresh(cx);
                return;
            }
            cx.notify();
        }
    }

    pub(super) fn paste_selected(&mut self, plain_text: bool, cx: &mut Context<Self>) {
        let Some(item) = self.items.get(self.selected_idx) else {
            return;
        };
        let id = item.id.clone();
        if let Err(error) = self.engine.copy_item(&id, plain_text) {
            self.error = Some(match error {
                CoreError::NoPlainText => "当前记录不包含纯文本内容".to_string(),
                CoreError::NoClipboardContent => "当前记录内容已失效，无法粘贴".to_string(),
                other => format!("粘贴失败：{other}"),
            });
            cx.notify();
            return;
        }

        self.error = None;
        let engine = self.engine.clone();
        win_native::hide_main_window();
        std::thread::spawn(move || {
            std::thread::sleep(Duration::from_millis(65));
            if let Err(error) = engine.trigger_paste() {
                tracing::warn!(%error, "Clipboard paste keystroke injection failed");
            }
        });
        cx.notify();
    }

    pub(super) fn paste_default(&mut self, cx: &mut Context<Self>) {
        self.paste_selected(self.paste_as_plain_text, cx);
    }

    pub(super) fn item_action(&mut self, ix: usize, action: ItemAction, cx: &mut Context<Self>) {
        let Some(item) = self.items.get(ix) else {
            return;
        };
        let id = item.id.clone();
        self.selected_idx = ix;
        let outcome = match action {
            ItemAction::Copy => self
                .engine
                .copy_item(&id, false)
                .map(|()| "已复制到剪贴板"),
            ItemAction::Favorite => self.engine.toggle_favorite(&id).map(|updated| {
                if updated.favorited {
                    "已加入收藏"
                } else {
                    "已取消收藏"
                }
            }),
            ItemAction::Pin => self.engine.toggle_pin(&id).map(|updated| {
                if updated.pinned {
                    "已置顶记录"
                } else {
                    "已取消置顶"
                }
            }),
            ItemAction::Delete => self.engine.delete_item(&id).map(|_| "已删除记录"),
        };
        match outcome {
            Ok(notice) => {
                self.error = None;
                self.refresh(cx);
                self.show_notice(notice, cx);
            }
            Err(error) => {
                let name = match action {
                    ItemAction::Copy => "复制",
                    ItemAction::Favorite => "收藏",
                    ItemAction::Pin => "置顶",
                    ItemAction::Delete => "删除",
                };
                self.error = Some(match error {
                    CoreError::NoClipboardContent => "当前记录内容已失效".to_string(),
                    other => format!("{name}失败：{other}"),
                });
                self.refresh(cx);
            }
        }
    }

    fn header(&self, cx: &mut Context<Self>) -> impl IntoElement {
        let muted = cx.theme().muted_foreground;
        let input_bg = cx.theme().colors.list;

        v_flex()
            .flex_none()
            .px(px(16.))
            .pt(px(12.))
            .pb(px(6.))
            .gap(px(10.))
            .child(
                h_flex()
                    .h(px(32.))
                    .justify_between()
                    .child(
                        h_flex()
                            .h_full()
                            .flex_1()
                            .gap(px(8.))
                            .window_control_area(WindowControlArea::Drag)
                            .child(img(assets::LOGO).size(px(24.)).rounded(px(5.)))
                            .child(
                                Label::new("EcoPaste")
                                    .text_size(px(15.))
                                    .font_weight(gpui_kit::FontWeight::SEMIBOLD),
                            ),
                    )
                    .child(
                        Toolbar::new("window-actions")
                            .p_0()
                            .gap(px(2.))
                            .child(
                                icon_button(
                                    "pin-window",
                                    ecopaste_icon(assets::WINDOW_PIN),
                                    if self.window_pinned {
                                        "取消固定窗口"
                                    } else {
                                        "固定窗口"
                                    },
                                    self.window_pinned,
                                )
                                .on_click(cx.listener(|view, _, _, cx| {
                                    view.window_pinned = !view.window_pinned;
                                    win_native::set_always_on_top(view.window_pinned);
                                    view.show_notice(
                                        if view.window_pinned {
                                            "窗口已固定置顶"
                                        } else {
                                            "已取消窗口置顶"
                                        },
                                        cx,
                                    );
                                })),
                            ),
                    ),
            )
            .child(
                Input::new(&self.search_input)
                    .id("clipboard-search")
                    .h(px(38.))
                    .bg(input_bg)
                    .aria_label("搜索剪贴板")
                    .cleanable(true)
                    .prefix(Icon::new(IconName::Search).small().text_color(muted)),
            )
            .child(
                Toolbar::new("history-controls")
                    .p_0()
                    .gap(px(8.))
                    .content(
                        ToolbarGroup::new("history-scope")
                            .label("历史范围")
                            .children(
                                [
                                    (false, "history", assets::HISTORY, "历史"),
                                    (true, "favorites", assets::FAVORITES, "收藏"),
                                ]
                                .map(|(favorite, id, icon, label)| {
                                    icon_button(
                                        id,
                                        ecopaste_icon(icon),
                                        label,
                                        self.only_favorited == favorite,
                                    )
                                    .on_click(cx.listener(
                                        move |view, _, _, cx| {
                                            if view.only_favorited != favorite {
                                                view.only_favorited = favorite;
                                                view.reset_search(cx);
                                            }
                                        },
                                    ))
                                }),
                            ),
                    )
                    .content(Separator::vertical().h(px(16.)))
                    .content(
                        ToolbarGroup::new("history-kind")
                            .label("类型筛选")
                            .children(
                                [
                                    (FilterCategory::Text, "text", assets::TEXT, "文本"),
                                    (FilterCategory::Image, "image", assets::IMAGES, "图片"),
                                    (FilterCategory::File, "file", assets::FILES, "文件"),
                                ]
                                .map(|(filter, id, icon, label)| {
                                    icon_button(
                                        id,
                                        ecopaste_icon(icon),
                                        label,
                                        self.filter_category == filter,
                                    )
                                    .on_click(cx.listener(
                                        move |view, _, _, cx| {
                                            view.filter_category =
                                                if view.filter_category == filter {
                                                    FilterCategory::All
                                                } else {
                                                    filter
                                                };
                                            view.reset_search(cx);
                                        },
                                    ))
                                }),
                            ),
                    ),
            )
    }
}

impl Render for EcoPasteView {
    fn render(&mut self, _window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let count_label = if self.has_more {
            format!("已加载 {} / 共 {} 项", self.items.len(), self.total_count)
        } else {
            format!("共 {} 项", self.total_count)
        };
        let right_label = match self.status_notice.as_deref() {
            Some(notice) => Label::new(notice.to_string())
                .text_size(px(11.5))
                .text_color(cx.theme().primary),
            None => Label::new("Enter 粘贴 · Shift+Enter 纯文本")
                .text_size(px(11.5))
                .text_color(cx.theme().muted_foreground),
        };

        v_flex()
            .size_full()
            .bg(cx.theme().background)
            .text_color(cx.theme().foreground)
            .key_context("EcoPaste")
            .track_focus(&self.focus_handle)
            .on_action(cx.listener(|view, _: &SelectNext, _, cx| {
                let next = (view.selected_idx + 1).min(view.items.len().saturating_sub(1));
                view.select_index(next, cx);
            }))
            .on_action(cx.listener(|view, _: &SelectPrev, _, cx| {
                view.select_index(view.selected_idx.saturating_sub(1), cx);
            }))
            .on_action(cx.listener(|view, _: &PastePrimary, _, cx| {
                view.paste_default(cx);
            }))
            .on_action(cx.listener(|view, _: &PastePlain, _, cx| {
                view.paste_selected(true, cx);
            }))
            .on_action(cx.listener(|view, _: &TogglePinAction, _, cx| {
                view.item_action(view.selected_idx, ItemAction::Pin, cx);
            }))
            .on_action(cx.listener(|view, _: &ToggleFavAction, _, cx| {
                view.item_action(view.selected_idx, ItemAction::Favorite, cx);
            }))
            .on_action(cx.listener(|view, _: &DeleteSelectedAction, _, cx| {
                view.item_action(view.selected_idx, ItemAction::Delete, cx);
            }))
            .on_action(cx.listener(|view, _: &FocusSearch, window, cx| {
                view.focus_search(window, cx);
            }))
            .on_action(cx.listener(|view, _: &HidePanel, window, cx| {
                if !view.keyword.is_empty() {
                    view.search_input
                        .update(cx, |input, cx| input.set_value("", window, cx));
                    view.keyword.clear();
                    view.reset_search(cx);
                } else {
                    win_native::hide_main_window();
                }
            }))
            .child(self.header(cx))
            .when_some(self.error.clone(), |el, error| {
                el.child(
                    Alert::error("clipboard-error", error)
                        .banner()
                        .on_close(cx.listener(|view, _, _, cx| {
                            view.error = None;
                            cx.notify();
                        })),
                )
            })
            .child(self.render_list_panel(cx))
            .child(
                StatusBar::new()
                    .flex_none()
                    .h(px(34.))
                    .px(px(16.))
                    .bg(transparent_black())
                    .border_0()
                    .left(
                        Label::new(count_label)
                            .text_size(px(11.5))
                            .text_color(cx.theme().muted_foreground),
                    )
                    .right(right_label),
            )
    }
}
