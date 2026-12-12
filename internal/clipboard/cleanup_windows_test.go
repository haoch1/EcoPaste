package clipboard

import (
	"os"
	"testing"
	"time"
)

func TestCleanupRetriesOnlyTheLockedImageFile(t *testing.T) {
	for _, after := range []string{"released", "recopied", "replaced"} {
		t.Run(after, func(t *testing.T) {
			s, ctx := testStore(t), t.Context()
			row, data := storedPNG(t, s)
			path, thumb := s.ImagePath(row.Content), s.Thumbnail(row.Content)
			// On Windows os.Open shares reads and writes but not deletion.
			viewer, err := os.Open(thumb)
			if err != nil {
				t.Fatal(err)
			}
			cutoff := time.Now().Add(time.Hour)
			changed, err := s.CleanupHistoryChanged(ctx, &cutoff, 0)
			if closeErr := viewer.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err == nil || !changed || len(s.pending) != 1 {
				t.Fatal("locked thumbnail not queued", changed, err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("locked thumbnail kept original")
			}
			switch after {
			case "recopied":
				add(t, s, Payload{PNG: data})
			case "replaced":
				if err := os.Rename(thumb, thumb+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(thumb, []byte("unrelated"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			changed, err = s.CleanupHistoryChanged(ctx, nil, 0)
			if err != nil || changed || len(s.pending) != 0 {
				t.Fatal("retry", changed, err)
			}
			_, err = os.Stat(thumb)
			if after == "released" && !os.IsNotExist(err) || after != "released" && err != nil {
				t.Fatal("retry removed the wrong files", err)
			}
		})
	}
}
