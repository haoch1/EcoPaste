package clipboard

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/haoch1/EcoPaste/internal/capture"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/settings"
	"github.com/haoch1/EcoPaste/internal/sourceapp"
)

func TestCapturePolicy(t *testing.T) {
	s, ctx := testStore(t), t.Context()
	cfg := settings.Default().Clipboard
	large := strings.Repeat("a", (4<<20)+1)
	if ok, err := s.CaptureWith(ctx, Payload{Text: large}, Source{}, cfg); ok || err != nil {
		t.Fatal("default text limit", err)
	}
	cfg.Capture.MaxTextMB = 0
	if item, err := buildItem(ctx, Payload{Text: large}, cfg); err != nil || item == nil || item.Content != large {
		t.Fatal("zero should remove the user text limit", err)
	}
	p := Payload{Text: "  标题\r\n正文  ", Rich: Rich{HTML: []byte("<p>正文</p>"), RTF: []byte("RTF")}}
	cfg.Capture.Order = []capture.Kind{capture.RTF, capture.Text}
	if ok, err := s.CaptureWith(ctx, p, Source{}, cfg); !ok || err != nil {
		t.Fatal(err)
	}
	it := page(t, s, database.Query{}).Items[0]
	if it.Summary == nil || *it.Summary != "标题\n正文" || it.SubKind == nil || *it.SubKind != database.SubRTF {
		t.Fatal("rich summary or order")
	}
	cfg.Capture.Order = []capture.Kind{capture.Text}
	if ok, err := s.CaptureWith(ctx, p, Source{}, cfg); !ok || err != nil {
		t.Fatal(err)
	}
	it = page(t, s, database.Query{}).Items[0]
	got, err := s.Restore(ctx, it.ID, false)
	if err != nil || it.SubKind != nil || got.Text != p.Text || got.HTML != nil || got.RTF != nil {
		t.Fatal("plain format or whitespace", err)
	}
}

func TestImageLimitAndCaptureOrder(t *testing.T) {
	ctx := t.Context()
	cfg := settings.Default().Clipboard
	if captureLimit(cfg.Capture.MaxTextMB) != 4<<20 || captureLimit(cfg.Capture.MaxImageMB) != 100<<20 ||
		captureLimit(0) != MaxBytes || captureLimit(^uint32(0)) != MaxBytes {
		t.Fatal("unexpected default or hard allocation limits")
	}
	var data bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&data, image.NewRGBA(image.Rect(0, 0, 600, 700))); err != nil {
		t.Fatal(err)
	}
	p := Payload{Text: "fallback", PNG: data.Bytes()}
	cfg.Capture.MaxImageMB = 1
	if item, err := buildItem(ctx, p, cfg); err != nil || item == nil || item.Kind != database.KindText {
		t.Fatal("oversized image should fall back to text", err)
	}
	cfg.Capture.MaxImageMB = 0
	if item, err := buildItem(ctx, p, cfg); err != nil || item == nil || item.Kind != database.KindImage {
		t.Fatal("zero should remove the user image limit", err)
	}
	cfg.Capture.Order = []capture.Kind{capture.Text, capture.Image}
	if item, err := buildItem(ctx, p, cfg); err != nil || item == nil || item.Kind != database.KindText {
		t.Fatal("explicitly preferred plain text ignored", err)
	}
}

