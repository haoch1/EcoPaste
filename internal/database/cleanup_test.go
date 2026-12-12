package database

import (
	"testing"
	"time"
)

func TestCleanupIndexOnExistingV2(t *testing.T) {
	db, ctx := testDB(t), t.Context()
	text := "原有记录"
	id, _, err := db.Upsert(ctx, &Item{Kind: KindText, Content: text, SearchText: &text})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.sql.ExecContext(ctx, "DROP INDEX idx_history_cleanup"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := db.ensureSchema(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var indexed bool
	if err := db.sql.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_schema
		WHERE type='index' AND name='idx_history_cleanup')`).Scan(&indexed); err != nil || !indexed {
		t.Fatal("missing cleanup index", err)
	}
	page, err := db.Page(ctx, Query{Keyword: text})
	if err != nil || page.Total != 1 || page.Items[0].ID != id {
		t.Fatal("v2 row or FTS changed", err)
	}
}

func TestCountLimitUsesStableCreationOrder(t *testing.T) {
	db, ctx := testDB(t), t.Context()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, name := range []string{"old", "middle", "recent", "favorite", "pinned"} {
		row := &Item{ID: name, Kind: KindText, Content: name, CreatedAt: at, IsFavorite: name == "favorite", IsPinned: name == "pinned"}
		if _, _, err := db.Upsert(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := db.CleanupHistory(ctx, nil, 2); err != nil || result.Removed != 1 {
		t.Fatal(result, err)
	}
	if row, err := db.FindByID(ctx, "old"); err != nil || row != nil {
		t.Fatal("wrong row removed", err)
	}
	if result, err := db.CleanupHistory(ctx, &at, 1); err != nil || result.Removed != 1 {
		t.Fatal(result, err)
	}
	for _, id := range []string{"recent", "favorite", "pinned"} {
		if row, err := db.FindByID(ctx, id); err != nil || row == nil {
			t.Fatal("missing row", id, err)
		}
	}
}
