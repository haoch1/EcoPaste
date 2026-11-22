//! Panic-safe C ABI for Windows WinUI 3 (.NET 8 P/Invoke) and cross-language integration tests.

use std::ffi::{CStr, CString};
use std::os::raw::c_char;
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::sync::Arc;
use std::time::Duration;

use ecopaste_core_engine::ClipboardEngine;
use ecopaste_core_model::{CoreError, CoreResult, EngineEvent, SearchQuery, Settings};
use ecopaste_core_pipeline::IngestOutcome;
use parking_lot::Mutex;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use tokio::sync::broadcast;

pub struct EcoPasteCContext {
    engine: Arc<ClipboardEngine>,
    event_rx: Mutex<broadcast::Receiver<EngineEvent>>,
}

#[derive(Serialize)]
struct Envelope {
    ok: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    data: Option<Value>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
}

fn to_c_string(s: String) -> *mut c_char {
    CString::new(s)
        .unwrap_or_else(|_| CString::new("{\"ok\":false,\"error\":\"null byte in json\"}").unwrap())
        .into_raw()
}

fn ok_json(val: Value) -> *mut c_char {
    let s = serde_json::to_string(&Envelope {
        ok: true,
        data: Some(val),
        error: None,
    })
    .unwrap_or_else(|e| format!("{{\"ok\":false,\"error\":\"{e}\"}}"));
    to_c_string(s)
}

fn err_json(msg: impl Into<String>) -> *mut c_char {
    let s = serde_json::to_string(&Envelope {
        ok: false,
        data: None,
        error: Some(msg.into()),
    })
    .unwrap_or_else(|_| "{\"ok\":false,\"error\":\"serialization failure\"}".to_string());
    to_c_string(s)
}

unsafe fn read_c_str<'a>(ptr: *const c_char) -> Result<&'a str, String> {
    if ptr.is_null() {
        return Err("null string pointer".to_string());
    }
    CStr::from_ptr(ptr)
        .to_str()
        .map_err(|e| format!("invalid utf-8: {e}"))
}

/// Initialize a new `ClipboardEngine` instance rooted at `data_dir`.
///
/// # Safety
/// `data_dir` must be a valid, non-null, NUL-terminated UTF-8 C string pointer.
/// The returned pointer must eventually be released via [`ecopaste_engine_free`].
#[no_mangle]
pub unsafe extern "C" fn ecopaste_engine_new(data_dir: *const c_char) -> *mut EcoPasteCContext {
    let res = catch_unwind(|| {
        let dir = read_c_str(data_dir).ok()?;
        let engine = ClipboardEngine::open(dir).ok()?;
        let event_rx = engine.subscribe_events();
        Some(Box::into_raw(Box::new(EcoPasteCContext {
            engine: Arc::new(engine),
            event_rx: Mutex::new(event_rx),
        })))
    });
    match res {
        Ok(Some(ptr)) => ptr,
        _ => std::ptr::null_mut(),
    }
}

/// Destroy an engine context created by [`ecopaste_engine_new`].
///
/// # Safety
/// `ctx` must either be null or a pointer previously returned by [`ecopaste_engine_new`]
/// that has not already been freed.
#[no_mangle]
pub unsafe extern "C" fn ecopaste_engine_free(ctx: *mut EcoPasteCContext) {
    if ctx.is_null() {
        return;
    }
    let _ = catch_unwind(AssertUnwindSafe(|| {
        drop(Box::from_raw(ctx));
    }));
}

/// Free a UTF-8 C string returned by [`ecopaste_engine_invoke`] or [`ecopaste_engine_poll_event`].
///
/// # Safety
/// `ptr` must either be null or a pointer returned by this library that has not been freed yet.
#[no_mangle]
pub unsafe extern "C" fn ecopaste_string_free(ptr: *mut c_char) {
    if ptr.is_null() {
        return;
    }
    let _ = catch_unwind(AssertUnwindSafe(|| {
        drop(CString::from_raw(ptr));
    }));
}

