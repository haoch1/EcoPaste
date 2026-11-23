use std::collections::HashSet;
use std::path::{Path, PathBuf};
use std::time::Duration;

use ecopaste_core_model::{
    new_id, now_ms, BlobRef, ClipboardGroup, ClipboardItem, ClipboardItemSummary, ContentKind,
    CoreError, CoreResult, HlcTimestamp, SearchPage, SearchQuery, Settings, SourceApp,
    StorageStats,
};
use ecopaste_core_search::{analyze_item, build_fts_query, SearchEngine};
use parking_lot::Mutex;
use rusqlite::types::Value;
use rusqlite::{params, Connection, OptionalExtension, Row};

use crate::CasStore;

const SCHEMA_SQL: &str = r#"
CREATE TABLE IF NOT EXISTS clipboard_groups (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    color           TEXT,
    sort_order      INTEGER NOT NULL DEFAULT 0,
    created_at_ms   INTEGER NOT NULL,
    updated_at_ms   INTEGER NOT NULL,
    deleted_at_ms   INTEGER,
    hlc_physical_ms INTEGER NOT NULL,
    hlc_logical     INTEGER NOT NULL,
    hlc_node_id     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS clipboard_items (
    id               TEXT PRIMARY KEY,
    kind             TEXT NOT NULL,
    preview_text     TEXT NOT NULL,
    plain_text       TEXT,
    html_blob_json   TEXT,
    rtf_blob_json    TEXT,
    image_blob_json  TEXT,
    thumb_blob_json  TEXT,
    file_paths_json  TEXT NOT NULL DEFAULT '[]',
    content_hash     TEXT NOT NULL,
    source_app_id    TEXT,
    source_app_name  TEXT,
    source_app_path  TEXT,
    note             TEXT,
    ocr_text         TEXT,
    pinned           INTEGER NOT NULL DEFAULT 0,
    favorited        INTEGER NOT NULL DEFAULT 0,
    group_id         TEXT,
    char_count       INTEGER NOT NULL DEFAULT 0,
    byte_size        INTEGER NOT NULL DEFAULT 0,
    created_at_ms    INTEGER NOT NULL,
    updated_at_ms    INTEGER NOT NULL,
    deleted_at_ms    INTEGER,
    hlc_physical_ms  INTEGER NOT NULL,
    hlc_logical      INTEGER NOT NULL,
    hlc_node_id      TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_items_active_sort
    ON clipboard_items(deleted_at_ms, pinned DESC, updated_at_ms DESC);

CREATE INDEX IF NOT EXISTS idx_items_active_fav_sort
    ON clipboard_items(favorited, pinned DESC, updated_at_ms DESC)
    WHERE deleted_at_ms IS NULL;

CREATE INDEX IF NOT EXISTS idx_items_content_hash
    ON clipboard_items(content_hash, deleted_at_ms);

CREATE INDEX IF NOT EXISTS idx_items_hlc
    ON clipboard_items(hlc_physical_ms, hlc_logical, hlc_node_id);

CREATE INDEX IF NOT EXISTS idx_items_kind_group
    ON clipboard_items(kind, group_id, deleted_at_ms);

CREATE VIRTUAL TABLE IF NOT EXISTS clipboard_items_fts USING fts5(
    item_id UNINDEXED,
    content_tokens,
    pinyin_tokens,
    meta_tokens,
    tokenize = 'unicode61'
);

CREATE TABLE IF NOT EXISTS app_kv (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
"#;

/// Local-first SQLite repository with WAL concurrency, HLC conflict resolution,
/// and transactionally synchronized multilingual FTS5 search index.
pub struct SqliteStore {
    conn: Mutex<Connection>,
    db_path: Option<PathBuf>,
}

impl SqliteStore {
    pub fn open(path: impl AsRef<Path>) -> CoreResult<Self> {
        let path = path.as_ref().to_path_buf();
        if let Some(parent) = path.parent() {
            std::fs::create_dir_all(parent)?;
        }
        let conn = Connection::open(&path).map_err(map_sql_err)?;
        configure_connection(&conn)?;
        conn.execute_batch(SCHEMA_SQL).map_err(map_sql_err)?;
        Ok(Self {
            conn: Mutex::new(conn),
            db_path: Some(path),
        })
    }

    pub fn open_in_memory() -> CoreResult<Self> {
        let conn = Connection::open_in_memory().map_err(map_sql_err)?;
        configure_connection(&conn)?;
        conn.execute_batch(SCHEMA_SQL).map_err(map_sql_err)?;
        Ok(Self {
            conn: Mutex::new(conn),
            db_path: None,
        })
    }

    pub fn get_or_create_device_id(&self) -> CoreResult<String> {
        let conn = self.conn.lock();
        if let Some(existing) = get_kv(&conn, "device_id")? {
            return Ok(existing);
        }
        let generated = new_id();
        set_kv(&conn, "device_id", &generated)?;
        Ok(generated)
    }

    pub fn load_settings(&self) -> CoreResult<Settings> {
        let conn = self.conn.lock();
        match get_kv(&conn, "settings")? {
            Some(json) => Ok(serde_json::from_str(&json)?),
            None => Ok(Settings::default()),
        }
    }

    pub fn save_settings(&self, settings: &Settings) -> CoreResult<()> {
        let conn = self.conn.lock();
        let json = serde_json::to_string(settings)?;
        set_kv(&conn, "settings", &json)
    }

    pub fn get_kv_value(&self, key: &str) -> CoreResult<Option<String>> {
        let conn = self.conn.lock();
        get_kv(&conn, key)
    }

    pub fn set_kv_value(&self, key: &str, value: &str) -> CoreResult<()> {
        let conn = self.conn.lock();
        set_kv(&conn, key, value)
    }

    /// Insert or replace an item and atomically refresh its FTS5 search document.
    pub fn upsert_item(&self, item: &ClipboardItem) -> CoreResult<()> {
        let mut conn = self.conn.lock();
        let tx = conn.transaction().map_err(map_sql_err)?;
        upsert_item_tx(&tx, item)?;
        tx.commit().map_err(map_sql_err)?;
        Ok(())
    }

    /// Apply a change to the current active item and reindex it in the same transaction.
    /// Return `false` from the callback to skip writing a stale or inapplicable change.
    pub fn update_active_item(
        &self,
        id: &str,
        update: impl FnOnce(&mut ClipboardItem) -> bool,
    ) -> CoreResult<Option<ClipboardItem>> {
        let mut conn = self.conn.lock();
        let tx = conn.transaction().map_err(map_sql_err)?;
        let item = tx
            .query_row(
                "SELECT * FROM clipboard_items WHERE id = ?1 AND deleted_at_ms IS NULL",
                params![id],
                row_to_item,
            )
            .optional()
            .map_err(map_sql_err)?;
        let Some(mut item) = item else {
            return Ok(None);
        };
        if !update(&mut item) {
            return Ok(None);
        }
        upsert_item_tx(&tx, &item)?;
        tx.commit().map_err(map_sql_err)?;
        Ok(Some(item))
    }

    /// Apply an item update using deterministic Hybrid Logical Clock LWW semantics.
    /// Returns `true` if the incoming version won and was persisted.
    pub fn upsert_item_lww(&self, incoming: &ClipboardItem) -> CoreResult<bool> {
        let mut conn = self.conn.lock();
        let tx = conn.transaction().map_err(map_sql_err)?;

        let existing_hlc: Option<HlcTimestamp> = tx
            .query_row(
                "SELECT hlc_physical_ms, hlc_logical, hlc_node_id FROM clipboard_items WHERE id = ?1",
                params![incoming.id],
                |row| {
                    Ok(HlcTimestamp {
                        physical_ms: row.get(0)?,
                        logical: row.get::<_, i64>(1)? as u32,
                        node_id: row.get(2)?,
                    })
                },
            )
            .optional()
            .map_err(map_sql_err)?;

        if let Some(current) = existing_hlc {
            if incoming.hlc <= current {
                return Ok(false);
            }
        }

        upsert_item_tx(&tx, incoming)?;
        tx.commit().map_err(map_sql_err)?;
        Ok(true)
    }

    pub fn get_item(&self, id: &str) -> CoreResult<Option<ClipboardItem>> {
        let conn = self.conn.lock();
        conn.query_row(
            "SELECT * FROM clipboard_items WHERE id = ?1",
            params![id],
            row_to_item,
        )
        .optional()
        .map_err(map_sql_err)
    }

    pub fn find_active_by_content_hash(&self, hash: &str) -> CoreResult<Option<ClipboardItem>> {
        let conn = self.conn.lock();
        conn.query_row(
            "SELECT * FROM clipboard_items WHERE content_hash = ?1 AND deleted_at_ms IS NULL ORDER BY updated_at_ms DESC LIMIT 1",
            params![hash],
            row_to_item,
        )
        .optional()
        .map_err(map_sql_err)
    }

    /// List all active (non-deleted) items for backup export or full sync snapshots.
    pub fn list_all_active_items(&self) -> CoreResult<Vec<ClipboardItem>> {
        let conn = self.conn.lock();
        let mut stmt = conn
            .prepare(
                "SELECT * FROM clipboard_items WHERE deleted_at_ms IS NULL ORDER BY pinned DESC, updated_at_ms DESC",
            )
            .map_err(map_sql_err)?;
        let rows = stmt
            .query_map([], row_to_item)
            .map_err(map_sql_err)?
            .collect::<Result<Vec<_>, _>>()
            .map_err(map_sql_err)?;
        Ok(rows)
    }

    /// List all records (including tombstones) whose HLC is strictly greater than `since`.
    pub fn list_items_changed_since(
        &self,
        since: Option<&HlcTimestamp>,
        limit: u32,
    ) -> CoreResult<Vec<ClipboardItem>> {
        let conn = self.conn.lock();
        let limit = limit.clamp(1, 1_000) as i64;
        if let Some(cursor) = since {
            let mut stmt = conn
                .prepare(
                    "SELECT * FROM clipboard_items
                     WHERE (hlc_physical_ms > ?1)
                        OR (hlc_physical_ms = ?1 AND hlc_logical > ?2)
                        OR (hlc_physical_ms = ?1 AND hlc_logical = ?2 AND hlc_node_id > ?3)
                     ORDER BY hlc_physical_ms ASC, hlc_logical ASC, hlc_node_id ASC
                     LIMIT ?4",
                )
                .map_err(map_sql_err)?;
            let rows = stmt
                .query_map(
                    params![
                        cursor.physical_ms,
                        cursor.logical as i64,
                        cursor.node_id,
                        limit
                    ],
                    row_to_item,
                )
                .map_err(map_sql_err)?
                .collect::<Result<Vec<_>, _>>()
                .map_err(map_sql_err)?;
            Ok(rows)
        } else {
            let mut stmt = conn
                .prepare(
                    "SELECT * FROM clipboard_items
                     ORDER BY hlc_physical_ms ASC, hlc_logical ASC, hlc_node_id ASC
                     LIMIT ?1",
                )
                .map_err(map_sql_err)?;
            let rows = stmt
                .query_map(params![limit], row_to_item)
                .map_err(map_sql_err)?
                .collect::<Result<Vec<_>, _>>()
                .map_err(map_sql_err)?;
            Ok(rows)
        }
    }

    /// Soft-delete an item with an HLC timestamp (preserving a tombstone for multi-device sync).
    pub fn soft_delete_item(&self, id: &str, hlc: &HlcTimestamp) -> CoreResult<bool> {
        let mut conn = self.conn.lock();
        let tx = conn.transaction().map_err(map_sql_err)?;
        let deleted = tombstone_item_tx(&tx, id, now_ms(), hlc)?;
        tx.commit().map_err(map_sql_err)?;
        Ok(deleted)
    }

    /// Clear all unpinned and unfavorited items.
    pub fn clear_unpinned_items(&self, hlc_gen: impl Fn() -> HlcTimestamp) -> CoreResult<u64> {
        let mut conn = self.conn.lock();
        let tx = conn.transaction().map_err(map_sql_err)?;
        let ids: Vec<String> = {
            let mut stmt = tx
                .prepare(
                    "SELECT id FROM clipboard_items
                     WHERE deleted_at_ms IS NULL AND pinned = 0 AND favorited = 0",
                )
                .map_err(map_sql_err)?;
            let collected = stmt
                .query_map([], |r| r.get::<_, String>(0))
                .map_err(map_sql_err)?
                .collect::<Result<Vec<_>, _>>()
                .map_err(map_sql_err)?;
            collected
        };
        let ts = now_ms();
        for id in &ids {
            tombstone_item_tx(&tx, id, ts, &hlc_gen())?;
        }
        tx.commit().map_err(map_sql_err)?;
        Ok(ids.len() as u64)
    }

    /// Enforce retention limits (max item count and max age in days) while protecting
    /// pinned and favorited items.
    pub fn apply_retention_policy(
        &self,
        max_items: u32,
        max_age_days: u32,
        hlc_gen: impl Fn() -> HlcTimestamp,
    ) -> CoreResult<u64> {
        let mut conn = self.conn.lock();
        let tx = conn.transaction().map_err(map_sql_err)?;
        let now = now_ms();
        let mut stale_ids: HashSet<String> = HashSet::new();

        if max_age_days > 0 {
            let cutoff = now - (max_age_days as i64) * 86_400_000;
            let mut stmt = tx
                .prepare(
                    "SELECT id FROM clipboard_items
                     WHERE deleted_at_ms IS NULL AND pinned = 0 AND favorited = 0
                       AND updated_at_ms < ?1",
                )
                .map_err(map_sql_err)?;
            let rows = stmt
                .query_map(params![cutoff], |r| r.get::<_, String>(0))
                .map_err(map_sql_err)?;
            for id in rows {
                stale_ids.insert(id.map_err(map_sql_err)?);
            }
        }

        if max_items > 0 {
            let mut stmt = tx
                .prepare(
                    "SELECT id FROM clipboard_items
                     WHERE deleted_at_ms IS NULL AND pinned = 0 AND favorited = 0
                     ORDER BY updated_at_ms DESC
                     LIMIT -1 OFFSET ?1",
                )
                .map_err(map_sql_err)?;
            let rows = stmt
                .query_map(params![max_items as i64], |r| r.get::<_, String>(0))
                .map_err(map_sql_err)?;
            for id in rows {
                stale_ids.insert(id.map_err(map_sql_err)?);
            }
        }

        for id in &stale_ids {
            tombstone_item_tx(&tx, id, now, &hlc_gen())?;
        }

        tx.commit().map_err(map_sql_err)?;
        Ok(stale_ids.len() as u64)
    }

    /// Collect all CAS blob hashes currently referenced by non-deleted items.
    pub fn all_referenced_blob_hashes(&self) -> CoreResult<HashSet<String>> {
        let conn = self.conn.lock();
        let mut stmt = conn
            .prepare(
                "SELECT html_blob_json, rtf_blob_json, image_blob_json, thumb_blob_json
                 FROM clipboard_items
                 WHERE deleted_at_ms IS NULL",
            )
            .map_err(map_sql_err)?;
        let mut hashes = HashSet::new();
        let rows = stmt
            .query_map([], |row| {
                Ok([
                    row.get::<_, Option<String>>(0)?,
                    row.get::<_, Option<String>>(1)?,
                    row.get::<_, Option<String>>(2)?,
                    row.get::<_, Option<String>>(3)?,
                ])
            })
            .map_err(map_sql_err)?;

        for row in rows {
            let cols = row.map_err(map_sql_err)?;
            for col in cols.into_iter().flatten() {
                if let Ok(blob) = serde_json::from_str::<BlobRef>(&col) {
                    hashes.insert(blob.hash);
                }
            }
        }
        Ok(hashes)
    }

    pub fn upsert_group(&self, group: &ClipboardGroup) -> CoreResult<()> {
        let conn = self.conn.lock();
        conn.execute(
            "INSERT OR REPLACE INTO clipboard_groups (
                id, name, color, sort_order, created_at_ms, updated_at_ms,
                deleted_at_ms, hlc_physical_ms, hlc_logical, hlc_node_id
             ) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10)",
            params![
                group.id,
                group.name,
                group.color,
                group.sort_order,
                group.created_at_ms,
                group.updated_at_ms,
                group.deleted_at_ms,
                group.hlc.physical_ms,
                group.hlc.logical as i64,
                group.hlc.node_id,
            ],
        )
        .map_err(map_sql_err)?;
        Ok(())
    }

    pub fn list_groups(&self) -> CoreResult<Vec<ClipboardGroup>> {
        let conn = self.conn.lock();
        let mut stmt = conn
            .prepare(
                "SELECT id, name, color, sort_order, created_at_ms, updated_at_ms,
                        deleted_at_ms, hlc_physical_ms, hlc_logical, hlc_node_id
                 FROM clipboard_groups
                 WHERE deleted_at_ms IS NULL
                 ORDER BY sort_order ASC, created_at_ms ASC",
            )
            .map_err(map_sql_err)?;
        let rows = stmt
            .query_map([], |row| {
                Ok(ClipboardGroup {
                    id: row.get(0)?,
                    name: row.get(1)?,
                    color: row.get(2)?,
                    sort_order: row.get(3)?,
                    created_at_ms: row.get(4)?,
                    updated_at_ms: row.get(5)?,
                    deleted_at_ms: row.get(6)?,
                    hlc: HlcTimestamp {
                        physical_ms: row.get(7)?,
                        logical: row.get::<_, i64>(8)? as u32,
                        node_id: row.get(9)?,
                    },
                })
            })
            .map_err(map_sql_err)?
            .collect::<Result<Vec<_>, _>>()
            .map_err(map_sql_err)?;
        Ok(rows)
    }

    pub fn soft_delete_group(&self, id: &str, hlc: &HlcTimestamp) -> CoreResult<bool> {
        let mut conn = self.conn.lock();
        let tx = conn.transaction().map_err(map_sql_err)?;
        let ts = now_ms();
        let affected = tx
            .execute(
                "UPDATE clipboard_groups
                 SET deleted_at_ms = ?1, updated_at_ms = ?1,
                     hlc_physical_ms = ?2, hlc_logical = ?3, hlc_node_id = ?4
                 WHERE id = ?5 AND deleted_at_ms IS NULL",
                params![ts, hlc.physical_ms, hlc.logical as i64, hlc.node_id, id],
            )
            .map_err(map_sql_err)?;
        // Unassign items from deleted group.
        tx.execute(
            "UPDATE clipboard_items SET group_id = NULL WHERE group_id = ?1",
            params![id],
        )
        .map_err(map_sql_err)?;
        tx.commit().map_err(map_sql_err)?;
        Ok(affected > 0)
    }

    pub fn stats(&self, cas: &CasStore) -> CoreResult<StorageStats> {
        let conn = self.conn.lock();
        let (active, pinned, favorited): (i64, i64, i64) = conn
            .query_row(
                "SELECT
                    COUNT(*),
                    COALESCE(SUM(CASE WHEN pinned = 1 THEN 1 ELSE 0 END), 0),
                    COALESCE(SUM(CASE WHEN favorited = 1 THEN 1 ELSE 0 END), 0)
                 FROM clipboard_items
                 WHERE deleted_at_ms IS NULL",
                [],
                |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?)),
            )
            .map_err(map_sql_err)?;
        drop(conn);

        let db_size_bytes = self
            .db_path
            .as_ref()
            .and_then(|p| std::fs::metadata(p).ok())
            .map(|m| m.len())
            .unwrap_or(0);
        let cas_stats = cas.stats()?;

        Ok(StorageStats {
            active_item_count: active as u64,
            pinned_item_count: pinned as u64,
            favorited_item_count: favorited as u64,
            db_size_bytes,
            cas_blob_count: cas_stats.blob_count,
            cas_size_bytes: cas_stats.total_bytes,
        })
    }

    pub fn query_items(&self, query: &SearchQuery) -> CoreResult<SearchPage> {
        let conn = self.conn.lock();
        let mut where_parts = vec!["i.deleted_at_ms IS NULL".to_string()];
        let mut values: Vec<Value> = Vec::new();
        let mut join_fts = false;

        if let Some(keyword) = query.keyword.as_deref() {
            if let Some(fts_expr) = build_fts_query(keyword) {
                join_fts = true;
                values.push(Value::Text(fts_expr));
                where_parts.push(format!("clipboard_items_fts MATCH ?{}", values.len()));
            }
        }

        if let Some(kind) = query.kind {
            values.push(Value::Text(kind.as_str().to_string()));
            where_parts.push(format!("i.kind = ?{}", values.len()));
        }

        if query.text_group {
            where_parts.push("i.kind IN ('text', 'html', 'rtf', 'link', 'color')".to_string());
        }

        if let Some(group_id) = query.group_id.as_deref() {
            values.push(Value::Text(group_id.to_string()));
            where_parts.push(format!("i.group_id = ?{}", values.len()));
        }

        if let Some(app_id) = query.source_app_id.as_deref() {
            values.push(Value::Text(app_id.to_string()));
            where_parts.push(format!("i.source_app_id = ?{}", values.len()));
        }

        if query.only_favorited {
            where_parts.push("i.favorited = 1".to_string());
        }

        if query.only_pinned {
            where_parts.push("i.pinned = 1".to_string());
        }

        let from_clause = if join_fts {
            "FROM clipboard_items i INNER JOIN clipboard_items_fts ON clipboard_items_fts.item_id = i.id"
        } else {
            "FROM clipboard_items i"
        };
        let where_clause = where_parts.join(" AND ");

        let count_sql = format!("SELECT COUNT(*) {from_clause} WHERE {where_clause}");
        let total: i64 = conn
            .query_row(&count_sql, rusqlite::params_from_iter(&values), |r| {
                r.get(0)
            })
            .map_err(map_sql_err)?;

        let limit = query.normalized_limit() as i64;
        let offset = query.offset as i64;
        values.push(Value::Integer(limit));
        let limit_idx = values.len();
        values.push(Value::Integer(offset));
        let offset_idx = values.len();

        let order_clause = if join_fts {
            "ORDER BY i.pinned DESC, bm25(clipboard_items_fts), i.updated_at_ms DESC, i.id DESC"
        } else {
            "ORDER BY i.pinned DESC, i.updated_at_ms DESC, i.id DESC"
        };

        let select_sql = format!(
            "SELECT i.id, i.kind, i.preview_text, i.thumb_blob_json, i.image_blob_json,
                    i.file_paths_json, i.source_app_name, i.source_app_id, i.note,
                    i.pinned, i.favorited, i.group_id, i.char_count, i.byte_size,
                    i.created_at_ms, i.updated_at_ms, i.source_app_path
             {from_clause}
             WHERE {where_clause}
             {order_clause}
             LIMIT ?{limit_idx} OFFSET ?{offset_idx}"
        );

        let mut stmt = conn
            .prepare_cached(&select_sql)
            .map_err(map_sql_err)?;
        let items = stmt
            .query_map(rusqlite::params_from_iter(&values), row_to_summary)
            .map_err(map_sql_err)?
            .collect::<Result<Vec<_>, _>>()
            .map_err(map_sql_err)?;

        let total = total as u64;
        let has_more = (query.offset as u64 + items.len() as u64) < total;
        Ok(SearchPage {
            items,
            total,
            has_more,
        })
    }
}

