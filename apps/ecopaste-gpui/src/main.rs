#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod assets;
mod text_input;
mod theme;
mod views;
mod win_native;

use std::path::PathBuf;
use std::sync::{mpsc, Arc};

use ecopaste_core_engine::ClipboardEngine;
use gpui::{
    px, size, App, AppContext, Application, Bounds, TitlebarOptions, WindowBounds, WindowOptions,
};
use raw_window_handle::HasWindowHandle;

use crate::assets::EmbeddedAssets;
use crate::text_input::bind_input_keys;
use crate::views::{bind_app_keys, EcoPasteView};

fn resolve_data_dir() -> PathBuf {
    if let Ok(local_app_data) = std::env::var("LOCALAPPDATA") {
        return PathBuf::from(local_app_data).join("EcoPaste");
    }
    if let Ok(home) = std::env::var("HOME") {
        return PathBuf::from(home).join(".ecopaste");
    }
    PathBuf::from(".ecopaste")
}

fn main() {
    let _ = tracing_subscriber::fmt().try_init();

    if !win_native::ensure_single_instance() {
        return;
    }

    let data_dir = resolve_data_dir();
    let engine = Arc::new(
        ClipboardEngine::open(&data_dir).expect("failed to initialize EcoPaste core engine"),
    );
    let _ = engine.start_watching();

    let (sys_tx, sys_rx) = mpsc::channel();
    win_native::start_system_integration(sys_tx);

    let engine_for_app = engine.clone();
    Application::new()
        .with_assets(EmbeddedAssets)
        .run(move |cx: &mut App| {
            bind_input_keys(cx);
            bind_app_keys(cx);

            let bounds = Bounds::centered(None, size(px(900.), px(600.)), cx);
            let sys_rx_slot = parking_lot::Mutex::new(Some(sys_rx));

            cx.open_window(
                WindowOptions {
                    window_bounds: Some(WindowBounds::Windowed(bounds)),
                    window_min_size: Some(size(px(760.), px(480.))),
                    titlebar: Some(TitlebarOptions {
                        title: Some("EcoPaste".into()),
                        appears_transparent: true,
                        ..Default::default()
                    }),
                    ..Default::default()
                },
                move |window, cx| {
                    if let Ok(handle) = window.window_handle() {
                        win_native::register_main_window(handle.as_raw(), true);
                    }
                    let rx = sys_rx_slot
                        .lock()
                        .take()
                        .unwrap_or_else(|| mpsc::channel().1);
                    cx.new(|cx| EcoPasteView::new(engine_for_app.clone(), rx, window, cx))
                },
            )
            .expect("failed to open EcoPaste main window");

            cx.activate(true);
        });

    engine.stop_watching();
    win_native::shutdown_system_integration();
}
