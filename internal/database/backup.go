// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
)

// ItemCounts are the manifest totals of a backup.
type ItemCounts struct {
	Items  int64
	Text   int64
	Images int64
	Files  int64
}

// Snapshot writes a consistent copy of the database to path. SQLite's
// VACUUM INTO includes committed WAL frames and leaves the live database
// untouched.
func (d *DB) Snapshot(ctx context.Context, path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := d.sql.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("create database snapshot: %w", err)
	}
	// Keep source application policy on this machine. Clear its pages in
	// the standalone copy without running any writes on the live database.
	copyDB, err := sql.Open("sqlite", databaseURI(path)+"?mode=rw&_pragma=secure_delete(1)&_pragma=journal_mode(DELETE)")
	if err != nil {
		return err
	}
	defer copyDB.Close()
	if _, err := copyDB.ExecContext(ctx, "DELETE FROM clipboard_app_permissions"); err != nil {
		return fmt.Errorf("remove local permissions from snapshot: %w", err)
	}
	return nil
}

// validateSnapshot runs before reading any user-provided content into Go.
// octet_length checks stored byte counts without decoding large strings.
func validateSnapshot(ctx context.Context, db *sql.DB) error {
	var tables int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_list
		WHERE schema='main' AND type='table'
		AND name IN ('clipboard_items','clipboard_groups','clipboard_apps')`).Scan(&tables); err != nil {
		return fmt.Errorf("inspect snapshot tables: %w", err)
	}
	if tables != 3 {
		return fmt.Errorf("invalid snapshot tables")
	}
	// Allow base64 expansion of binary rich text in JSON. The 128 MiB
	// bound for decoded clipboard data also applies during restoration.
	const invalid = `SELECT
		EXISTS (SELECT 1 FROM clipboard_groups WHERE
			octet_length(id) NOT BETWEEN 1 AND 128 OR octet_length(name) NOT BETWEEN 1 AND 512
			OR octet_length(created_at) > 64 OR octet_length(updated_at) > 64)
		OR EXISTS (SELECT 1 FROM clipboard_apps WHERE
			octet_length(id) NOT BETWEEN 1 AND 1024 OR octet_length(name) > 1024
			OR octet_length(icon_file) > 131072
			OR octet_length(created_at) > 64 OR octet_length(updated_at) > 64)
		OR EXISTS (SELECT 1 FROM clipboard_items WHERE
			octet_length(id) NOT BETWEEN 1 AND 128 OR octet_length(group_id) > 128
			OR octet_length(source_app_id) > 1024 OR octet_length(sub_kind) > 64
			OR kind NOT IN ('text','image','files') OR octet_length(content_hash) <> 64
			OR typeof(content) <> 'text' OR octet_length(content) NOT BETWEEN 1 AND (172 << 20)
			OR octet_length(search_text) > (128 << 20) OR octet_length(summary) > 8192
			OR octet_length(note) > 65536 OR octet_length(file_types) > 8192
			OR octet_length(created_at) > 64 OR octet_length(updated_at) > 64
			OR is_favorite NOT IN (0,1) OR is_pinned NOT IN (0,1) OR is_sensitive NOT IN (0,1)
			OR (kind='image' AND (octet_length(content) <> 68 OR substr(content,65) <> '.png'
				OR substr(content,1,64) GLOB '*[^a-f0-9]*')))`
	var rejected bool
	if err := db.QueryRowContext(ctx, invalid).Scan(&rejected); err != nil {
		return fmt.Errorf("check snapshot rows: %w", err)
	}
	if rejected {
		return fmt.Errorf("invalid or oversized snapshot row")
	}
	return nil
}

// Counts totals the clipboard rows a backup contains.
func (d *DB) Counts(ctx context.Context) (ItemCounts, error) {
	var counts ItemCounts
	row := d.sql.QueryRowContext(ctx, `
		SELECT COUNT(*),
			COALESCE(SUM(kind = 'text'), 0),
			COALESCE(SUM(kind = 'image'), 0),
			COALESCE(SUM(kind = 'files'), 0)
		FROM clipboard_items`)
	if err := row.Scan(&counts.Items, &counts.Text, &counts.Images, &counts.Files); err != nil {
		return counts, fmt.Errorf("count backup items: %w", err)
	}
	return counts, nil
}
