// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
)

type appWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// EnsureApp registers or refreshes a source application. A nil icon keeps
// any icon already stored for the application.
func (d *DB) EnsureApp(ctx context.Context, id, name string, iconFile *string) error {
	return ensureApp(ctx, d.sql, id, name, iconFile)
}

func ensureApp(ctx context.Context, db appWriter, id, name string, iconFile *string) error {
	if id == "" {
		return nil
	}
	const query = `INSERT INTO clipboard_apps (id, name, icon_file, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			icon_file = COALESCE(excluded.icon_file, clipboard_apps.icon_file),
			updated_at = excluded.updated_at
		WHERE clipboard_apps.name <> excluded.name
			OR (excluded.icon_file IS NOT NULL AND clipboard_apps.icon_file IS NOT excluded.icon_file)`
	timestamp := now()
	if _, err := db.ExecContext(ctx, query, id, name, iconFile, timestamp, timestamp); err != nil {
		return fmt.Errorf("register source app: %w", err)
	}
	return nil
}

// Source icons are base64 PNGs. Fetch each only once per page, even if all
// clips came from the same app. Never read executable paths from the disk.
func loadApps(ctx context.Context, tx *sql.Tx, items []Item) error {
	type app struct{ name, icon *string }
	apps := make(map[string]app)
	var ids []any
	for _, item := range items {
		if item.SourceAppID != nil {
			id := *item.SourceAppID
			if _, found := apps[id]; !found {
				apps[id] = app{}
				ids = append(ids, id)
			}
		}
	}
	for chunk := range slices.Chunk(ids, 512) {
		query := "SELECT id, name, icon_file FROM clipboard_apps WHERE id IN (?" + strings.Repeat(",?", len(chunk)-1) + ")"
		rows, err := tx.QueryContext(ctx, query, chunk...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			var info app
			if err := rows.Scan(&id, &info.name, &info.icon); err != nil {
				rows.Close()
				return err
			}
			apps[id] = info
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	for i := range items {
		if id := items[i].SourceAppID; id != nil {
			info := apps[*id]
			items[i].SourceAppName, items[i].SourceAppIcon = info.name, info.icon
		}
	}
	return nil
}
