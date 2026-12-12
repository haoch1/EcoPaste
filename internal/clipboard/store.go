// Package clipboard owns capture policy, image resources and the write-back formats.
package clipboard

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/zeebo/blake3"
	"golang.org/x/image/draw"
)

const (
	MaxBytes  = 50 << 20
	MaxPixels = 32 << 20
)

var (
	ErrTooLarge = errors.New("单个文件或剪贴板内容超过 50 MiB")
	ErrImage    = errors.New("图片无效或分辨率过高")
	ErrMissing  = errors.New("文件已移动或无法访问")
	ErrPlain    = errors.New("这条记录没有纯文本")
	ErrCorrupt  = errors.New("记录损坏，无法复制")
)

type Rich struct {
	HTML []byte
	RTF  []byte
}

type Payload struct {
	Text string
	Rich
	PNG   []byte
	Files []string
}

// Icon is a small PNG encoded by the Windows adapter, never a user-provided path.
type Source struct{ Name, Icon string }

type Store struct {
	DB  *database.DB
	dir string
	mu  sync.Mutex
}

func Open(root string) (*Store, error) {
	db, err := database.Open(filepath.Join(root, "ecopaste.db"))
	if err != nil {
		return nil, err
	}
	return &Store{DB: db, dir: filepath.Join(root, "images")}, nil
}

func checkFiles(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		return ErrMissing
	}
	roots := make(map[string]*os.Root)
	defer func() {
		for _, root := range roots {
			root.Close()
		}
	}()
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !filepath.IsAbs(p) || strings.IndexByte(p, 0) >= 0 {
			return ErrMissing
		}
		// Reject UNC, device names and mapped network drives before any
		// filesystem access. Walk inside the volume so a directory link
		// cannot point an automatic clipboard read at a remote share.
		volume := filepath.VolumeName(p)
		root := roots[volume]
		if root == nil {
			if !localVolume(volume) {
				return ErrMissing
			}
			var err error
			root, err = os.OpenRoot(volume + string(filepath.Separator))
			if err != nil {
				return ErrMissing
			}
			roots[volume] = root
		}
		info, err := root.Stat(filepath.Clean(strings.TrimLeft(filepath.ToSlash(p[len(volume):]), "/")))
		if err != nil {
			return ErrMissing
		}
		if !info.IsDir() && info.Size() > MaxBytes {
			return ErrTooLarge
		}
	}
	return nil
}

func summary(text string) *string {
	// Only short, plain summaries are fetched for the virtual list.
	var b strings.Builder
	for _, r := range strings.TrimSpace(text) {
		if b.Len() >= 512 {
			b.WriteRune('…')
			break
		}
		if r == '\r' {
			continue
		}
		if r == '\n' || r == '\t' {
			r = ' '
		}
		b.WriteRune(r)
	}
	result := b.String()
	return &result
}

func (s *Store) Capture(ctx context.Context, p Payload, source Source) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	var item database.Item
	switch {
	case len(p.Files) > 0:
		if err := checkFiles(ctx, p.Files); err != nil {
			return false, err
		}
		encoded, err := json.Marshal(p.Files)
		if err != nil {
			return false, err
		}
		paths := strings.Join(p.Files, "\n")
		name := filepath.Base(p.Files[0])
		if len(p.Files) > 1 {
			name = fmt.Sprintf("%s 等 %d 项", name, len(p.Files))
		}
		item = database.Item{Kind: database.KindFiles, Content: string(encoded), Summary: &name, SearchText: &paths}
	case len(p.PNG) > 0:
		if len(p.PNG) > MaxBytes {
			return false, ErrTooLarge
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(p.PNG))
		if err != nil || !ValidSize(cfg.Width, cfg.Height) {
			return false, ErrImage
		}
		key := fmt.Sprintf("%x", blake3.Sum256(p.PNG))
		w, h, size := int64(cfg.Width), int64(cfg.Height), int64(len(p.PNG))
		label := fmt.Sprintf("图片 %d × %d", w, h)
		item = database.Item{Kind: database.KindImage, Content: key + ".png", Summary: &label, SearchText: &label, Width: &w, Height: &h, Size: &size}
	case strings.TrimSpace(p.Text) != "":
		if len(p.Text)+len(p.HTML)+len(p.RTF) > MaxBytes {
			return false, ErrTooLarge
		}
		if ContainsSecret(p.Text) || ContainsSecret(string(p.HTML)) || ContainsSecret(string(p.RTF)) {
			return false, nil
		}
		item = database.Item{Kind: database.KindText, Content: p.Text, SearchText: &p.Text, Summary: summary(p.Text)}
		if len(p.HTML) > 0 || len(p.RTF) > 0 {
			kind := database.SubHTML
			if len(p.HTML) == 0 {
				kind = database.SubRTF
			}
			rich, err := json.Marshal(p.Rich)
			if err != nil {
				return false, err
			}
			item.Content = string(rich)
			item.SubKind = &kind
			item.ContentHash = database.HashParts(item.Kind, string(kind), "\x00", item.Content, "\x00", p.Text)
		} else if k, ok := DetectTextSubKind(p.Text); ok {
			item.SubKind = &k
		}
	default:
		return false, nil
	}
	// Serialize DB and resource ownership. A simultaneous deletion must never
	// remove the PNG of an item that just got copied again.
	s.mu.Lock()
	defer s.mu.Unlock()
	if source.Name != "" {
		id := strings.ToLower(source.Name)
		item.SourceAppID = &id
		item.SourceAppName = &source.Name
		if source.Icon != "" {
			item.SourceAppIcon = &source.Icon
		}
	}
	var created bool
	if item.Kind == database.KindImage {
		var err error
		created, err = s.saveImage(item.Content, p.PNG)
		if err != nil {
			return false, err
		}
	}
	_, _, err := s.DB.Upsert(ctx, &item)
	if err != nil && created {
		// If the DB is unavailable, leave the file in place rather than
		// accidentally unlinking a previously missing image we just restored.
		_ = s.removeUnreferenced(context.WithoutCancel(ctx), item.Content)
	}
	return err == nil, err
}

