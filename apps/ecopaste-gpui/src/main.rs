#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

extern crate gpui_kit as gpui;

mod assets;
mod data_location;
mod theme;
mod views;
mod win_native;

use std::sync::{mpsc, Arc};

use ecopaste_core_model::Settings;
use gpui_kit::{
    px, size, App, AppContext, Bounds, TitlebarOptions, WindowBackgroundAppearance, WindowBounds,
    WindowOptions,
};
use raw_window_handle::HasWindowHandle;

use crate::assets::EmbeddedAssets;
use crate::views::{bind_app_keys, EcoPasteView};

const PANEL_WIDTH: f32 = 464.;
const PANEL_HEIGHT: f32 = 716.;

fn main() {
    let _ = tracing_subscriber::fmt().try_init();
    if !win_native::ensure_single_instance() {
        return;
    }

    let engine = Arc::new(data_location::open_engine().expect("failed to initialize EcoPaste"));
    let previous = engine.get_settings();
    let mut settings = previous.clone();
    let defaults = Settings::default();
    settings.general.toggle_shortcut = defaults.general.toggle_shortcut;
    settings.privacy.max_payload_bytes = defaults.privacy.max_payload_bytes;
    settings.privacy.max_image_bytes = defaults.privacy.max_image_bytes;
    settings.retention.max_items = defaults.retention.max_items;
    settings.retention.max_age_days = defaults.retention.max_age_days;
    settings.retention.max_image_cache_bytes = defaults.retention.max_image_cache_bytes;
    if settings != previous {
        engine
            .update_settings(settings)
            .expect("failed to apply EcoPaste limits");
    }
    let _ = engine.start_watching();
    let (sys_tx, sys_rx) = mpsc::channel();
    win_native::start_system_integration(sys_tx);

    let start_hidden = std::env::args().any(|arg| arg == "--silent" || arg == "--hidden");
    let view_engine = engine.clone();
    gpui_kit::application()
        .with_assets(EmbeddedAssets)
        .run(move |cx: &mut App| {
            gpui_kit::init(cx);
            gpui_kit::component::set_locale("zh-CN");
            bind_app_keys(cx);

            let bounds = Bounds::centered(None, size(px(PANEL_WIDTH), px(PANEL_HEIGHT)), cx);
            gpui_kit::open_window(
                WindowOptions {
                    window_bounds: Some(WindowBounds::Windowed(bounds)),
                    window_min_size: Some(size(px(390.), px(480.))),
                    window_background: if cfg!(target_os = "windows") {
                        WindowBackgroundAppearance::Blurred
                    } else {
                        WindowBackgroundAppearance::Opaque
                    },
                    titlebar: Some(TitlebarOptions {
                        title: Some("EcoPaste".into()),
                        appears_transparent: true,
                        ..Default::default()
                    }),
                    ..Default::default()
                },
                cx,
                move |window, cx| {
                    theme::apply(window, cx);
                    if let Ok(handle) = HasWindowHandle::window_handle(window) {
                        win_native::register_main_window(handle.as_raw(), start_hidden);
                    }
                    cx.new(|cx| EcoPasteView::new(view_engine, sys_rx, window, cx))
                },
            )
            .expect("failed to open EcoPaste");
            if !start_hidden {
                cx.activate(true);
            }
        });

    engine.stop_watching();
    win_native::shutdown_system_integration();
}
