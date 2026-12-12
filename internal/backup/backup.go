// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.

// Package backup exports and merges Windows clipboard history. The snapshot
// contains file references, not their targets. Settings and application
// policies never come from the archive. Thumbnails are rebuilt on import.
package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/i18n"
)

const Extension = "ecopastebak"

func invalid() error  { return errors.New(i18n.T(i18n.BackupInvalidFile)) }
func tooLarge() error { return errors.New(i18n.T(i18n.BackupLimitExceeded)) }

// NormalizePath appends the extension when the user omitted it.
func NormalizePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New(i18n.T(i18n.BackupChoosePath))
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case "":
		return path + "." + Extension, nil
	case "." + Extension:
		return path, nil
	default:
		return "", fmt.Errorf(i18n.T(i18n.BackupExtension), Extension)
	}
}

// Export takes a SQLite snapshot and publishes a complete, new archive.
// An empty password explicitly selects plain ZIP output.
func Export(ctx context.Context, store *clipboard.Store, root, dest, password string) error {
	if err := check(ctx, store, root); err != nil {
		return err
	}
	dest, err := NormalizePath(dest)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	work, err := os.MkdirTemp(root, ".backup-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	snapshot := filepath.Join(work, "clipboard.db")
	if err := store.DB.Snapshot(ctx, snapshot); err != nil {
		return err
	}
	db, err := database.OpenSnapshot(ctx, snapshot)
	if err != nil {
		return err
	}
	images, err := referencedImages(ctx, db)
	if err := errors.Join(err, db.Close()); err != nil {
		return err
	}

	// Keep plaintext snapshots under the data root even if a password-
	// protected backup is saved to a removable or synchronized directory.
	output, err := os.CreateTemp(filepath.Dir(dest), ".ecopastebak-*")
	if err != nil {
		return err
	}
	defer os.Remove(output.Name())
	defer output.Close()
	zipFile := output
	limit := int64(maxArchive)
	if password != "" {
		zipFile, err = os.CreateTemp(work, "payload-*")
		if err != nil {
			return err
		}
		defer zipFile.Close()
		limit = maxEncrypted
	}
	dst := &limitedWriter{writer: zipFile, left: limit}
	if err := writeArchive(ctx, dst, store, snapshot, images, password != ""); err != nil {
		return err
	}
	if password != "" {
		if err := encrypt(ctx, output, zipFile, password); err != nil {
			return err
		}
	}
	if err := output.Sync(); err != nil {
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return publish(output.Name(), dest)
}

// IsEncrypted checks only the container prefix. Import always validates the
// selected file again, including its authentication tag when present.
func IsEncrypted(path string) (bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	return encrypted(file)
}

// Import merges items into the running database. No member name is ever
// passed to an extraction function or used as a path outside the image store.
func Import(ctx context.Context, store *clipboard.Store, root, src, password string) error {
	if err := check(ctx, store, root); err != nil {
		return err
	}
	file, err := os.Open(src)
	if err != nil {
		return err
	}
	defer file.Close()
	reader, size, err := payload(ctx, file, password)
	if err != nil {
		return err
	}
	entries, err := readArchive(ctx, reader, size, password != "")
	if err != nil {
		return err
	}

	work, err := os.MkdirTemp(root, ".restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	snapshot := filepath.Join(work, "clipboard.db")
	f, err := os.OpenFile(snapshot, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	copyErr := extract(ctx, entries[databaseEntry], f)
	if err := errors.Join(copyErr, f.Close()); err != nil {
		return err
	}
	db, err := database.OpenSnapshot(ctx, snapshot)
	if err != nil {
		return err
	}
	defer db.Close()
	names, err := referencedImages(ctx, db)
	if err != nil {
		return err
	}
	if len(names) != len(entries)-2 {
		return invalid()
	}
	for name := range names {
		if entries[imagePrefix+name] == nil {
			return invalid()
		}
	}
	return store.WithImageLock(func() (err error) {
		var created []string
		var result database.MergeResult
		defer func() {
			if err == nil && result.Skipped == 0 {
				return
			}
			// Imported IDs can conflict. Never delete a pre-existing PNG,
			// a repaired file, or an image referenced by a live item.
			for _, name := range created {
				cleanupErr := store.RemoveUnreferenced(context.WithoutCancel(ctx), name)
				if err != nil && cleanupErr != nil {
					err = errors.Join(err, cleanupErr)
				}
			}
		}()
		for _, name := range slices.Sorted(maps.Keys(names)) {
			data, err := memberBytes(ctx, entries[imagePrefix+name])
			if err != nil {
				return err
			}
			added, err := store.ImportImage(name, data)
			if added {
				created = append(created, name)
			}
			if err != nil {
				return err
			}
		}
		result, err = store.DB.MergeBackup(ctx, db)
		return err
	})
}

func referencedImages(ctx context.Context, db *database.DB) (map[string]struct{}, error) {
	counts, err := db.Counts(ctx)
	if err != nil {
		return nil, err
	}
	if counts.Images > maxEntries-2 {
		return nil, tooLarge()
	}
	return db.ImageFiles(ctx)
}

func check(ctx context.Context, store *clipboard.Store, root string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if store == nil || store.DB == nil || root == "" {
		return errors.New(i18n.T(i18n.BackupMissingDatabase))
	}
	return nil
}

type limitedWriter struct {
	writer io.Writer
	left   int64
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.left {
		return 0, tooLarge()
	}
	n, err := w.writer.Write(p)
	w.left -= int64(n)
	return n, err
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p[:min(len(p), 128<<10)])
}
