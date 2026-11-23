use std::fs;
use std::path::PathBuf;

use ecopaste_core_engine::ClipboardEngine;
use ecopaste_core_model::CoreResult;

fn default_data_dir() -> PathBuf {
    if let Some(local) = std::env::var_os("LOCALAPPDATA") {
        return PathBuf::from(local).join("EcoPaste");
    }
    if let Some(home) = std::env::var_os("HOME") {
        return PathBuf::from(home).join(".ecopaste");
    }
    PathBuf::from(".ecopaste")
}

fn configured_directories() -> Option<(PathBuf, PathBuf)> {
    let location = default_data_dir().join("data-location");
    let content = fs::read_to_string(location).ok()?;
    let (next, previous) = content.split_once('\n')?;
    let next = PathBuf::from(next.trim());
    let previous = PathBuf::from(previous.trim());
    (next.is_absolute() && previous.is_absolute()).then_some((next, previous))
}

pub fn open_engine() -> CoreResult<ClipboardEngine> {
    if let Some((next, previous)) = configured_directories() {
        for path in [next, previous] {
            if path.is_dir() {
                match ClipboardEngine::open(&path) {
                    Ok(engine) => return Ok(engine),
                    Err(error) => tracing::warn!(
                        %error,
                        dir = %path.display(),
                        "Could not open EcoPaste data directory"
                    ),
                }
            }
        }
    }
    ClipboardEngine::open(default_data_dir())
}
