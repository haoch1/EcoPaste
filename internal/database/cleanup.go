// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// CleanupResult reports what one cleanup pass removed.
type CleanupResult struct {
	Removed    int64
	ImageFiles []string
}

// CleanupHistory deletes unprotected items older than olderThan and, when
// maxCount is positive, keeps only the newest maxCount unprotected items.
func (d *DB) CleanupHistory(ctx context.Context, olderThan *time.Time, maxCount int) (CleanupResult, error) {
	if olderThan == nil && maxCount <= 0 {
		return CleanupResult{}, nil
	}
	const eligible = "is_pinned = 0 AND is_favorite = 0"
	const candidates = "SELECT rowid FROM clipboard_items WHERE " + eligible
	const excess = " ORDER BY created_at DESC, rowid DESC LIMIT -1 OFFSET ?"
	if olderThan == nil {
		// Filtering the outer DELETE again would walk the whole history
		// a second time. Only the selected rowids need a table lookup.
		return d.deleteReturning(ctx, "DELETE FROM clipboard_items WHERE rowid IN ("+candidates+excess+")", maxCount)
	}
	cutoff := formatTime(*olderThan)
	if maxCount <= 0 {
		return d.deleteReturning(ctx, "DELETE FROM clipboard_items WHERE "+eligible+" AND created_at < ?", cutoff)
	}
	// Expired rows and rows beyond the count limit are disjoint index
	// ranges. Keep the two limits in one statement and avoid sorting.
	query := "DELETE FROM clipboard_items WHERE rowid IN (" +
		candidates + " AND created_at < ? UNION ALL SELECT rowid FROM (" +
		candidates + " AND created_at >= ?" + excess + "))"
	return d.deleteReturning(ctx, query, cutoff, cutoff, maxCount)
}

// ClearHistory deletes all items except the categories the caller keeps.
func (d *DB) ClearHistory(ctx context.Context, deleteFavorites, deletePinned bool) (CleanupResult, error) {
	var where []string
	if !deleteFavorites {
		where = append(where, "is_favorite = 0")
	}
	if !deletePinned {
		where = append(where, "is_pinned = 0")
	}
	query := "DELETE FROM clipboard_items"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	result, err := d.deleteReturning(ctx, query)
	if err != nil {
		return CleanupResult{}, fmt.Errorf("clear history: %w", err)
	}
	return result, nil
}

func (d *DB) deleteReturning(ctx context.Context, query string, args ...any) (CleanupResult, error) {
	// Cancellation while draining RETURNING must not commit a deletion
	// whose image names the caller never received.
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return CleanupResult{}, err
	}
	defer tx.Rollback()
	// Copy only image file names into SQLite's RETURNING buffer. A text or
	// file row may contain large content that cleanup never uses.
	rows, err := tx.QueryContext(ctx, query+" RETURNING CASE WHEN kind = 'image' THEN content END", args...)
	if err != nil {
		return CleanupResult{}, err
	}
	defer rows.Close()

	var out CleanupResult
	for rows.Next() {
		var image sql.NullString
		if err := rows.Scan(&image); err != nil {
			return CleanupResult{}, err
		}
		out.Removed++
		if image.Valid {
			out.ImageFiles = append(out.ImageFiles, image.String)
		}
	}
	if err := rows.Err(); err != nil {
		return CleanupResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return CleanupResult{}, err
	}
	return out, nil
}
