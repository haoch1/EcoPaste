package clipboard

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/settings"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "带 空格的目录 #100%"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.DB.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func add(t *testing.T, s *Store, p Payload) {
	t.Helper()
	ok, err := s.Capture(t.Context(), p, Source{Name: "记事本"})
	if !ok || err != nil {
		t.Fatalf("capture: %t, %v", ok, err)
	}
}
func page(t *testing.T, s *Store, q database.Query) database.Page {
	t.Helper()
	r, err := s.DB.Page(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestHistory(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	p := Payload{Text: "北京旅行计划 100% 好_的"}
	add(t, s, p)
	add(t, s, p)
	row := page(t, s, database.Query{}).Items[0]
	if row.UseCount != 2 || *row.SourceAppName != "记事本" {
		t.Fatal(row)
	}
	if _, err := s.DB.ToggleFavorite(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.TogglePinned(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	add(t, s, Payload{Text: "https://github.com/haoch1/EcoPaste"})
	for _, word := range []string{"北京旅", "旅行", "北", "%", "_", "100%"} {
		if page(t, s, database.Query{Keyword: word}).Total != 1 {
			t.Errorf("search %q", word)
		}
	}
	want := true
	if page(t, s, database.Query{Favorite: &want, Filter: "text"}).Total != 1 ||
		page(t, s, database.Query{Favorite: &want, Filter: "image"}).Total != 0 {
		t.Error("filter intersection")
	}
	r := page(t, s, database.Query{Limit: 1})
	if r.Total != 2 || !r.HasMore || r.Items[0].ID != row.ID {
		t.Fatalf("bad order %+v", r)
	}
	if err := s.Delete(ctx, row.ID); err != database.ErrProtected {
		t.Fatalf("delete protected record: %v", err)
	}
	if _, err := s.DB.TogglePinned(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, row.ID); err != database.ErrProtected {
		t.Fatalf("delete favorite: %v", err)
	}
	if _, err := s.DB.ToggleFavorite(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if page(t, s, database.Query{Keyword: "北京旅"}).Total != 0 {
		t.Fatal("stale search results")
	}
}

func TestContent(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	cfg := settings.Default().Clipboard
	cfg.Sensitive.Handling = settings.SecretHandlingSkip
	if ok, err := s.CaptureWith(ctx, Payload{Text: "-----BEGIN PRIVATE KEY-----"}, Source{}, cfg); ok || err != nil {
		t.Fatal("secret persisted")
	}
	p := Payload{Text: "你好", Rich: Rich{HTML: []byte("<b>你好</b>"), RTF: []byte{0xff, 'R'}}}
	add(t, s, p)
	id := page(t, s, database.Query{}).Items[0].ID
	full, err := s.Restore(ctx, id, false)
	if err != nil || full.Text != p.Text || !bytes.Equal(full.HTML, p.HTML) || !bytes.Equal(full.RTF, p.RTF) {
		t.Fatal("rich text", err)
	}
	plain, err := s.Restore(ctx, id, true)
	if err != nil || plain.Text != p.Text || plain.HTML != nil || plain.RTF != nil {
		t.Fatal("plain text", err)
	}
}

func TestImage(t *testing.T) {
	s := testStore(t)
	im := image.NewNRGBA(image.Rect(0, 0, 640, 32))
	im.Set(0, 0, color.RGBA{G: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		add(t, s, Payload{PNG: buf.Bytes()})
	}
	r := page(t, s, database.Query{Filter: "image"})
	if r.Total != 1 {
		t.Fatal("duplicate image")
	}
	item := r.Items[0]
	p, err := s.Restore(t.Context(), item.ID, false)
	if err != nil || !bytes.Equal(p.PNG, buf.Bytes()) {
		t.Fatal("image changed", err)
	}
	if path := s.Thumbnail("../outside.png"); path != "" {
		t.Fatal("accepted traversal")
	}
	thumb, err := os.ReadFile(s.Thumbnail(item.Content))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(thumb))
	if err != nil || cfg.Width > 384 {
		t.Fatal("thumbnail", err)
	}
	if err := s.Delete(t.Context(), item.ID); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(s.dir)
	if err != nil || len(files) != 0 {
		t.Fatal("stale images", err)
	}
}

func TestFiles(t *testing.T) {
	s := testStore(t)
	f, err := os.CreateTemp(t.TempDir(), "资料 *.zip")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	p := Payload{Files: []string{f.Name()}}
	add(t, s, p)
	id := page(t, s, database.Query{}).Items[0].ID
	if _, err := os.Stat(s.dir); !os.IsNotExist(err) {
		t.Fatal("copied a file into images")
	}
	if restored, err := s.Restore(t.Context(), id, false); err != nil || len(restored.Files) != 1 || restored.Files[0] != f.Name() {
		t.Fatal("large external file should be restored by path", err)
	}
	if err := os.Remove(f.Name()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(t.Context(), id, false); err != ErrMissing {
		t.Fatal("missing file", err)
	}
}

func TestDeleteKeepsOtherReferences(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	add(t, s, Payload{PNG: b.Bytes()})
	first := page(t, s, database.Query{}).Items[0]
	id, _, err := s.DB.Upsert(ctx, &database.Item{Kind: database.KindImage, Content: first.Content, ContentHash: "another-reference"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Thumbnail(first.Content)); !os.IsNotExist(err) {
		t.Fatal("unused thumbnail kept")
	}
}

func TestDeleteLeavesExternalFile(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	path := filepath.Join(filepath.Dir(s.dir), "outside.png")
	if err := os.WriteFile(path, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	add(t, s, Payload{Files: []string{path}})
	id := page(t, s, database.Query{}).Items[0].ID
	if err := s.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	id, _, err := s.DB.Upsert(ctx, &database.Item{Kind: database.KindImage, Content: "../outside.png"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, id); err != ErrCorrupt {
		t.Fatalf("traversal: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "untouched" {
		t.Fatal("external file modified")
	}
}
