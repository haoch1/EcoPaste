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
	"github.com/haoch1/EcoPaste/internal/sourceapp"
	"github.com/zeebo/blake3"
	"golang.org/x/image/draw"
)

const (
	// MaxBytes is a hard limit for individual clipboard reads, not the size of a referenced file.
	MaxBytes  = 128 << 20
	MaxPixels = 32 << 20
)

var (
	ErrTooLarge = errors.New("剪贴板内容超过大小限制")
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
	DB         *database.DB
	SourceApps *sourceapp.Policy
	dir        string
	mu         sync.Mutex
	// Both maps are protected by mu. Keep only failed removals and repairs
	// of incomplete pairs, never an inventory of the entire image folder.
	pending     map[string]os.FileInfo
	repairParts map[string]string
}

func Open(root string) (*Store, error) {
	db, err := database.Open(filepath.Join(root, "ecopaste.db"))
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	if err := db.SeedSourceAppPermissions(ctx, sourceapp.Defaults()); err != nil {
		db.Close()
		return nil, err
	}
	perms, err := db.ListSourceAppPermissions(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	policy := sourceapp.NewPolicy()
	policy.Replace(perms)
	return &Store{DB: db, SourceApps: policy, dir: filepath.Join(root, "images")}, nil
}

// CheckFiles rejects remote paths, non-local volumes and missing files.
func CheckFiles(ctx context.Context, paths []string) error {
	_, err := inspectFiles(ctx, paths)
	return err
}

func inspectFiles(ctx context.Context, paths []string) (string, error) {
	var kinds strings.Builder
	if len(paths) == 0 {
		return "", ErrMissing
	}
	roots := make(map[string]*os.Root)
	defer func() {
		for _, root := range roots {
			root.Close()
		}
	}()
	for i, p := range paths {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if !filepath.IsAbs(p) || strings.IndexByte(p, 0) >= 0 {
			return "", ErrMissing
		}
		// Reject UNC, device names and mapped network drives before any
		// filesystem access. Walk inside the volume so a directory link
		// cannot point an automatic clipboard read at a remote share.
		volume := filepath.VolumeName(p)
		root := roots[volume]
		if root == nil {
			if !localVolume(volume) {
				return "", ErrMissing
			}
			var err error
			root, err = os.OpenRoot(volume + string(filepath.Separator))
			if err != nil {
				return "", ErrMissing
			}
			roots[volume] = root
		}
		info, err := root.Stat(filepath.Clean(strings.TrimLeft(filepath.ToSlash(p[len(volume):]), "/")))
		if err != nil {
			return "", ErrMissing
		}
		if i < fileSummaryLines {
			if i > 0 {
				kinds.WriteByte(',')
			}
			if info.IsDir() {
				kinds.WriteByte('d')
			} else {
				kinds.WriteByte('f')
			}
		}
	}
	return kinds.String(), nil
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

// ImagePath resolves one local PNG for preview without following a link
// or trusting a path or dimensions supplied by a clipboard row.
func (s *Store) ImagePath(name string) string {
	if !validName(name) || s.checkImageDir() != nil {
		return ""
	}
	path := filepath.Join(s.dir, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > MaxBytes {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	cfg, err := png.DecodeConfig(file)
	if err != nil || !ValidSize(cfg.Width, cfg.Height) {
		return ""
	}
	return path
}

// WithImageLock keeps a backup operation consistent with capture and
// deletion. fn must not call other methods that acquire the same lock.
func (s *Store) WithImageLock(fn func() error) error {
	s.mu.Lock()
	defer func() {
		s.repairParts = nil
		s.mu.Unlock()
	}()
	return fn()
}

// ImportImage verifies a backup image and recreates its thumbnail. The
// caller holds WithImageLock through the database merge and rolls back
// any new resources (true) with RemoveUnreferenced in that same scope.
func (s *Store) ImportImage(name string, data []byte) (bool, error) {
	if len(data) > MaxBytes {
		return false, ErrTooLarge
	}
	if !validName(name) {
		return false, ErrCorrupt
	}
	item, err := imageItem(data)
	if err != nil {
		return false, err
	}
	if item.Content != name {
		return false, ErrCorrupt
	}
	return s.saveImage(name, data, true)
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

func (s *Store) saveImage(name string, data []byte, importing bool) (bool, error) {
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
		if importing {
			file, err := os.Open(path)
			if err != nil {
				return false, err
			}
			digest := blake3.New()
			_, err = io.Copy(digest, io.LimitReader(file, MaxBytes+1))
			file.Close()
			if err != nil || fmt.Sprintf("%x.png", digest.Sum(nil)) != name {
				return false, ErrCorrupt
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	thumbPath := s.Thumbnail(name)
	thumbInfo, err := os.Lstat(thumbPath)
	hasThumb := err == nil
	if hasThumb {
		if !thumbInfo.Mode().IsRegular() {
			return false, ErrCorrupt
		}
		if exists && !importing {
			return false, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return false, ErrImage
	}
	if hasThumb {
		if exists {
			return false, nil
		}
		// A valid backup may be the only remaining copy of the original.
		// Do not let its existing thumbnail block a repair or get rolled back.
		if err := saveAtomic(path, data); err != nil {
			return false, err
		}
		if importing {
			s.rememberRepair(name, name)
		}
		return true, nil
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
	if err := saveAtomic(thumbPath, thumb.Bytes()); err != nil {
		return false, err
	}
	if exists {
		if importing {
			s.rememberRepair(name, filepath.Base(thumbPath))
			return true, nil
		}
		return false, nil
	}
	if err := saveAtomic(path, data); err != nil {
		return false, errors.Join(err, s.removeImageFile(filepath.Base(thumbPath)))
	}
	return true, nil
}

func (s *Store) rememberRepair(name, added string) {
	if s.repairParts == nil {
		s.repairParts = make(map[string]string)
	}
	s.repairParts[name] = added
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
	// A file created while the image was being encoded is not ours.
	if _, err := os.Lstat(path); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(file.Name(), path)
}

// RemoveUnreferenced releases only PNGs that have no database references.
// The caller must hold the image lock across the database mutation.
func (s *Store) RemoveUnreferenced(ctx context.Context, name string) error {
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
	if added := s.repairParts[name]; added != "" {
		return s.removeImageFile(added)
	}
	// A thumbnail can be locked by a viewer while the original is free.
	return errors.Join(s.removeImageFile(name), s.removeImageFile("thumb-"+name))
}

func (s *Store) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, err := s.DB.DeleteReturningImage(ctx, id)
	if err != nil || name == "" {
		return err
	}
	return s.RemoveUnreferenced(context.WithoutCancel(ctx), name)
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
		p.Files = DecodeFiles(item.Content)
		if len(p.Files) == 0 {
			return Payload{}, ErrCorrupt
		}
		if err := CheckFiles(ctx, p.Files); err != nil {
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
		if len(p.Text)+len(p.HTML)+len(p.RTF) > MaxBytes {
			return Payload{}, ErrTooLarge
		}
		if !utf8.ValidString(p.Text) || p.Text == "" {
			return Payload{}, ErrCorrupt
		}
	default:
		return Payload{}, ErrCorrupt
	}
	return p, nil
}