func ValidSize(w, h int) bool { return w > 0 && h > 0 && max(w, h) <= 65535 && w <= MaxPixels/h }

func validName(name string) bool {
	if len(name) != 68 || !strings.HasSuffix(name, ".png") || name != strings.ToLower(name) {
		return false
	}
	_, err := hex.DecodeString(name[:64])
	return err == nil
}

func (s *Store) Thumbnail(name string) string {
	if !validName(name) {
		return ""
	}
	return filepath.Join(s.dir, "thumb-"+name)
}

// A user-supplied directory link must not turn resource deletion into
// deletion in an unrelated folder.
func (s *Store) checkImageDir() error {
	info, err := os.Lstat(s.dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrCorrupt
	}
	return nil
}

func (s *Store) saveImage(name string, data []byte) (bool, error) {
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return false, err
	}
	if err := s.checkImageDir(); err != nil {
		return false, err
	}
	path := filepath.Join(s.dir, name)
	info, err := os.Lstat(path)
	exists := err == nil
	if exists {
		if !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
			return false, ErrCorrupt
		}
		if thumb, err := os.Lstat(s.Thumbnail(name)); err == nil && thumb.Mode().IsRegular() {
			return false, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return false, ErrImage
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w > 384 || h > 224 {
		scale := min(384/float64(w), 224/float64(h))
		small := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))))
		draw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = small
	}
	var thumb bytes.Buffer
	if err := png.Encode(&thumb, img); err != nil {
		return false, err
	}
	if err := saveAtomic(s.Thumbnail(name), thumb.Bytes()); err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}
	if err := saveAtomic(path, data); err != nil {
		_ = os.Remove(s.Thumbnail(name))
		return false, err
	}
	return true, nil
}

func saveAtomic(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".paste-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

// The caller holds mu from the database mutation until both resources
// have been released. Do not touch external files or shared image data.
func (s *Store) removeUnreferenced(ctx context.Context, name string) error {
	if !validName(name) {
		return ErrCorrupt
	}
	if used, err := s.DB.ImageReferenced(ctx, name); err != nil || used {
		return err
	}
	if err := s.checkImageDir(); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, path := range []string{s.Thumbnail(name), filepath.Join(s.dir, name)} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return ErrCorrupt
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Store) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, err := s.DB.DeleteReturningImage(ctx, id)
	if err != nil || name == "" {
		return err
	}
	return s.removeUnreferenced(context.WithoutCancel(ctx), name)
}

func (s *Store) readImage(name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validName(name) {
		return nil, ErrCorrupt
	}
	if err := s.checkImageDir(); err != nil {
		return nil, ErrMissing
	}
	path := filepath.Join(s.dir, name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, ErrMissing
	}
	if !info.Mode().IsRegular() {
		return nil, ErrCorrupt
	}
	if info.Size() > MaxBytes {
		return nil, ErrTooLarge
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, ErrMissing
	}
	defer file.Close()
	// Never grow without bound if the file changes after the size check.
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(file, data); err != nil {
		return nil, ErrMissing
	}
	if fmt.Sprintf("%x.png", blake3.Sum256(data)) != name {
		return nil, ErrCorrupt
	}
	return data, nil
}

func (s *Store) Restore(ctx context.Context, id string, plain bool) (Payload, error) {
	item, err := s.DB.FindByID(ctx, id)
	if err != nil {
		return Payload{}, err
	}
	if item == nil {
		return Payload{}, ErrMissing
	}
	if plain && item.Kind != database.KindText {
		return Payload{}, ErrPlain
	}
	var p Payload
	switch item.Kind {
	case database.KindFiles:
		if json.Unmarshal([]byte(item.Content), &p.Files) != nil {
			return Payload{}, ErrCorrupt
		}
		if err := checkFiles(ctx, p.Files); err != nil {
			return Payload{}, err
		}
	case database.KindImage:
		p.PNG, err = s.readImage(item.Content)
		if err != nil {
			return Payload{}, err
		}
	case database.KindText:
		p.Text = item.Content
		if item.SubKind != nil && (*item.SubKind == database.SubHTML || *item.SubKind == database.SubRTF) {
			if item.SearchText == nil {
				return Payload{}, ErrCorrupt
			}
			p.Text = *item.SearchText
			if !plain && json.Unmarshal([]byte(item.Content), &p.Rich) != nil {
				return Payload{}, ErrCorrupt
			}
		}
		if !utf8.ValidString(p.Text) || p.Text == "" {
			return Payload{}, ErrCorrupt
		}
	default:
		return Payload{}, ErrCorrupt
	}
	return p, nil
}
