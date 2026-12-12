package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/sourceapp"
)

func testStore(t *testing.T) (*clipboard.Store, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "测试数据 #1")
	store, err := clipboard.Open(root)
	checkOK(t, err)
	t.Cleanup(func() {
		if err := store.DB.Close(); err != nil {
			t.Error(err)
		}
	})
	return store, root
}

func checkOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func capture(t *testing.T, s *clipboard.Store, p clipboard.Payload) {
	t.Helper()
	added, err := s.Capture(t.Context(), p, clipboard.Source{Name: "editor.exe"})
	checkOK(t, err)
	if !added {
		t.Fatal("test item was not captured")
	}
}

func imageData(t *testing.T, red uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 640, 32))
	img.Set(0, 0, color.RGBA{R: red, A: 255})
	var b bytes.Buffer
	checkOK(t, png.Encode(&b, img))
	return b.Bytes()
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	checkOK(t, err)
	return b
}

func TestPlainBackupMergesHistoryOnly(t *testing.T) {
	ctx := t.Context()
	source, root := testStore(t)
	target, targetRoot := testStore(t)
	const text = "项目发布记录"
	capture(t, source, clipboard.Payload{Text: text})
	rows, err := source.DB.Page(ctx, database.Query{})
	checkOK(t, err)
	id := rows.Items[0].ID
	group, err := source.DB.CreateGroup(ctx, "工作")
	checkOK(t, err)
	checkOK(t, source.DB.SetGroup(ctx, id, &group.ID))
	_, err = source.DB.ToggleFavorite(ctx, id)
	checkOK(t, err)
	original := imageData(t, 60)
	capture(t, source, clipboard.Payload{PNG: original})

	private := []byte("DO_NOT_EXPORT_LOCAL_DATA")
	path := filepath.Join(root, "用户的文档.txt")
	checkOK(t, os.WriteFile(path, private, 0600))
	capture(t, source, clipboard.Payload{Files: []string{path}})
	checkOK(t, os.WriteFile(filepath.Join(root, "settings.json"), private, 0600))
	checkOK(t, os.WriteFile(filepath.Join(root, "images", strings.Repeat("a", 64)+".png"), private, 0600))
	checkOK(t, source.DB.SaveSourceAppPermission(ctx, "source-only.exe", sourceapp.ModeBlockCapture, sourceapp.OriginUser))
	checkOK(t, target.DB.SaveSourceAppPermission(ctx, "target-only.exe", sourceapp.ModeBlockCapture, sourceapp.OriginUser))
	permissions, err := target.DB.ListSourceAppPermissions(ctx)
	checkOK(t, err)
	local := filepath.Join(targetRoot, "settings.json")
	checkOK(t, os.WriteFile(local, []byte("keep"), 0600))
	capture(t, target, clipboard.Payload{Text: "本机独有的记录"})

	dest := filepath.Join(t.TempDir(), "本地备份")
	checkOK(t, Export(ctx, source, root, dest, ""))
	dest += "." + Extension
	protected, err := IsEncrypted(dest)
	checkOK(t, err)
	if protected {
		t.Fatal("plain ZIP marked encrypted")
	}
	raw := read(t, dest)
	if bytes.Contains(raw, private) || bytes.Contains(raw, []byte("source-only.exe")) {
		t.Fatal("exported preferences, policy, unreferenced resources or external file contents")
	}
	entries, err := readArchive(ctx, bytes.NewReader(raw), int64(len(raw)), false)
	checkOK(t, err)
	if len(entries) != 3 {
		t.Fatalf("expected manifest, database and one image, got %d members", len(entries))
	}
	// The user's file no longer exists. Import must not open or recreate it.
	checkOK(t, os.Remove(path))
	checkOK(t, Import(ctx, target, targetRoot, dest, ""))
	merged, err := target.DB.FindByID(ctx, id)
	checkOK(t, err)
	if merged == nil || !merged.IsFavorite || merged.Content != text || merged.GroupID == nil || *merged.GroupID != group.ID {
		t.Fatalf("metadata lost: %+v", merged)
	}
	_, err = target.DB.ToggleFavorite(ctx, id)
	checkOK(t, err)
	checkOK(t, Import(ctx, target, targetRoot, dest, ""))
	merged, err = target.DB.FindByID(ctx, id)
	checkOK(t, err)
	if merged == nil || merged.IsFavorite {
		t.Fatal("re-import replaced newer local metadata")
	}
	counts, err := target.DB.Counts(ctx)
	checkOK(t, err)
	if counts.Items != 4 || counts.Files != 1 || counts.Images != 1 {
		t.Fatalf("local data lost or duplicates added: %+v", counts)
	}
	files, err := target.DB.ImageFiles(ctx)
	checkOK(t, err)
	for name := range files {
		if !bytes.Equal(read(t, target.ImagePath(name)), original) {
			t.Fatal("original image changed")
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(read(t, target.Thumbnail(name))))
		checkOK(t, err)
		if cfg.Width >= 640 {
			t.Fatal("thumbnail was not regenerated")
		}
	}
	after, err := target.DB.ListSourceAppPermissions(ctx)
	checkOK(t, err)
	if !slices.Equal(permissions, after) || string(read(t, local)) != "keep" {
		t.Fatal("local settings or permissions changed")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("user file recreated")
	}
}

