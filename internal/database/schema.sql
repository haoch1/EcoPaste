-- Adapted from ayangweb/EcoPaste (Apache-2.0) for Windows.
CREATE TABLE clipboard_groups (
    id          TEXT    PRIMARY KEY,
    name        TEXT    NOT NULL,
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL
);

CREATE TABLE clipboard_apps (
    id          TEXT    PRIMARY KEY,
    name        TEXT    NOT NULL,
    icon_file   TEXT,
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL
);

-- One row per application whose clipboard handling was configured. Origin
-- separates permissions seeded by the app from choices the user made.
CREATE TABLE clipboard_app_permissions (
    app_id     TEXT    PRIMARY KEY,
    mode       TEXT    NOT NULL,
    origin     TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL,
    CHECK (mode IN ('allowed', 'blockCapture', 'blockWake', 'blockCaptureAndWake')),
    CHECK (origin IN ('system', 'user'))
);

CREATE TABLE clipboard_items (
    id            TEXT    PRIMARY KEY,
    kind          TEXT    NOT NULL,
    sub_kind      TEXT,
    group_id      TEXT    REFERENCES clipboard_groups(id) ON DELETE SET NULL,
    source_app_id TEXT    REFERENCES clipboard_apps(id)   ON DELETE SET NULL,
    content       TEXT    NOT NULL,
    content_hash  TEXT    NOT NULL,
    search_text   TEXT,
    summary       TEXT,
    file_types    TEXT,
    size          INTEGER,
    width         INTEGER,
    height        INTEGER,
    use_count     INTEGER NOT NULL DEFAULT 1,
    is_favorite   INTEGER NOT NULL DEFAULT 0,
    is_pinned     INTEGER NOT NULL DEFAULT 0,
    is_sensitive  INTEGER NOT NULL DEFAULT 0,
    note          TEXT,
    created_at    TEXT    NOT NULL,
    updated_at    TEXT    NOT NULL,
    CHECK (kind <> 'files' OR trim(content) <> '')
);

-- SQLite traverses these backwards for newest first, including the implicit rowid tie-breaker.
CREATE INDEX idx_history_order ON clipboard_items (is_pinned, updated_at, created_at);
CREATE INDEX idx_kind_order ON clipboard_items (kind, is_pinned, updated_at, created_at);
CREATE INDEX idx_favorite_order ON clipboard_items (is_pinned, updated_at, created_at) WHERE is_favorite = 1;
-- Supports retention cutoffs and deterministic count limits without a temporary sort.
CREATE INDEX idx_history_cleanup ON clipboard_items (is_pinned, is_favorite, created_at)
    WHERE is_pinned = 0 AND is_favorite = 0;
CREATE INDEX idx_image_refs ON clipboard_items (content) WHERE kind = 'image';
CREATE UNIQUE INDEX idx_clipboard_items_content_hash ON clipboard_items (content_hash);
CREATE INDEX idx_clipboard_items_source_app_id ON clipboard_items (source_app_id);

CREATE TABLE file_type_icons (
    cache_key   TEXT PRIMARY KEY,
    icon_file   TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE VIRTUAL TABLE clipboard_items_fts USING fts5(
    search_text,
    note,
    content='clipboard_items',
    content_rowid='rowid',
    tokenize='trigram'
);

CREATE TRIGGER clipboard_items_ai AFTER INSERT ON clipboard_items BEGIN
    INSERT INTO clipboard_items_fts(rowid, search_text, note)
    VALUES (new.rowid, new.search_text, new.note);
END;

CREATE TRIGGER clipboard_items_ad AFTER DELETE ON clipboard_items BEGIN
    INSERT INTO clipboard_items_fts(clipboard_items_fts, rowid, search_text, note)
    VALUES ('delete', old.rowid, old.search_text, old.note);
END;

CREATE TRIGGER clipboard_items_au AFTER UPDATE OF rowid, search_text, note ON clipboard_items
WHEN old.rowid IS NOT new.rowid
    OR old.search_text IS NOT new.search_text
    OR old.note IS NOT new.note
BEGIN
    INSERT INTO clipboard_items_fts(clipboard_items_fts, rowid, search_text, note)
    VALUES ('delete', old.rowid, old.search_text, old.note);
    INSERT INTO clipboard_items_fts(rowid, search_text, note)
    VALUES (new.rowid, new.search_text, new.note);
END;
