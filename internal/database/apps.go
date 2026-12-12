// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"
)

// App is one source application that appears on clipboard items.
type App struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	IconFile  *string   `json:"iconFile,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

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

// FindApp returns one known source application.
func (d *DB) FindApp(ctx context.Context, id string) (*App, error) {
	const query = `SELECT id, name, icon_file, created_at, updated_at
		FROM clipboard_apps WHERE id = ?`
	var (
		app      App
		iconFile *string
		created  string
		updated  string
	)
	err := d.sql.QueryRowContext(ctx, query, id).
		Scan(&app.ID, &app.Name, &iconFile, &created, &updated)
	if err != nil {
		return nil, err
	}
	app.IconFile = iconFile
	app.CreatedAt = parseTime(created)
	app.UpdatedAt = parseTime(updated)
	return &app, nil
}

// ListApps returns every materialized source application ordered by name.
func (d *DB) ListApps(ctx context.Context) ([]App, error) {
	const query = `SELECT id, name, icon_file, created_at, updated_at
		FROM clipboard_apps ORDER BY name COLLATE NOCASE ASC, id ASC`
	rows, err := d.sql.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list source apps: %w", err)
	}
	defer rows.Close()

	var apps []App
	for rows.Next() {
		var (
			app      App
			iconFile *string
			created  string
			updated  string
		)
		if err := rows.Scan(&app.ID, &app.Name, &iconFile, &created, &updated); err != nil {
			return nil, fmt.Errorf("scan source app: %w", err)
		}
		app.IconFile = iconFile
		app.CreatedAt = parseTime(created)
		app.UpdatedAt = parseTime(updated)
		apps = append(apps, app)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read source apps: %w", err)
	}
	return apps, nil
}

// DeleteUnreferencedApps removes apps that no clipboard item points at and
// returns the ids that were actually deleted.
func (d *DB) DeleteUnreferencedApps(ctx context.Context, ids []string) ([]string, error) {
	var deleted []string
	for _, id := range ids {
		result, err := d.sql.ExecContext(ctx,
			`DELETE FROM clipboard_apps WHERE id = ?
			 AND NOT EXISTS (SELECT 1 FROM clipboard_items WHERE source_app_id = ? LIMIT 1)`,
			id, id)
		if err != nil {
			return deleted, fmt.Errorf("delete unreferenced source app: %w", err)
		}
		if affected, err := result.RowsAffected(); err == nil && affected > 0 {
			deleted = append(deleted, id)
		}
	}
	return deleted, nil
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
