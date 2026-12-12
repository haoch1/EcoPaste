// Adapted from ayangweb/EcoPaste (Apache-2.0) for EcoPaste on Windows.
package clipboard

import (
	"context"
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
	if olderThan == nil && maxCount <= 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.DB.CleanupHistory(ctx, olderThan, maxCount)
	if err != nil {
		return err
	}
	return s.cleanupImages(ctx, result)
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
