// Adapted from ayangweb/EcoPaste's panel placement (Apache-2.0).
package app

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/haoch1/EcoPaste/internal/settings"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

const panelEdge = 8

// Keep an offset in logical points on the chosen monitor. The absolute
// desktop origin can move when resolutions, scale or display order change.
type panelOffset struct {
	Display string      `json:"display"`
	X       core.Points `json:"x"`
	Y       core.Points `json:"y"`
}

type panelPlacement struct {
	request       uint64
	loaded, retry bool
	saved         *panelOffset
	lastWrite     <-chan struct{}
}

func workArea(screen core.DisplayInfo) core.Bounds {
	if screen.VisibleFrame.Size.Width > 0 && screen.VisibleFrame.Size.Height > 0 {
		return screen.VisibleFrame
	}
	return screen.Frame
}

// NSGo reports monitors and the cursor in the same point space, with Y
// increasing downwards on Windows. It handles the physical DPI conversion.
func placePanel(mode settings.WindowPosition, screens []core.DisplayInfo, cursor *core.Point, saved *panelOffset) desktop.WindowFrame {
	var work core.Bounds
	var best core.Points
	for _, display := range screens {
		area := workArea(display)
		if area.Size.Width <= 2*panelEdge || area.Size.Height <= 2*panelEdge {
			continue
		}
		if mode == settings.PositionRemember && saved != nil && saved.Display == display.ID {
			pos := core.Point{X: area.Origin.X + saved.X, Y: area.Origin.Y + saved.Y}
			frame := fitPanel(area, &pos)
			if saved.X < area.Size.Width && saved.Y < area.Size.Height && saved.X+frame.Width > 0 && saved.Y+frame.Height > 0 {
				return frame
			}
		}
		if cursor == nil {
			if display.Main || work.Size.Width == 0 {
				work = area
			}
			continue
		}
		// Use the whole screen for selection (including its taskbar), but
		// only the work area for layout. Mixed-DPI layouts can contain gaps.
		frame := display.Frame
		if frame.Size.Width <= 0 || frame.Size.Height <= 0 {
			frame = area
		}
		x, y := cursor.X-frame.Origin.X, cursor.Y-frame.Origin.Y
		dx, dy := max(-x, x-frame.Size.Width, 0), max(-y, y-frame.Size.Height, 0)
		distance := dx*dx + dy*dy
		if work.Size.Width == 0 || distance < best || frame.Contains(*cursor) {
			work, best = area, distance
		}
	}
	if work.Size.Width == 0 {
		return desktop.WindowFrame{}
	}
	if mode != settings.PositionFollowCursor {
		// No saved position or the old monitor was disconnected.
		cursor = nil
	}
	return fitPanel(work, cursor)
}

func fitPanel(work core.Bounds, origin *core.Point) desktop.WindowFrame {
	w, h := panelSize(work.Size)
	w = min(w, work.Size.Width-2*panelEdge)
	h = min(h, work.Size.Height-2*panelEdge)
	x := work.Origin.X + (work.Size.Width-w)/2
	y := work.Origin.Y + (work.Size.Height-h)/2
	if origin != nil {
		x = min(max(origin.X, work.Origin.X+panelEdge), work.Origin.X+work.Size.Width-w-panelEdge)
		y = min(max(origin.Y, work.Origin.Y+panelEdge), work.Origin.Y+work.Size.Height-h-panelEdge)
	}
	return desktop.WindowFrame{X: x, Y: y, Width: w, Height: h, Move: true}
}

func (a *Application) showPositioned(mode settings.WindowPosition) {
	state := &a.placement
	state.request++
	request := state.request
	if mode == settings.PositionRemember && !state.loaded {
		state.saved = loadPanelOffset(filepath.Join(a.root, "window.json"))
		state.loaded = true
	}
	desktop.CursorPoint(a.scope, func(point core.Point, available bool) {
		if request != state.request || a.window.Closed() || a.ctx.Err() != nil {
			return // A later show or hide superseded this cursor request.
		}
		var cursor *core.Point
		if available {
			cursor = &point
		}
		frame := placePanel(mode, desktop.Monitors(a.scope), cursor, state.saved)
		if !frame.Move {
			a.window.Show()
		} else {
			surface := a.panel.surface
			if size := surface.Env().Window(); size.Width != frame.Width || size.Height != frame.Height {
				desktop.SetWindowFrame(surface, frame)
			}
			// NSGo 0.5 centers a panel below its anchor with a 6pt gap.
			// Show it at the destination in one step, without stealing focus
			// twice or flashing the default position on another display.
			anchor := core.Bounds{Origin: core.Point{X: frame.X, Y: frame.Y - 6}, Size: core.Size{Width: frame.Width}}
			if err := a.window.ShowAt(anchor, core.PlaceBottom); err != nil {
				a.window.Show()
				desktop.SetWindowFrame(surface, frame)
			}
		}
		a.panel.search.Focus()
	})
}

func loadPanelOffset(path string) *panelOffset {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var pos panelOffset
	data, err := io.ReadAll(io.LimitReader(f, 1024))
	if err != nil || len(data) == 1024 || json.Unmarshal(data, &pos) != nil || pos.Display == "" {
		return nil
	}
	return &pos
}

func (a *Application) rememberPosition() {
	state := &a.placement
	state.request++
	if a.config.GetUntracked().Clipboard.Window.Position != settings.PositionRemember || !a.window.Visible() {
		return
	}
	frame := desktop.Frame(a.panel.surface)
	screen := a.panel.surface.Env().Display()
	if !frame.Move || screen.ID == "" {
		return
	}
	base := workArea(screen).Origin
	next := panelOffset{Display: screen.ID, X: frame.X - base.X, Y: frame.Y - base.Y}
	if !state.retry && state.saved != nil && *state.saved == next {
		return
	}
	state.saved, state.loaded, state.retry = &next, true, false
	// Flush off the UI thread. Rapid hide/show cycles must never let an
	// older write complete after a newer one, even during app shutdown.
	previous, done := state.lastWrite, make(chan struct{})
	state.lastWrite = done
	a.jobs.Go(func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		data, err := json.Marshal(next)
		if err == nil {
			err = settings.WriteAtomic(filepath.Join(a.root, "window.json"), data)
		}
		if err != nil {
			a.scope.Post(func() {
				if state.lastWrite == done {
					state.retry = true
				}
			})
		}
	})
}
