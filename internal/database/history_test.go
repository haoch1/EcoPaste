package database

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/haoch1/EcoPaste/internal/sourceapp"
)

func TestGroupOrderSurvivesEqualTimestampsAndRestore(t *testing.T) {
	src, dst, ctx := testDB(t), testDB(t), t.Context()
	// Force a tie, with UUID sort order opposite to insertion order. Imported
	// groups may also have an earlier creation time than local groups.
	at := time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC)
	for _, g := range []struct {
		id, name string
		created  time.Time
	}{
		{"z", "旅行", at}, {"a", "工作", at}, {"m", "项目", at.Add(-time.Hour)},
	} {
		stamp := formatTime(g.created)
		if _, err := src.sql.ExecContext(ctx, "INSERT INTO clipboard_groups (id,name,created_at,updated_at) VALUES (?,?,?,?)", g.id, g.name, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := src.sql.ExecContext(ctx, "PRAGMA reverse_unordered_selects=ON"); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.MergeBackup(ctx, src); err != nil {
		t.Fatal(err)
	}
	for _, d := range []*DB{src, dst} {
		groups, err := d.ListGroups(ctx)
		if err != nil || len(groups) != 3 || groups[0].Name != "项目" || groups[1].Name != "旅行" || groups[2].Name != "工作" {
			t.Fatalf("分组顺序异常 %v, %v", groups, err)
		}
	}
}

func TestGroupAndNoteDoNotReorderHistory(t *testing.T) {
	db, ctx := testDB(t), t.Context()
	g, err := db.CreateGroup(ctx, "  Dev  ")
	if err != nil || g.Name != "Dev" {
		t.Fatal(g, err)
	}
	for _, bad := range []string{"dev", " ", strings.Repeat("字", 33)} {
		if _, err := db.CreateGroup(ctx, bad); err == nil {
			t.Fatal("invalid group accepted")
		}
	}
	if err := db.RenameGroup(ctx, g.ID, "常用"); err != nil {
		t.Fatal(err)
	}
	if found, err := db.FindGroup(ctx, g.ID); err != nil || found == nil || found.Name != "常用" {
		t.Fatal("rename", err)
	}
	it := &Item{Kind: KindText, Content: "文档"}
	id, _, err := db.Upsert(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	note := "任务分解"
	if err := db.SetGroup(ctx, id, &g.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.SetNote(ctx, id, &note); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkFavorite(ctx, id); err != nil {
		t.Fatal(err)
	}
	page, err := db.Page(ctx, Query{GroupID: &g.ID, Keyword: "任务分"})
	if err != nil || page.Total != 1 || !page.Items[0].IsFavorite || !page.Items[0].UpdatedAt.Equal(it.UpdatedAt) {
		t.Fatal("group, note or timestamp", err)
	}
	if err := db.DeleteGroup(ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	found, err := db.FindByID(ctx, id)
	if err != nil || found == nil || found.GroupID != nil || found.Note == nil || *found.Note != note {
		t.Fatal("group deletion affected history", err)
	}
	if err := db.SetNote(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	if page, err := db.Page(ctx, Query{Keyword: "任务分"}); err != nil || page.Total != 0 {
		t.Fatal("stale note", err)
	}
}

func TestRetentionProtectsFavoritesAndPinned(t *testing.T) {
	db, ctx := testDB(t), t.Context()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []string{"pinned", "favorite", "both", "expired", "old", "new", "newest"} {
		row := &Item{ID: id, Kind: KindText, Content: id, CreatedAt: base.Add(time.Duration(i) * time.Hour),
			IsPinned: id == "pinned" || id == "both", IsFavorite: id == "favorite" || id == "both"}
		if _, _, err := db.Upsert(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	cutoff := base.Add(4 * time.Hour)
	if cleared, err := db.CleanupHistory(ctx, &cutoff, 2); err != nil || cleared.Removed != 2 {
		t.Fatal("retention", cleared, err)
	}
	for _, test := range []struct {
		favorites, pinned bool
		removed           int64
	}{
		{false, false, 2}, {true, false, 1}, {false, true, 1}, {true, true, 1},
	} {
		result, err := db.ClearHistory(ctx, test.favorites, test.pinned)
		if err != nil || result.Removed != test.removed {
			t.Fatal("clear", test, result, err)
		}
	}
}

func TestSnapshotMergeRetainsLocalPolicyAndMetadata(t *testing.T) {
	src, dst, ctx := testDB(t), testDB(t), t.Context()
	if err := src.SaveSourceAppPermission(ctx, "Test.EXE", sourceapp.ModeAllowed, sourceapp.OriginUser); err != nil {
		t.Fatal(err)
	}
	if err := dst.SaveSourceAppPermission(ctx, "test.exe", sourceapp.ModeBlockCapture, sourceapp.OriginUser); err != nil {
		t.Fatal(err)
	}
	g, err := src.CreateGroup(ctx, "工作")
	if err != nil {
		t.Fatal(err)
	}
	app, name, text, note := "test.exe", "Test", "项目计划", "重要记录"
	row := &Item{Kind: KindText, Content: text, SearchText: &text, SourceAppID: &app, SourceAppName: &name, GroupID: &g.ID, Note: &note}
	id, _, err := src.Upsert(ctx, row)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "迁移 #100%.db")
	if err := src.Snapshot(ctx, path); err != nil {
		t.Fatal(err)
	}
	if err := src.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	snapshot, err := OpenSnapshot(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	if c, err := snapshot.Counts(ctx); err != nil || c.Text != 1 || c.Items != 1 {
		t.Fatal(c, err)
	}
	if p, err := snapshot.ListSourceAppPermissions(ctx); err != nil || len(p) != 0 {
		t.Fatal("exported local rules", err)
	}
	if p, err := src.ListSourceAppPermissions(ctx); err != nil || len(p) != 1 {
		t.Fatal("source rules changed", err)
	}
	if err := snapshot.Delete(ctx, id); err == nil {
		t.Fatal("snapshot was writable")
	}
	if result, err := dst.MergeBackup(ctx, snapshot); err != nil || result.Items != 1 {
		t.Fatal(result, err)
	}
	if err := dst.MarkFavorite(ctx, id); err != nil {
		t.Fatal(err)
	}
	if result, err := dst.MergeBackup(ctx, snapshot); err != nil || result.Skipped != 1 || result.Items != 0 {
		t.Fatal(result, err)
	}
	if p, err := dst.ListSourceAppPermissions(ctx); err != nil || len(p) != 1 || p[0].Mode != sourceapp.ModeBlockCapture {
		t.Fatal("target rules changed", err)
	}
	page, err := dst.Page(ctx, Query{GroupID: &g.ID, Keyword: note})
	if err != nil || page.Total != 1 || !page.Items[0].IsFavorite || page.Items[0].SourceAppName == nil || *page.Items[0].SourceAppName != name {
		t.Fatal("merged metadata or FTS", err)
	}
}

func TestOpenSnapshotRejectsInvalidImageReference(t *testing.T) {
	src, ctx := testDB(t), t.Context()
	if _, _, err := src.Upsert(ctx, &Item{Kind: KindImage, Content: "../outside.png"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bad.db")
	if err := src.Snapshot(ctx, path); err != nil {
		t.Fatal(err)
	}
	if bad, err := OpenSnapshot(ctx, path); err == nil {
		bad.Close()
		t.Fatal("invalid image reference allowed")
	}
}
