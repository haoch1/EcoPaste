// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package database

import (
	"context"
	"database/sql"
	"fmt"
)

// MergeResult reports how a backup merge changed the current database.
type MergeResult struct {
	Items   int64
	Skipped int64
}

// MergeBackup inserts backup rows that are missing from the current
// database. Existing IDs and (kind, content_hash) pairs keep their current
// metadata.
func (d *DB) MergeBackup(ctx context.Context, backup *DB) (MergeResult, error) {
	var result MergeResult
	if backup == nil || backup.sql == d.sql {
		return result, fmt.Errorf("backup must be a separate database")
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return result, fmt.Errorf("begin backup merge: %w", err)
	}
	defer tx.Rollback()

	if err := mergeGroups(ctx, tx, backup); err != nil {
		return result, err
	}
	if err := mergeApps(ctx, tx, backup); err != nil {
		return result, err
	}
	// Application permissions always remain local to the destination.
	if err := mergeItems(ctx, tx, backup, &result); err != nil {
		return result, err
	}
	if err := tx.Commit(); err != nil {
		return result, fmt.Errorf("commit backup merge: %w", err)
	}
	return result, nil
}

func mergeGroups(ctx context.Context, tx *sql.Tx, backup *DB) error {
	rows, err := backup.sql.QueryContext(ctx, `SELECT id, name, created_at, updated_at FROM clipboard_groups`)
	if err != nil {
		return fmt.Errorf("read backup groups: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, createdAt, updatedAt string
		if err := rows.Scan(&id, &name, &createdAt, &updatedAt); err != nil {
			return fmt.Errorf("scan backup group: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO clipboard_groups
			(id, name, created_at, updated_at) VALUES (?, ?, ?, ?)`, id, name, createdAt, updatedAt); err != nil {
			return fmt.Errorf("merge backup group: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read backup groups: %w", err)
	}
	return nil
}

func mergeApps(ctx context.Context, tx *sql.Tx, backup *DB) error {
	rows, err := backup.sql.QueryContext(ctx, `SELECT id, name, icon_file,
		created_at, updated_at FROM clipboard_apps`)
	if err != nil {
		return fmt.Errorf("read backup apps: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id, name, createdAt, updatedAt string
			iconFile                       sql.NullString
		)
		if err := rows.Scan(&id, &name, &iconFile, &createdAt, &updatedAt); err != nil {
			return fmt.Errorf("scan backup app: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO clipboard_apps
			(id, name, icon_file, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			id, name, iconFile, createdAt, updatedAt); err != nil {
			return fmt.Errorf("merge backup app: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read backup apps: %w", err)
	}
	return nil
}

func mergeItems(ctx context.Context, tx *sql.Tx, backup *DB, result *MergeResult) error {
	rows, err := backup.sql.QueryContext(ctx,
		"SELECT "+itemColumns+" FROM clipboard_items ORDER BY rowid")
	if err != nil {
		return fmt.Errorf("read backup items: %w", err)
	}
	defer rows.Close()
	statement, err := tx.PrepareContext(ctx, insertItemSQL+" ON CONFLICT DO NOTHING")
	if err != nil {
		return fmt.Errorf("prepare backup item merge: %w", err)
	}
	defer statement.Close()
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return fmt.Errorf("scan backup item: %w", err)
		}
		if item.CreatedAt.IsZero() || item.UpdatedAt.IsZero() || item.UseCount <= 0 {
			return fmt.Errorf("invalid backup item metadata")
		}
		inserted, err := statement.ExecContext(ctx, itemArgs(item)...)
		if err != nil {
			return fmt.Errorf("merge backup item: %w", err)
		}
		affected, err := inserted.RowsAffected()
		if err != nil {
			return fmt.Errorf("check merged item: %w", err)
		}
		if affected == 0 {
			result.Skipped++
		} else {
			result.Items++
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read backup items: %w", err)
	}
	return nil
}