func TestEncryptedBackupRequiresPasswordAndAuthenticates(t *testing.T) {
	ctx := t.Context()
	source, root := testStore(t)
	target, targetRoot := testStore(t)
	const text, password = "不可见的记录内容", "测试密码 甲"
	capture(t, source, clipboard.Payload{Text: text})
	dest := filepath.Join(t.TempDir(), "加密.ecopastebak")
	checkOK(t, Export(ctx, source, root, dest, password))
	protected, err := IsEncrypted(dest)
	checkOK(t, err)
	data := read(t, dest)
	if !protected || bytes.Contains(data, []byte(text)) || bytes.Contains(data, []byte(databaseEntry)) {
		t.Fatal("plaintext leaked")
	}
	for _, wrong := range []string{"", "不正确"} {
		if err := Import(ctx, target, targetRoot, dest, wrong); err == nil {
			t.Fatal("invalid password accepted")
		}
	}
	changed := filepath.Join(t.TempDir(), "changed.ecopastebak")
	data[len(data)-1] ^= 1
	checkOK(t, os.WriteFile(changed, data, 0600))
	if err := Import(ctx, target, targetRoot, changed, password); err == nil {
		t.Fatal("tampering accepted")
	}
	count, err := target.DB.Counts(ctx)
	checkOK(t, err)
	if count.Items != 0 {
		t.Fatal("merge ran before authentication")
	}
	checkOK(t, Import(ctx, target, targetRoot, dest, password))
	count, err = target.DB.Counts(ctx)
	checkOK(t, err)
	if count.Items != 1 {
		t.Fatal("encrypted import did not populate the destination")
	}
}

func TestArchiveRejectsUnsafeInputs(t *testing.T) {
	source, root := testStore(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "backup.ecopastebak")
	checkOK(t, Export(ctx, source, root, path, ""))
	raw := read(t, path)
	valid, err := readArchive(ctx, bytes.NewReader(raw), int64(len(raw)), false)
	checkOK(t, err)
	for _, name := range []string{"../settings.json", "config/settings.json", "C:/elsewhere", imagePrefix + "../../outside", imagePrefix + strings.Repeat("0", 64) + ".png:stream", manifestEntry, databaseEntry, "deflate", "symlink"} {
		t.Run(name, func(t *testing.T) {
			var buffer bytes.Buffer
			z := zip.NewWriter(&buffer)
			checkOK(t, z.Copy(valid[manifestEntry]))
			h := zip.FileHeader{Name: databaseEntry}
			switch name {
			case "deflate":
				h.Method = zip.Deflate
			case "symlink":
				h.SetMode(os.ModeSymlink | 0600)
			case databaseEntry:
				checkOK(t, z.Copy(valid[databaseEntry]))
			default:
				h.Name = name
			}
			writer, err := z.CreateHeader(&h)
			checkOK(t, err)
			_, err = writer.Write(bytes.Repeat([]byte("A"), 4096))
			checkOK(t, err)
			checkOK(t, z.Close())
			if _, err := readArchive(ctx, bytes.NewReader(buffer.Bytes()), int64(buffer.Len()), false); err == nil {
				t.Fatal("unsafe archive accepted")
			}
		})
	}
	if _, err := readArchive(ctx, bytes.NewReader(raw), maxArchive+1, false); err == nil {
		t.Fatal("oversized archive accepted")
	}
	binary.LittleEndian.PutUint16(raw[len(raw)-12:], maxEntries+1)
	if _, err := readArchive(ctx, bytes.NewReader(raw), int64(len(raw)), false); err == nil {
		t.Fatal("unbounded directory accepted")
	}
}

func TestFailedImportRollsBackOnlyNewImages(t *testing.T) {
	source, root := testStore(t)
	target, targetRoot := testStore(t)
	ctx := t.Context()
	for _, red := range []uint8{10, 20} {
		capture(t, source, clipboard.Payload{PNG: imageData(t, red)})
	}
	keep := imageData(t, 30)
	capture(t, target, clipboard.Payload{PNG: keep})
	path := filepath.Join(t.TempDir(), "backup.ecopastebak")
	checkOK(t, Export(ctx, source, root, path, ""))
	raw := read(t, path)
	archive, err := readArchive(ctx, bytes.NewReader(raw), int64(len(raw)), false)
	checkOK(t, err)
	var names []string
	for name := range archive {
		if strings.HasPrefix(name, imagePrefix) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	if len(names) != 2 {
		t.Fatal("missing test images")
	}
	// Keep the CRC valid but give the second image the wrong content hash.
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range []string{manifestEntry, databaseEntry, names[0]} {
		checkOK(t, z.Copy(archive[name]))
	}
	writer, err := z.CreateHeader(&zip.FileHeader{Name: names[1]})
	checkOK(t, err)
	_, err = io.Copy(writer, bytes.NewReader(keep))
	checkOK(t, err)
	checkOK(t, z.Close())
	checkOK(t, os.WriteFile(path, buf.Bytes(), 0600))
	if err := Import(ctx, target, targetRoot, path, ""); err == nil {
		t.Fatal("image with incorrect hash accepted")
	}
	files, err := os.ReadDir(filepath.Join(targetRoot, "images"))
	checkOK(t, err)
	rows, err := target.DB.Page(ctx, database.Query{})
	checkOK(t, err)
	if len(files) != 2 || rows.Total != 1 || !bytes.Equal(read(t, target.ImagePath(rows.Items[0].Content)), keep) {
		t.Fatal("new resources leaked or existing data lost")
	}
}

func TestCancellationAndExistingDestinations(t *testing.T) {
	store, root := testStore(t)
	path := filepath.Join(t.TempDir(), "backup.ecopastebak")
	checkOK(t, os.WriteFile(path, []byte("keep me"), 0600))
	if err := Export(t.Context(), store, root, path, ""); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected file collision, got %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, err := range []error{Export(ctx, store, root, path, ""), Import(ctx, store, root, path, "")} {
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	}
	if string(read(t, path)) != "keep me" {
		t.Fatal("existing file overwritten")
	}
	if _, err := NormalizePath(filepath.Join(root, "ecopaste.db")); err == nil {
		t.Fatal("live database selected as an export target")
	}
}