impl SearchEngine for SqliteStore {
    fn search(&self, query: &SearchQuery) -> CoreResult<SearchPage> {
        self.query_items(query)
    }
}

fn configure_connection(conn: &Connection) -> CoreResult<()> {
    conn.busy_timeout(Duration::from_secs(5))
        .map_err(map_sql_err)?;
    conn.pragma_update(None, "journal_mode", "WAL")
        .map_err(map_sql_err)?;
    conn.pragma_update(None, "synchronous", "NORMAL")
        .map_err(map_sql_err)?;
    conn.pragma_update(None, "foreign_keys", "ON")
        .map_err(map_sql_err)?;
    conn.pragma_update(None, "temp_store", "MEMORY")
        .map_err(map_sql_err)?;
    conn.pragma_update(None, "cache_size", -8_000)
        .map_err(map_sql_err)?;
    Ok(())
}

fn tombstone_item_tx(
    tx: &rusqlite::Transaction<'_>,
    id: &str,
    deleted_at_ms: i64,
    hlc: &HlcTimestamp,
) -> CoreResult<bool> {
    let affected = tx
        .execute(
            "UPDATE clipboard_items
             SET deleted_at_ms = ?1, updated_at_ms = ?1,
                 hlc_physical_ms = ?2, hlc_logical = ?3, hlc_node_id = ?4
             WHERE id = ?5 AND deleted_at_ms IS NULL",
            params![
                deleted_at_ms,
                hlc.physical_ms,
                i64::from(hlc.logical),
                hlc.node_id,
                id
            ],
        )
        .map_err(map_sql_err)?;
    tx.execute(
        "DELETE FROM clipboard_items_fts WHERE item_id = ?1",
        params![id],
    )
    .map_err(map_sql_err)?;
    Ok(affected > 0)
}

