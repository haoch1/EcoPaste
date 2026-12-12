// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package clipboard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/settings"
)

func (s *Store) ClearHistory(ctx context.Context, deleteFavorites, deletePinned bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.DB.ClearHistory(ctx, deleteFavorites, deletePinned)
	if err != nil {
		return err
	}
	return s.cleanupImages(ctx, result)
}

func (s *Store) CleanupHistory(ctx context.Context, olderThan *time.Time, maxCount int) error {
	_, err := s.CleanupHistoryChanged(ctx, olderThan, maxCount)
	return err
}

// CleanupHistoryChanged reports committed row changes even if Windows
// still has a file open. An unlimited history still retries old removals.
func (s *Store) CleanupHistoryChanged(ctx context.Context, olderThan *time.Time, maxCount int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retryRemovals(ctx)
	result, err := s.DB.CleanupHistory(ctx, olderThan, maxCount)
	if err != nil {
		return false, err
	}
	return result.Removed != 0, s.cleanupImages(ctx, result)
}

func (s *Store) cleanupImages(ctx context.Context, result database.CleanupResult) error {
	// Once SQL is committed finish all removals, even if the view closes or
	// a single thumbnail is locked. Keep the first error to report.
	ctx = context.WithoutCancel(ctx)
	var first error
	for _, name := range result.ImageFiles {
		if err := s.RemoveUnreferenced(ctx, name); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// File.Stat records the Windows file ID from a handle. Lstat alone may
// look up that ID lazily, after a path has been reused for a different file.
func imageIdentity(path string) (os.FileInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.Stat()
}

// Only called for a managed basename under the image lock. A replacement
// file or a nonregular path must never be deleted on a later retry.
func (s *Store) removeImageFile(filename string) error {
	path := filepath.Join(s.dir, filename)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		delete(s.pending, filename)
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		delete(s.pending, filename)
		return ErrCorrupt
	}
	previous := s.pending[filename]
	if previous != nil {
		current, err := imageIdentity(path)
		if err != nil {
			return err
		}
		if !os.SameFile(previous, current) || previous.Size() != current.Size() || !previous.ModTime().Equal(current.ModTime()) {
			delete(s.pending, filename)
			return nil
		}
	}
	err = os.Remove(path)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		delete(s.pending, filename)
		return nil
	}
	if previous == nil {
		if id, e := imageIdentity(path); e == nil && id.Mode().IsRegular() && id.Size() == info.Size() && id.ModTime().Equal(info.ModTime()) {
			if s.pending == nil {
				s.pending = make(map[string]os.FileInfo)
			}
			s.pending[filename] = id
		}
	}
	return err
}

func (s *Store) retryRemovals(ctx context.Context) {
	if len(s.pending) == 0 || s.checkImageDir() != nil {
		return
	}
	// Bound the work under the capture lock. The original error was
	// already returned to the caller; a busy viewer needs no new notice.
	remaining := 32
	for filename := range s.pending {
		if remaining == 0 || ctx.Err() != nil {
			break
		}
		remaining--
		name := strings.TrimPrefix(filename, "thumb-")
		if !validName(name) {
			delete(s.pending, filename)
			continue
		}
		used, err := s.DB.ImageReferenced(ctx, name)
		if err != nil {
			return
		}
		if used {
			delete(s.pending, filename)
			continue
		}
		_ = s.removeImageFile(filename)
	}
}

// RetentionCutoff keeps the upstream 30-day month convention. Treat an
// oversized duration as unlimited rather than overflowing into the future.
func RetentionCutoff(retention settings.Retention, now time.Time) *time.Time {
	if retention.Value == 0 {
		return nil
	}
	var unit time.Duration
	switch retention.Unit {
	case settings.RetentionHours:
		unit = time.Hour
	case settings.RetentionDays:
		unit = 24 * time.Hour
	case settings.RetentionWeeks:
		unit = 7 * 24 * time.Hour
	case settings.RetentionMonths:
		unit = 30 * 24 * time.Hour
	default:
		return nil
	}
	if time.Duration(retention.Value) > (1<<63-1)/unit {
		return nil
	}
	cutoff := now.Add(-time.Duration(retention.Value) * unit)
	return &cutoff
}