/// Poll the next serialized `EngineEvent` JSON string, waiting up to `timeout_ms`.
///
/// # Safety
/// `ctx` must be null or a live pointer returned by [`ecopaste_engine_new`].
/// Non-null returned strings must be freed with [`ecopaste_string_free`].
#[no_mangle]
pub unsafe extern "C" fn ecopaste_engine_poll_event(
    ctx: *mut EcoPasteCContext,
    timeout_ms: u32,
) -> *mut c_char {
    if ctx.is_null() {
        return std::ptr::null_mut();
    }
    let res = catch_unwind(AssertUnwindSafe(|| {
        let ctx = &*ctx;
        let deadline = std::time::Instant::now() + Duration::from_millis(timeout_ms as u64);
        loop {
            let mut rx = ctx.event_rx.lock();
            match rx.try_recv() {
                Ok(ev) => {
                    return serde_json::to_string(&ev).ok().map(to_c_string);
                }
                Err(broadcast::error::TryRecvError::Lagged(_)) => continue,
                Err(broadcast::error::TryRecvError::Closed) => return None,
                Err(broadcast::error::TryRecvError::Empty) => {}
            }
            drop(rx);
            if std::time::Instant::now() >= deadline {
                return None;
            }
            std::thread::sleep(Duration::from_millis(15));
        }
    }));

    match res {
        Ok(Some(ptr)) => ptr,
        _ => std::ptr::null_mut(),
    }
}

/// Dispatch a JSON-encoded command to the core engine, returning a JSON envelope string.
///
/// # Safety
/// `ctx` must be a live pointer from [`ecopaste_engine_new`]. `method` must be a valid
/// NUL-terminated UTF-8 string, and `params_json` must be null or a valid NUL-terminated UTF-8 string.
/// The returned string must be freed with [`ecopaste_string_free`].
#[no_mangle]
pub unsafe extern "C" fn ecopaste_engine_invoke(
    ctx: *mut EcoPasteCContext,
    method: *const c_char,
    params_json: *const c_char,
) -> *mut c_char {
    if ctx.is_null() {
        return err_json("engine context is null");
    }

    let result = catch_unwind(AssertUnwindSafe(|| {
        let ctx = &*ctx;
        let method_name = match read_c_str(method) {
            Ok(s) => s,
            Err(e) => return err_json(e),
        };
        let params_raw = if params_json.is_null() {
            "{}"
        } else {
            match read_c_str(params_json) {
                Ok(s) if !s.trim().is_empty() => s,
                Ok(_) => "{}",
                Err(e) => return err_json(e),
            }
        };

        match dispatch(&ctx.engine, method_name, params_raw) {
            Ok(val) => ok_json(val),
            Err(err) => err_json(err.to_string()),
        }
    }));

    match result {
        Ok(ptr) => ptr,
        Err(_) => err_json("panic caught at C ABI boundary"),
    }
}

#[derive(Deserialize)]
struct IdParam {
    id: String,
}

#[derive(Deserialize)]
struct IngestTextParam {
    text: String,
    source_app_name: Option<String>,
}

#[derive(Deserialize)]
struct CopyPasteParam {
    id: String,
    #[serde(default)]
    plain_text_only: bool,
}

#[derive(Deserialize)]
struct UpdateNoteParam {
    id: String,
    note: Option<String>,
}

#[derive(Deserialize)]
struct AssignGroupParam {
    id: String,
    group_id: Option<String>,
}

#[derive(Deserialize)]
struct CreateGroupParam {
    name: String,
    color: Option<String>,
}

#[derive(Deserialize)]
struct RunActionParam {
    item_id: String,
    action_id: String,
    #[serde(default)]
    copy_result: bool,
}

#[derive(Deserialize)]
struct BackupParam {
    path: String,
    password: String,
}

#[derive(Deserialize)]
struct SyncDirParam {
    sync_dir: String,
    passphrase: String,
}

#[derive(Deserialize)]
struct BlobHashParam {
    hash: String,
}