fn upsert_item_tx(tx: &rusqlite::Transaction<'_>, item: &ClipboardItem) -> CoreResult<()> {
    let html_json = serialize_opt(&item.html_blob)?;
    let rtf_json = serialize_opt(&item.rtf_blob)?;
    let image_json = serialize_opt(&item.image_blob)?;
    let thumb_json = serialize_opt(&item.thumbnail_blob)?;
    let files_json = serde_json::to_string(&item.file_paths)?;

    let (app_id, app_name, app_path) = match &item.source_app {
        Some(a) => (
            Some(a.app_id.as_str()),
            Some(a.name.as_str()),
            a.process_path.as_deref(),
        ),
        None => (None, None, None),
    };

    tx.execute(
        "INSERT OR REPLACE INTO clipboard_items (
            id, kind, preview_text, plain_text,
            html_blob_json, rtf_blob_json, image_blob_json, thumb_blob_json,
            file_paths_json, content_hash,
            source_app_id, source_app_name, source_app_path,
            note, ocr_text, pinned, favorited, group_id,
            char_count, byte_size, created_at_ms, updated_at_ms, deleted_at_ms,
            hlc_physical_ms, hlc_logical, hlc_node_id
         ) VALUES (
            ?1, ?2, ?3, ?4,
            ?5, ?6, ?7, ?8,
            ?9, ?10,
            ?11, ?12, ?13,
            ?14, ?15, ?16, ?17, ?18,
            ?19, ?20, ?21, ?22, ?23,
            ?24, ?25, ?26
         )",
        params![
            item.id,
            item.kind.as_str(),
            item.preview_text,
            item.plain_text,
            html_json,
            rtf_json,
            image_json,
            thumb_json,
            files_json,
            item.content_hash,
            app_id,
            app_name,
            app_path,
            item.note,
            item.ocr_text,
            i32::from(item.pinned),
            i32::from(item.favorited),
            item.group_id,
            item.char_count as i64,
            item.byte_size as i64,
            item.created_at_ms,
            item.updated_at_ms,
            item.deleted_at_ms,
            item.hlc.physical_ms,
            item.hlc.logical as i64,
            item.hlc.node_id,
        ],
    )
    .map_err(map_sql_err)?;

    tx.execute(
        "DELETE FROM clipboard_items_fts WHERE item_id = ?1",
        params![item.id],
    )
    .map_err(map_sql_err)?;

    if item.deleted_at_ms.is_none() {
        let doc = analyze_item(item);
        tx.execute(
            "INSERT INTO clipboard_items_fts (item_id, content_tokens, pinyin_tokens, meta_tokens)
             VALUES (?1, ?2, ?3, ?4)",
            params![
                item.id,
                doc.content_tokens,
                doc.pinyin_tokens,
                doc.meta_tokens
            ],
        )
        .map_err(map_sql_err)?;
    }

    Ok(())
}

