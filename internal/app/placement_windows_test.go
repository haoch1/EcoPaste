package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/haoch1/EcoPaste/internal/settings"
	"github.com/nsgo-dev/nsgo/core"
)

func displayRect(x, y, w, h core.Points) core.Bounds {
	return core.Bounds{Origin: core.Point{X: x, Y: y}, Size: core.Size{Width: w, Height: h}}
}

func TestPanelPlacement(t *testing.T) {
	// The secondary screen is above and left of the primary in point
	// coordinates. There is a logical gap between these two DPI domains.
	screens := []core.DisplayInfo{
		{ID: "left", Scale: 1.5, Frame: displayRect(-1536, -120, 1280, 900), VisibleFrame: displayRect(-1512, -104, 1256, 864)},
		{ID: "main", Main: true, Scale: 1, Frame: displayRect(0, 0, 1920, 1080), VisibleFrame: displayRect(0, 0, 1920, 1040)},
	}
	here := &core.Point{X: 170, Y: 84}
	left := &panelOffset{Display: "left", X: 245, Y: 60}
	for _, tc := range []struct {
		name   string
		mode   settings.WindowPosition
		cursor *core.Point
		saved  *panelOffset
		x, y   core.Points
	}{
		{"under pointer", settings.PositionFollowCursor, here, left, 170, 84},
		{"above taskbar", settings.PositionFollowCursor, &core.Point{X: 1912, Y: 1072}, nil, 1492, 420},
		{"negative coordinates", settings.PositionFollowCursor, &core.Point{X: -1530, Y: -110}, nil, -1504, -96},
		{"center on left", settings.PositionCenter, &core.Point{X: -1200, Y: 10}, nil, -1094, 22},
		{"nearest in gap", settings.PositionCenter, &core.Point{X: -230, Y: 50}, nil, -1094, 22},
		{"unavailable pointer", settings.PositionFollowCursor, nil, nil, 750, 214},
		{"remember", settings.PositionRemember, here, left, -1267, -44},
		{"partially visible", settings.PositionRemember, here, &panelOffset{Display: "left", X: 1200, Y: -10}, -684, -96},
		{"unplugged", settings.PositionRemember, here, &panelOffset{Display: "gone"}, 750, 214},
		{"off screen", settings.PositionRemember, here, &panelOffset{Display: "left", X: 5000, Y: 5000}, 750, 214},
		{"first use", settings.PositionRemember, here, nil, 750, 214},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := placePanel(tc.mode, screens, tc.cursor, tc.saved)
			if !got.Move || got.X != tc.x || got.Y != tc.y || got.Width != 420 || got.Height != 612 {
				t.Fatalf("got %+v, want 420x612 at (%v,%v)", got, tc.x, tc.y)
			}
		})
	}
	if got := placePanel(settings.PositionFollowCursor, nil, here, nil); got.Move {
		t.Fatal("a headless environment needs default window placement")
	}
}

func TestPanelPlacementRespondsToResolutionAndDPI(t *testing.T) {
	display := core.DisplayInfo{ID: "laptop", Scale: 2, Frame: displayRect(1920, 0, 960, 540)}
	saved := &panelOffset{Display: "laptop", X: 100, Y: 120}
	got := placePanel(settings.PositionRemember, []core.DisplayInfo{display}, nil, saved)
	if got.X != 2020 || got.Y != 16 || got.Width != 420 || got.Height != 516 {
		t.Fatalf("small work area: %+v", got)
	}
	display.Scale = 1.25
	display.Frame = displayRect(-1536, 100, 1536, 864)
	got = placePanel(settings.PositionRemember, []core.DisplayInfo{display}, nil, saved)
	if got.X != -1436 || got.Y != 220 || got.Width != 420 || got.Height != 612 {
		t.Fatalf("saved offset should follow the monitor, got %+v", got)
	}
}

func TestRememberedPositionFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	if loadPanelOffset(path) != nil {
		t.Fatal("missing position file")
	}
	for _, s := range []string{"{", "{}", strings.Repeat(" ", 1024)} {
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		if loadPanelOffset(path) != nil {
			t.Fatal("accepted malformed or oversized position")
		}
	}
	want := panelOffset{Display: "display-1", X: 80.5, Y: 12}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if err := settings.WriteAtomic(path, data); err != nil {
		t.Fatal(err)
	}
	if got := loadPanelOffset(path); got == nil || *got != want {
		t.Fatalf("restored offset: %+v", got)
	}
}
