// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package database

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

// One writer serializes changes. A dedicated WAL reader keeps expensive
// short-keyword searches off the capture/restore connection.
type DB struct {
	sql, search *sql.DB
}

// schemaVersion is the 2.0.0 baseline. Pre-2.0.0 databases are rejected
// instead of migrated; the initial schema is created complete.
const schemaVersion = 2

// Open opens the clipboard database, initializing a new database when empty.
func Open(path string) (*DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create database dir: %w", err)
	}
	dsn := databaseURI(path) +
		"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	d := &DB{sql: db}
	if err := d.ensureSchema(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec("PRAGMA journal_mode = WAL"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable database WAL: %w", err)
	}
	d.search, err = sql.Open("sqlite", databaseURI(path)+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("open history reader: %w", err)
	}
	d.search.SetMaxOpenConns(1)
	return d, nil
}

// OpenSnapshot opens an existing backup database without changing its schema or contents.
func OpenSnapshot(ctx context.Context, path string) (*DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", databaseURI(path)+"?mode=ro&immutable=1&_pragma=trusted_schema(0)")
	if err != nil {
		return nil, fmt.Errorf("open database snapshot: %w", err)
	}
	db.SetMaxOpenConns(1)
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		db.Close()
		return nil, fmt.Errorf("read database snapshot schema version: %w", err)
	}
	if version != schemaVersion {
		db.Close()
		return nil, fmt.Errorf("unsupported database schema version: %d", version)
	}
	if err := validateSnapshot(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{sql: db, search: db}, nil
}

func databaseURI(path string) string {
	path = filepath.ToSlash(path)
	if len(path) > 1 && path[1] == ':' {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// Close flushes and closes the database.
func (d *DB) Close() error {
	if d.search == d.sql {
		return d.sql.Close()
	}
	return errors.Join(d.search.Close(), d.sql.Close())
}

// queryStringSet reads one text column into a set, collapsing duplicates.
func (d *DB) queryStringSet(ctx context.Context, query string, args ...any) (map[string]struct{}, error) {
	rows, err := d.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	values := map[string]struct{}{}
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values[value] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func (d *DB) ensureSchema(ctx context.Context) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin database initialization: %w", err)
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read database schema version: %w", err)
	}
	if version != 0 && version != schemaVersion {
		return fmt.Errorf("unsupported database schema version: %d", version)
	}
	if version == 0 {
		var hasSchema bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema)").Scan(&hasSchema); err != nil {
			return fmt.Errorf("inspect database schema: %w", err)
		}
		if hasSchema {
			return fmt.Errorf("database schema has no version")
		}
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return fmt.Errorf("create database schema: %w", err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
			return fmt.Errorf("set database schema version: %w", err)
		}
	} else {
		// Earlier v2 files have the same rows and constraints but no cleanup
		// index. Install it in place without replacing the file or its FTS data.
		if _, err := tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_history_cleanup
			ON clipboard_items (is_pinned, is_favorite, created_at)
			WHERE is_pinned = 0 AND is_favorite = 0`); err != nil {
			return fmt.Errorf("index history for cleanup: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit database schema: %w", err)
	}
	return nil
}

// Fixed-width UTC timestamps keep SQLite's text ordering chronological.
const timestampLayout = "2006-01-02T15:04:05.000000000Z"

func formatTime(value time.Time) string { return value.UTC().Format(timestampLayout) }

func now() string { return formatTime(time.Now()) }

func parseTime(value string) time.Time {
	parsed, _ := time.Parse(timestampLayout, value)
	return parsed
}
