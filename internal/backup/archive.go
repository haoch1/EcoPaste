// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/zeebo/blake3"
)

const (
	maxArchive    = 2 << 30
	maxEntries    = 32768
	manifestEntry = "manifest.json"
	databaseEntry = "db/clipboard.db"
	imagePrefix   = "resources/images/"
)

// This profile intentionally accepts only Windows data and ZIP Store. The
// macOS archive has a different schema, resource names and settings model.
type manifest struct {
	Version    int       `json:"formatVersion"`
	App        string    `json:"appName"`
	Platform   string    `json:"platform"`
	ExportedAt time.Time `json:"exportedAt"`
	Encryption string    `json:"encryption"`
	Images     int       `json:"imageCount"`
}

func encryption(protected bool) string {
	if protected {
		return "password"
	}
	return "none"
}

var imageName = regexp.MustCompile(`^[0-9a-f]{64}\.png$`)

func writeArchive(ctx context.Context, out io.Writer, store *clipboard.Store, snapshot string, images map[string]struct{}, protected bool) error {
	zipOut := zip.NewWriter(out)
	header, err := zipOut.CreateHeader(&zip.FileHeader{Name: manifestEntry, Method: zip.Store})
	if err != nil {
		return err
	}
	meta := manifest{2, "EcoPaste", "windows", time.Now().UTC(), encryption(protected), len(images)}
	if err := json.NewEncoder(header).Encode(meta); err != nil {
		return err
	}
	if err := addFile(ctx, zipOut, databaseEntry, snapshot, ""); err != nil {
		return err
	}
	for name := range images {
		if !imageName.MatchString(name) {
			return invalid()
		}
		err := store.WithImageLock(func() error {
			path := store.ImagePath(name)
			if path == "" {
				return clipboard.ErrMissing
			}
			return addFile(ctx, zipOut, imagePrefix+name, path, name)
		})
		if err != nil {
			return err
		}
	}
	return zipOut.Close()
}

func addFile(ctx context.Context, z *zip.Writer, name, path, image string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || (image != "" && info.Size() > clipboard.MaxBytes) {
		return invalid()
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		return invalid()
	}
	dst, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		return err
	}
	hash := blake3.New()
	if image != "" {
		dst = io.MultiWriter(dst, hash)
	}
	n, err := io.Copy(dst, contextReader{ctx, io.LimitReader(f, info.Size()+1)})
	if err != nil {
		return err
	}
	if n != info.Size() || (image != "" && hex.EncodeToString(hash.Sum(nil))+".png" != image) {
		return invalid()
	}
	return nil
}

// Bound the central directory BEFORE zip.NewReader allocates one object per
// entry. This profile never writes split archives, comments or ZIP64 offsets.
func directory(src io.ReaderAt, size int64) (int64, int, error) {
	var end [22]byte
	if size > maxArchive {
		return 0, 0, tooLarge()
	}
	offset := size - int64(len(end))
	if offset < 0 {
		return 0, 0, invalid()
	}
	if _, err := src.ReadAt(end[:], offset); err != nil {
		return 0, 0, err
	}
	le := binary.LittleEndian
	count := int(le.Uint16(end[10:]))
	length, start := int64(le.Uint32(end[12:])), int64(le.Uint32(end[16:]))
	if count > maxEntries || length > 8<<20 {
		return 0, 0, tooLarge()
	}
	if string(end[:4]) != "PK\x05\x06" || le.Uint32(end[4:]) != 0 || int(le.Uint16(end[8:])) != count ||
		count < 2 || le.Uint16(end[20:]) != 0 || start+length != offset {
		return 0, 0, invalid()
	}
	return start, count, nil
}

func readArchive(ctx context.Context, src io.ReaderAt, size int64, protected bool) (map[string]*zip.File, error) {
	start, count, err := directory(src, size)
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(src, size)
	if err != nil || len(z.File) != count {
		return nil, invalid()
	}
	entries := make(map[string]*zip.File, count)
	var previousEnd int64
	for _, file := range z.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entries[file.Name] != nil || !file.Mode().IsRegular() || file.Method != zip.Store || file.Flags&1 != 0 ||
			file.UncompressedSize64 == 0 || file.UncompressedSize64 != file.CompressedSize64 {
			return nil, invalid()
		}
		var limit uint64
		switch file.Name {
		case databaseEntry:
			limit = maxArchive
		case manifestEntry:
			limit = 4096
		default:
			image, ok := strings.CutPrefix(file.Name, imagePrefix)
			if !ok || !imageName.MatchString(image) {
				return nil, invalid()
			}
			limit = clipboard.MaxBytes
		}
		if file.UncompressedSize64 > limit {
			return nil, tooLarge()
		}
		offset, err := file.DataOffset()
		if err != nil || offset < previousEnd || offset > start-int64(file.CompressedSize64) {
			return nil, invalid()
		}
		previousEnd = offset + int64(file.CompressedSize64)
		entries[file.Name] = file
	}
	if entries[databaseEntry] == nil || entries[manifestEntry] == nil {
		return nil, invalid()
	}
	data, err := memberBytes(ctx, entries[manifestEntry])
	if err != nil {
		return nil, err
	}
	var meta manifest
	if err := json.Unmarshal(data, &meta); err != nil || meta.Version != 2 || meta.App != "EcoPaste" ||
		meta.Platform != "windows" || meta.Images != count-2 || meta.Encryption != encryption(protected) {
		return nil, invalid()
	}
	return entries, nil
}

func memberBytes(ctx context.Context, file *zip.File) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	// bytes.Buffer.ReadFrom needs space for its final EOF/CRC read. Without
	// this slack it can double a large, already complete image buffer.
	buf.Grow(int(file.UncompressedSize64) + bytes.MinRead)
	if err := extract(ctx, file, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Consume the entry through EOF to verify ZIP's data descriptor and CRC.
func extract(ctx context.Context, file *zip.File, dst io.Writer) error {
	src, err := file.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	n, err := io.Copy(dst, contextReader{ctx, io.LimitReader(src, int64(file.UncompressedSize64)+1)})
	if err != nil {
		return fmt.Errorf("%s: %w", file.Name, err)
	}
	if n != int64(file.UncompressedSize64) {
		return invalid()
	}
	return nil
}