fn row_to_item(row: &Row<'_>) -> rusqlite::Result<ClipboardItem> {
    let kind_str: String = row.get("kind")?;
    let kind = ContentKind::parse(&kind_str).unwrap_or(ContentKind::Text);
    let html_blob = parse_opt_json(row.get::<_, Option<String>>("html_blob_json")?);
    let rtf_blob = parse_opt_json(row.get::<_, Option<String>>("rtf_blob_json")?);
    let image_blob = parse_opt_json(row.get::<_, Option<String>>("image_blob_json")?);
    let thumbnail_blob = parse_opt_json(row.get::<_, Option<String>>("thumb_blob_json")?);
    let files_raw: String = row.get("file_paths_json")?;
    let file_paths: Vec<String> = serde_json::from_str(&files_raw).unwrap_or_default();

    let source_app = match (
        row.get::<_, Option<String>>("source_app_id")?,
        row.get::<_, Option<String>>("source_app_name")?,
    ) {
        (Some(app_id), Some(name)) => Some(SourceApp {
            app_id,
            name,
            process_path: row.get("source_app_path")?,
        }),
        _ => None,
    };

    Ok(ClipboardItem {
        id: row.get("id")?,
        kind,
        preview_text: row.get("preview_text")?,
        plain_text: row.get("plain_text")?,
        html_blob,
        rtf_blob,
        image_blob,
        thumbnail_blob,
        file_paths,
        content_hash: row.get("content_hash")?,
        source_app,
        note: row.get("note")?,
        ocr_text: row.get("ocr_text")?,
        pinned: row.get::<_, i32>("pinned")? != 0,
        favorited: row.get::<_, i32>("favorited")? != 0,
        group_id: row.get("group_id")?,
        char_count: row.get::<_, i64>("char_count")? as u64,
        byte_size: row.get::<_, i64>("byte_size")? as u64,
        created_at_ms: row.get("created_at_ms")?,
        updated_at_ms: row.get("updated_at_ms")?,
        deleted_at_ms: row.get("deleted_at_ms")?,
        hlc: HlcTimestamp {
            physical_ms: row.get("hlc_physical_ms")?,
            logical: row.get::<_, i64>("hlc_logical")? as u32,
            node_id: row.get("hlc_node_id")?,
        },
    })
}