func TestSecretAndSourcePolicy(t *testing.T) {
	s, ctx := testStore(t), t.Context()
	cfg := settings.Default().Clipboard
	if cfg.Sensitive.Handling != settings.SecretHandlingMask || !cfg.Sensitive.CollectsSecrets() || !cfg.Sensitive.RedactsSecrets() {
		t.Fatal("mask should be the default")
	}
	source := Source{Name: "KeePassXC.EXE"}
	if ok, err := s.Capture(ctx, Payload{Text: "private"}, source); ok || err != nil {
		t.Fatal("default permission", err)
	}
	s.SourceApps.Apply(sourceapp.Permission{AppID: "Keepassxc.exe", Mode: sourceapp.ModeBlockWake, Origin: sourceapp.OriginUser})
	if !s.SourceApps.BlocksWake(source.Name) || s.SourceApps.BlocksCapture(source.Name) {
		t.Fatal("case-insensitive override")
	}
	p := Payload{Text: "-----BEGIN PRIVATE KEY-----"}
	for _, mode := range []settings.SecretHandling{settings.SecretHandlingSkip, settings.SecretHandlingMask, settings.SecretHandlingShow} {
		cfg.Sensitive.Handling = mode
		ok, err := s.CaptureWith(ctx, p, source, cfg)
		if err != nil || ok != (mode != settings.SecretHandlingSkip) {
			t.Fatal("secret policy", err)
		}
	}
	row := page(t, s, database.Query{}).Items[0]
	if !row.IsSensitive || row.UseCount != 2 || row.Summary == nil || MaskSecret(*row.Summary) == p.Text {
		t.Fatal("missing secret marker or mask")
	}
	restored, err := s.Restore(ctx, row.ID, false)
	if err != nil || restored.Text != p.Text {
		t.Fatal("restoring original", err)
	}
	cfg.Sensitive.Handling = settings.SecretHandlingSkip
	if ok, err := s.CaptureWith(ctx, Payload{Text: "display", Rich: Rich{HTML: []byte(p.Text)}}, source, cfg); ok || err != nil {
		t.Fatal("sensitive markup", err)
	}
}

func TestFileListSummaryAndRestore(t *testing.T) {
	s, ctx := testStore(t), t.Context()
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"图一", "图二", "图三", "图四", "图五"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	add(t, s, Payload{Files: paths})
	row := page(t, s, database.Query{Keyword: "图五"}).Items[0]
	if row.Content != "" || row.SearchText != nil || row.Summary == nil || *row.Summary != "图一\n图二\n图三\n图四\n另有 1 项" {
		t.Fatal("file list summary")
	}
	got, err := s.Restore(ctx, row.ID, false)
	if err != nil || !slices.Equal(got.Files, paths) {
		t.Fatal("missing paths", err)
	}
}

func TestImportAndCleanupImages(t *testing.T) {
	s, ctx := testStore(t), t.Context()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 20, 20))); err != nil {
		t.Fatal(err)
	}
	item, err := imageItem(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	name := item.Content
	if err := s.WithImageLock(func() error {
		if _, err := s.ImportImage(strings.Repeat("0", 64)+".png", buf.Bytes()); err != ErrCorrupt {
			t.Fatal("hash mismatch accepted")
		}
		for _, want := range []bool{true, false} {
			if created, err := s.ImportImage(name, buf.Bytes()); err != nil || created != want {
				t.Fatal("import", created, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	imagePath := s.ImagePath(name)
	if imagePath == "" || s.ImagePath("../"+name) != "" {
		t.Fatal("invalid preview path")
	}
	item.IsFavorite = true
	if _, _, err := s.DB.Upsert(ctx, item); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.DB.Upsert(ctx, &database.Item{Kind: database.KindImage, Content: name, ContentHash: "other"}); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(time.Hour)
	if err := s.CleanupHistory(ctx, &cutoff, 0); err != nil {
		t.Fatal(err)
	}
	if s.ImagePath(name) == "" {
		t.Fatal("deleted an image with a protected reference")
	}
	if err := s.ClearHistory(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{imagePath, s.Thumbnail(name)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("orphan image after clear")
		}
	}
}

func TestRetentionCutoff(t *testing.T) {
	now := time.Now()
	if cut := RetentionCutoff(settings.Retention{Value: 1, Unit: settings.RetentionMonths}, now); cut == nil || now.Sub(*cut) != 30*24*time.Hour {
		t.Fatal("month cutoff")
	}
	for _, r := range []settings.Retention{{Unit: settings.RetentionDays}, {Value: 1, Unit: settings.RetentionForever}, {Value: ^uint32(0), Unit: settings.RetentionMonths}} {
		if RetentionCutoff(r, now) != nil {
			t.Fatal("disabled or invalid cutoff", r)
		}
	}
}
