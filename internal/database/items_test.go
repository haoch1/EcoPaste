package database

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func testDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func TestSearchSnapshotDoesNotBlockWriter(t *testing.T) {
	db := testDB(t)
	reader, err := db.search.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback()
	count := func() int {
		var n int
		if err := reader.QueryRow("SELECT count(*) FROM clipboard_items").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count() != 0 {
		t.Fatal("non-empty initial database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if _, _, err := db.Upsert(ctx, &Item{Kind: KindText, Content: "new"}); err != nil {
		t.Fatal(err)
	}
	if count() != 0 {
		t.Fatal("search changed snapshots during capture")
	}
	if err := reader.Commit(); err != nil {
		t.Fatal(err)
	}
	page, err := db.Page(ctx, Query{})
	if err != nil || page.Total != 1 {
		t.Fatalf("new search: %d, %v", page.Total, err)
	}
}

func TestDedupConcurrent(t *testing.T) {
	db := testDB(t)
	const n = 16
	results := make(chan error, n)
	for range n {
		go func() {
			_, _, err := db.Upsert(t.Context(), &Item{Kind: KindText, Content: "重复"})
			results <- err
		}()
	}
	for range n {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	page, err := db.Page(t.Context(), Query{})
	if err != nil || len(page.Items) != 1 || page.Items[0].UseCount != n {
		t.Fatalf("upserts: %+v, %v", page, err)
	}
}

func TestPageOrderAndAppRollback(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	app, name, icon := "app", "编辑器", "icon"
	created := time.Date(2026, 1, 1, 1, 2, 3, 0, time.UTC)
	for i := range 3 {
		id := fmt.Sprint(i)
		if _, _, err := db.Upsert(ctx, &Item{ID: id, Kind: KindText, Content: id, SourceAppID: &app, SourceAppName: &name, SourceAppIcon: &icon, CreatedAt: created}); err != nil {
			t.Fatal(err)
		}
	}
	// Updating the source and inserting the conflicting row should roll back together.
	name = "not committed"
	if _, _, err := db.Upsert(ctx, &Item{ID: "0", Kind: KindText, Content: "conflict", SourceAppID: &app, SourceAppName: &name}); err == nil {
		t.Fatal("duplicate primary key accepted")
	}
	for offset, want := range []string{"21", "10", "0", ""} {
		page, err := db.Page(ctx, Query{Offset: offset, Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		var ids string
		for _, it := range page.Items {
			ids += it.ID
			if it.SourceAppName == nil || *it.SourceAppName != "编辑器" || it.SourceAppIcon == nil || *it.SourceAppIcon != icon {
				t.Fatal("source mismatch")
			}
			if it.Content != "" || it.SearchText != nil {
				t.Fatal("list fetched text body")
			}
		}
		if page.Total != 3 || page.HasMore != (offset == 0) || ids != want {
			t.Fatalf("page %d: %+v", offset, page)
		}
	}
}