fn dispatch(engine: &ClipboardEngine, method: &str, params_raw: &str) -> CoreResult<Value> {
    match method {
        "start_watching" => {
            engine.start_watching()?;
            Ok(json!({ "watching": true }))
        }
        "stop_watching" => {
            engine.stop_watching();
            Ok(json!({ "watching": false }))
        }
        "ingest_text" => {
            let p: IngestTextParam = serde_json::from_str(params_raw)?;
            let item = match engine.ingest_text(p.text, p.source_app_name)? {
                IngestOutcome::Captured(i) | IngestOutcome::Deduplicated(i) => Some(i),
                IngestOutcome::Skipped(_) => None,
            };
            Ok(serde_json::to_value(item)?)
        }
        "search" => {
            let q: SearchQuery = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(engine.search(&q)?)?)
        }
        "get_item" => {
            let p: IdParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(engine.get_item(&p.id)?)?)
        }
        "read_blob_path" => {
            let p: BlobHashParam = serde_json::from_str(params_raw)?;
            let path = engine.blob_path(&p.hash)?;
            Ok(json!({ "path": path.to_string_lossy() }))
        }
        "copy_item" => {
            let p: CopyPasteParam = serde_json::from_str(params_raw)?;
            engine.copy_item(&p.id, p.plain_text_only)?;
            Ok(json!({ "copied": true }))
        }
        "paste_item" => {
            let p: CopyPasteParam = serde_json::from_str(params_raw)?;
            engine.paste_item(&p.id, p.plain_text_only)?;
            Ok(json!({ "pasted": true }))
        }
        "toggle_pin" => {
            let p: IdParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(engine.toggle_pin(&p.id)?)?)
        }
        "toggle_favorite" => {
            let p: IdParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(engine.toggle_favorite(&p.id)?)?)
        }
        "update_note" => {
            let p: UpdateNoteParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(engine.update_note(&p.id, p.note)?)?)
        }
        "assign_group" => {
            let p: AssignGroupParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(
                engine.assign_group(&p.id, p.group_id)?,
            )?)
        }
        "delete_item" => {
            let p: IdParam = serde_json::from_str(params_raw)?;
            Ok(json!({ "deleted": engine.delete_item(&p.id)? }))
        }
        "clear_history" => Ok(json!({ "deleted_count": engine.clear_history()? })),
        "list_groups" => Ok(serde_json::to_value(engine.list_groups()?)?),
        "create_group" => {
            let p: CreateGroupParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(engine.create_group(p.name, p.color)?)?)
        }
        "delete_group" => {
            let p: IdParam = serde_json::from_str(params_raw)?;
            Ok(json!({ "deleted": engine.delete_group(&p.id)? }))
        }
        "list_actions" => {
            let p: IdParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(engine.list_actions(&p.id)?)?)
        }
        "run_action" => {
            let p: RunActionParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(engine.run_action(
                &p.item_id,
                &p.action_id,
                p.copy_result,
            )?)?)
        }
        "get_settings" => Ok(serde_json::to_value(engine.get_settings())?),
        "update_settings" => {
            let s: Settings = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(engine.update_settings(s)?)?)
        }
        "export_backup" => {
            let p: BackupParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(
                engine.export_backup(p.path, &p.password)?,
            )?)
        }
        "import_backup" => {
            let p: BackupParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(
                engine.import_backup(p.path, &p.password)?,
            )?)
        }
        "sync_with_directory" => {
            let p: SyncDirParam = serde_json::from_str(params_raw)?;
            Ok(serde_json::to_value(
                engine.sync_with_directory(p.sync_dir, &p.passphrase)?,
            )?)
        }
        "run_cas_gc" => {
            let (removed_count, freed_bytes) = engine.run_cas_gc()?;
            Ok(json!({ "removed_count": removed_count, "freed_bytes": freed_bytes }))
        }
        "storage_stats" => Ok(serde_json::to_value(engine.storage_stats()?)?),
        other => Err(CoreError::InvalidInput(format!(
            "unknown C ABI method: {other}"
        ))),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::tempdir;

    #[test]
    fn c_abi_roundtrip_ingest_search_and_event_poll() {
        let dir = tempdir().unwrap();
        let dir_c = CString::new(dir.path().to_str().unwrap()).unwrap();
        unsafe {
            let ctx = ecopaste_engine_new(dir_c.as_ptr());
            assert!(!ctx.is_null());

            let m_ingest = CString::new("ingest_text").unwrap();
            let p_ingest =
                CString::new(r#"{"text":"你好剪贴板","source_app_name":"Notes"}"#).unwrap();
            let resp_ptr = ecopaste_engine_invoke(ctx, m_ingest.as_ptr(), p_ingest.as_ptr());
            let resp = CStr::from_ptr(resp_ptr).to_str().unwrap().to_string();
            ecopaste_string_free(resp_ptr);
            assert!(resp.contains(r#""ok":true"#));

            let ev_ptr = ecopaste_engine_poll_event(ctx, 200);
            assert!(!ev_ptr.is_null());
            let ev = CStr::from_ptr(ev_ptr).to_str().unwrap().to_string();
            ecopaste_string_free(ev_ptr);
            assert!(ev.contains("item_captured"));

            let m_search = CString::new("search").unwrap();
            let p_search = CString::new(r#"{"keyword":"nhjtb","only_favorited":false,"only_pinned":false,"limit":20,"offset":0}"#).unwrap();
            let s_ptr = ecopaste_engine_invoke(ctx, m_search.as_ptr(), p_search.as_ptr());
            let s_resp = CStr::from_ptr(s_ptr).to_str().unwrap().to_string();
            ecopaste_string_free(s_ptr);
            assert!(s_resp.contains(r#""total":1"#));

            ecopaste_engine_free(ctx);
        }
    }
}