fn row_to_summary(row: &Row<'_>) -> rusqlite::Result<ClipboardItemSummary> {
    let kind_str: String = row.get(1)?;
    let kind = ContentKind::parse(&kind_str).unwrap_or(ContentKind::Text);
    let thumb_blob: Option<BlobRef> = parse_opt_json(row.get::<_, Option<String>>(3)?);
    let image_blob: Option<BlobRef> = parse_opt_json(row.get::<_, Option<String>>(4)?);
    let files_raw: String = row.get(5)?;
    let file_paths: Vec<String> = serde_json::from_str(&files_raw).unwrap_or_default();

    Ok(ClipboardItemSummary {
        id: row.get(0)?,
        kind,
        preview_text: row.get(2)?,
        thumbnail_hash: thumb_blob.map(|b| b.hash),
        image_hash: image_blob.as_ref().map(|b| b.hash.clone()),
        image_width: image_blob.as_ref().and_then(|b| b.width),
        image_height: image_blob.as_ref().and_then(|b| b.height),
        file_count: file_paths.len() as u32,
        first_file_path: file_paths.into_iter().next(),
        source_app_name: row.get(6)?,
        source_app_id: row.get(7)?,
        source_app_path: row.get(16)?,
        note: row.get(8)?,
        pinned: row.get::<_, i32>(9)? != 0,
        favorited: row.get::<_, i32>(10)? != 0,
        group_id: row.get(11)?,
        char_count: row.get::<_, i64>(12)? as u64,
        byte_size: row.get::<_, i64>(13)? as u64,
        created_at_ms: row.get(14)?,
        updated_at_ms: row.get(15)?,
    })
}

