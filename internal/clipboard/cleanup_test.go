package clipboard

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/haoch1/EcoPaste/internal/database"
)

func storedPNG(t *testing.T, s *Store) (database.Item, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	add(t, s, Payload{PNG: buf.Bytes()})
	return page(t, s, database.Query{}).Items[0], buf.Bytes()
}

func TestImportIncompleteImagePair(t *testing.T) {
	for _, missing := range []string{"original", "thumbnail"} {
		t.Run(missing, func(t *testing.T) {
			s, ctx := testStore(t), t.Context()
			item, data := storedPNG(t, s)
			name := item.Content
			restore, keep := s.ImagePath(name), s.Thumbnail(name)
			if missing == "thumbnail" {
				restore, keep = keep, restore
			}
			// Simulate a partial local copy without a live database reference.
			if err := s.DB.Delete(ctx, item.ID); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(restore); err != nil {
				t.Fatal(err)
			}
			existing, err := imageIdentity(keep)
			if err != nil {
				t.Fatal(err)
			}
			for _, rollback := range []bool{true, false} {
				err = s.WithImageLock(func() error {
					created, err := s.ImportImage(name, data)
					if err != nil || !created {
						t.Fatalf("repair not staged: %v %v", created, err)
					}
					if rollback {
						return s.RemoveUnreferenced(ctx, name)
					}
					_, _, err = s.DB.Upsert(ctx, &item)
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
				if current, err := imageIdentity(keep); err != nil || !os.SameFile(existing, current) {
					t.Fatal("existing half was removed or overwritten", err)
				}
				if _, err := os.Stat(restore); rollback && !os.IsNotExist(err) || !rollback && err != nil {
					t.Fatalf("wrong repair state after rollback=%v: %v", rollback, err)
				}
			}
			got, err := s.Restore(ctx, item.ID, false)
			if err != nil || !bytes.Equal(got.PNG, data) {
				t.Fatal("restored image", err)
			}
			// A later normal deletion owns both files again.
			if err := s.Delete(ctx, item.ID); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{restore, keep} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("repair guard outlived import")
				}
			}
		})
	}
}

func TestRollbackKeepsRepairOfReferencedImage(t *testing.T) {
	s, ctx := testStore(t), t.Context()
	item, data := storedPNG(t, s)
	if err := os.Remove(s.ImagePath(item.Content)); err != nil {
		t.Fatal(err)
	}
	err := s.WithImageLock(func() error {
		if _, err := s.ImportImage(item.Content, data); err != nil {
			return err
		}
		return s.RemoveUnreferenced(ctx, item.Content)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Restore(ctx, item.ID, false); err != nil || !bytes.Equal(got.PNG, data) {
		t.Fatal("rollback lost a file still referenced locally", err)
	}
}

func TestCleanupReportsOnlyHistoryChanges(t *testing.T) {
	s, ctx := testStore(t), t.Context()
	add(t, s, Payload{Text: "history"})
	if changed, err := s.CleanupHistoryChanged(ctx, nil, 5); err != nil || changed {
		t.Fatal(changed, err)
	}
	cutoff := time.Now().Add(time.Hour)
	if changed, err := s.CleanupHistoryChanged(ctx, &cutoff, 0); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if changed, err := s.CleanupHistoryChanged(ctx, &cutoff, 0); err != nil || changed {
		t.Fatal(changed, err)
	}
}