fn get_kv(conn: &Connection, key: &str) -> CoreResult<Option<String>> {
    conn.query_row(
        "SELECT value FROM app_kv WHERE key = ?1",
        params![key],
        |r| r.get(0),
    )
    .optional()
    .map_err(map_sql_err)
}

fn set_kv(conn: &Connection, key: &str, value: &str) -> CoreResult<()> {
    conn.execute(
        "INSERT OR REPLACE INTO app_kv (key, value) VALUES (?1, ?2)",
        params![key, value],
    )
    .map_err(map_sql_err)?;
    Ok(())
}

fn serialize_opt<T: serde::Serialize>(opt: &Option<T>) -> CoreResult<Option<String>> {
    match opt {
        Some(v) => Ok(Some(serde_json::to_string(v)?)),
        None => Ok(None),
    }
}

fn parse_opt_json<T: serde::de::DeserializeOwned>(raw: Option<String>) -> Option<T> {
    raw.and_then(|s| serde_json::from_str(&s).ok())
}

fn map_sql_err(err: rusqlite::Error) -> CoreError {
    CoreError::Storage(err.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;
    use ecopaste_core_model::{blake3_hex, HlcClock};

    fn make_item(text: &str, clock: &HlcClock) -> ClipboardItem {
        let now = now_ms();
        ClipboardItem {
            id: new_id(),
            kind: ContentKind::Text,
            preview_text: text.to_string(),
            plain_text: Some(text.to_string()),
            html_blob: None,
            rtf_blob: None,
            image_blob: None,
            thumbnail_blob: None,
            file_paths: Vec::new(),
            content_hash: blake3_hex(text.as_bytes()),
            source_app: Some(SourceApp {
                app_id: "com.apple.Terminal".to_string(),
                name: "Terminal".to_string(),
                process_path: None,
            }),
            note: None,
            ocr_text: None,
            pinned: false,
            favorited: false,
            group_id: None,
            char_count: text.chars().count() as u64,
            byte_size: text.len() as u64,
            created_at_ms: now,
            updated_at_ms: now,
            deleted_at_ms: None,
            hlc: clock.tick(),
        }
    }

    #[test]
    fn fts5_searches_single_cjk_char_pinyin_and_initials() {
        let store = SqliteStore::open_in_memory().unwrap();
        let clock = HlcClock::new("dev-1");
        let item = make_item("跨平台剪贴板工具 Rust Core", &clock);
        store.upsert_item(&item).unwrap();

        for kw in ["剪", "剪贴", "jiantieban", "jtb", "rust", "Terminal"] {
            let page = store
                .query_items(&SearchQuery {
                    keyword: Some(kw.to_string()),
                    ..Default::default()
                })
                .unwrap();
            assert_eq!(page.total, 1, "expected hit for keyword `{kw}`");
        }
    }

    #[test]
    fn hlc_lww_rejects_stale_updates_and_accepts_newer_ones() {
        let store = SqliteStore::open_in_memory().unwrap();
        let clock = HlcClock::new("dev-a");
        let mut item = make_item("initial", &clock);
        item.hlc = HlcTimestamp::new(2_000, 0, "dev-a");
        assert!(store.upsert_item_lww(&item).unwrap());

        let mut stale = item.clone();
        stale.plain_text = Some("stale".to_string());
        stale.hlc = HlcTimestamp::new(1_500, 9, "dev-b");
        assert!(!store.upsert_item_lww(&stale).unwrap());
        assert_eq!(
            store
                .get_item(&item.id)
                .unwrap()
                .unwrap()
                .plain_text
                .as_deref(),
            Some("initial")
        );

        let mut newer = item.clone();
        newer.plain_text = Some("newer".to_string());
        newer.hlc = HlcTimestamp::new(2_000, 1, "dev-b");
        assert!(store.upsert_item_lww(&newer).unwrap());
        assert_eq!(
            store
                .get_item(&item.id)
                .unwrap()
                .unwrap()
                .plain_text
                .as_deref(),
            Some("newer")
        );
    }
}
