package app

import (
	"context"
	"fmt"
	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/haoch1/EcoPaste/internal/presentation"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

const pageSize = 60

// All panel state and signals are confined to the NSGo event loop.
// Workers only receive snapshots, then post their results back to it.
type panel struct {
	group                        *core.Signal[string]
	groups                       *core.Signal[[]database.Group]
	match                        *regexp.Regexp
	clock                        *core.Signal[time.Time]
	sheet                        *core.Signal[*prompt]
	preview                      *desktop.Window
	previewScope                 *core.Scope
	previewing, placingPreview   bool
	previewAnchor                core.Bounds
	rows                         map[string]*core.Ref
	cancelPreview                context.CancelFunc
	previewValue                 *core.Signal[*previewContent]
	previewRequest, groupRequest uint64
	menus                        int
	surface                      *core.Scope
	cx                           *core.Scope
	app                          *Application
	search, list                 core.Ref
	query, filter, hover, status *core.Signal[string]
	favorite, pinned, loading    *core.Signal[bool]
	page                         *core.Signal[*database.Page]
	selected                     *core.Signal[int]
	first, last                  int
	stopSearch, stopStatus       func() bool
	cancelQuery                  context.CancelFunc
	request                      uint64
	paging, writing              bool
}

func newPanel(cx *core.Scope, a *Application) *panel {
	return &panel{cx: cx, app: a, rows: make(map[string]*core.Ref), clock: core.NewSignal(cx, time.Now()),
		group: core.NewSignal(cx, ""), groups: core.NewSignalFunc(cx, []database.Group{}, nil),
		sheet: core.NewSignal(cx, (*prompt)(nil)), previewValue: core.NewSignal(cx, (*previewContent)(nil)), query: core.NewSignal(cx, ""), filter: core.NewSignal(cx, ""),
		favorite: core.NewSignal(cx, false), pinned: core.NewSignal(cx, false),
		hover: core.NewSignal(cx, ""), status: core.NewSignal(cx, ""), loading: core.NewSignal(cx, true),
		page: core.NewSignal(cx, &database.Page{}), selected: core.NewSignal(cx, 0)}
}

func (p *panel) render(cx *core.Scope) core.Node {
	p.surface = cx
	win := desktop.CurrentWindow(cx)
	active := false
	cx.Effect(func() {
		focused := cx.Env().Lifecycle() == core.LifecycleActive
		if focused {
			active = true
			return
		}
		if active && !p.pinned.Get() && p.menus == 0 && win.Visible() {
			p.hide()
		}
		active = false
	})
	bind := func(key string, fn func()) { cx.OnKeyWith(key, core.KeyOptions{When: core.KeyAlways}, fn) }
	bind("escape", func() {
		switch {
		case p.sheet.Get() != nil:
			p.dismiss()
		case p.previewing:
			p.closePreview()
		case p.query.Get() != "":
			p.searchFor("")
		default:
			p.hide()
		}
	})
	bind("ctrl+f", p.search.Focus)
	bind("ctrl+k", p.showKeys)
	bind("ctrl+o", func() { p.action(p.current(), "open") })
	bind("ctrl+m", func() { p.editNote(p.current()) })
	bind("ctrl+n", func() { p.editGroup("", "") })
	bind("ctrl+p", func() { p.pinned.Set(!p.pinned.Get()) })
	bind("ctrl+space", p.togglePreview)
	// Leave the space bar available to the IME and multi-word queries.
	cx.Effect(func() {
		if p.query.Get() == "" {
			bind("space", p.togglePreview)
			bind("ctrl+c", func() { p.action(p.current(), "copy") })
			bind("delete", func() { p.action(p.current(), "delete") })
		}
	})
	for i := 0; i < 10; i++ {
		bind("ctrl+"+strconv.Itoa((i+1)%10), func() {
			index := p.first + i
			items := p.page.Get().Items
			if index >= 0 && index < len(items) && index <= p.last {
				p.action(items[index].ID, "paste")
			}
		})
	}
	bind("ctrl+d", func() { p.action(p.current(), "favorite") })
	bind("ctrl+t", func() { p.action(p.current(), "pin") })
	bind("ctrl+delete", func() { p.action(p.current(), "delete") })
	bind("shift+enter", func() { p.action(p.current(), "plain") })
	cx.OnKey("enter", func() { p.action(p.current(), "paste") })
	for key, delta := range map[string]int{"up": -1, "down": 1, "pageup": -5, "pagedown": 5} {
		cx.OnKeyWith(key, core.KeyOptions{When: core.KeyAlways, Repeat: true}, func() { p.move(delta) })
	}
	return p.view(cx)
}

func (p *panel) notice(text string) {
	if p.stopStatus != nil {
		p.stopStatus()
	}
	p.status.Set(text)
	p.cx.Post(func() {
		if p.status.Get() != text {
			return
		}
		if p.stopStatus != nil {
			p.stopStatus()
		}
		p.stopStatus = p.cx.AfterFunc(3*time.Second, func() { p.status.Set("") })
	})
}

func (p *panel) current() string {
	i, items := p.selected.Get(), p.page.Get().Items
	if i < 0 || i >= len(items) || p.loading.Get() {
		return ""
	}
	return items[i].ID
}

func (p *panel) move(delta int) {
	if p.loading.Get() {
		return
	}
	n := len(p.page.Get().Items)
	if n == 0 {
		return
	}
	i := presentation.NextRowIndex(p.selected.Get(), delta, n)
	p.selectRow(i)
	if i <= p.first || i >= p.last {
		edge := float32(0)
		if delta > 0 {
			edge = 1
		}
		p.list.ScrollToIndexAt(i, edge, 0, false)
	}
	if i+8 >= n {
		p.more()
	}
}

func (p *panel) searchFor(s string) {
	if p.query.Get() == s {
		return
	}
	p.query.Set(s)
	p.closePreview()
	p.interrupt()
	p.loading.Set(true)
	// The clear button disappears with its query. A timer owned by that
	// button would be cancelled during unmount and leave the panel loading.
	if s == "" {
		p.reload(false)
		return
	}
	generation := p.request
	p.cx.Post(func() {
		if generation == p.request {
			p.stopSearch = p.cx.AfterFunc(85*time.Millisecond, func() { p.reload(false) })
		}
	})
}

func (p *panel) interrupt() {
	p.request++
	if p.cancelQuery != nil {
		p.cancelQuery()
		p.cancelQuery = nil
	}
	if p.stopSearch != nil {
		p.stopSearch()
		p.stopSearch = nil
	}
	p.paging = false
}

func (p *panel) reload(keep bool) {
	p.interrupt()
	p.hover.Set("")
	if !keep {
		p.closePreview()
	}
	if !keep {
		p.selected.Set(0)
		p.loading.Set(true)
	}
	p.fetch(false, keep)
}

func (p *panel) more() {
	if !p.loading.Get() && !p.paging && p.page.Get().HasMore {
		p.fetch(true, true)
	}
}

func (p *panel) fetch(more, keep bool) {
	previous := p.page.Get()
	index, id := p.selected.Get(), p.current()
	q := database.Query{Keyword: p.query.Get(), Filter: p.filter.Get(), Limit: pageSize, Sort: database.Sort(p.app.config.GetUntracked().Clipboard.Content.Sort)}
	if group := p.group.Get(); group != "" {
		q.GroupID = &group
	}
	if p.favorite.Get() {
		only := true
		q.Favorite = &only
	}
	p.paging = true
	if more {
		q.Offset = len(previous.Items)
	} else if keep {
		q.Limit = max(pageSize, index+10)
	}
	ctx, cancel := context.WithCancel(p.app.ctx)
	p.cancelQuery = cancel
	token := p.request
	p.app.jobs.Go(func() {
		defer cancel()
		next, err := p.app.store.DB.Page(ctx, q)
		if ctx.Err() != nil {
			return
		}
		p.cx.Post(func() {
			if token != p.request {
				return
			}
			p.paging = false
			p.loading.Set(false)
			if err != nil {
				if !more {
					p.page.Set(&database.Page{})
				}
				p.notice(tr("无法读取历史记录", "Could not load history"))
				return
			}
			if more {
				next.Items = append(previous.Items, next.Items...)
			} else {
				selected := 0
				if keep {
					selected = max(0, min(index, len(next.Items)-1))
					for i := range next.Items {
						if next.Items[i].ID == id {
							selected = i
							break
						}
					}
				}
				p.selected.Set(selected)
			}
			if !more {
				p.match = nil
				if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
					p.match, _ = regexp.Compile("(?i)" + regexp.QuoteMeta(keyword))
				}
			}
			p.page.Set(&next)
			if !more && p.previewing {
				p.updatePreview()
			}
			if !more && len(next.Items) > 0 {
				if !keep {
					p.list.ScrollToIndex(0, false)
				} else if i := p.selected.Get(); i < p.first || i > p.last {
					p.list.ScrollToIndexAt(i, 0.5, 0, false)
				}
			}
		})
	})
}

func (p *panel) action(id, action string) {
	if id == "" || p.loading.Get() {
		return
	}
	if action == "delete" {
		for _, item := range p.page.Get().Items {
			if item.ID == id && item.IsFavorite {
				p.notice(i18n.T(i18n.ErrorDeleteFavorite))
				return
			}
			if item.ID == id && item.IsPinned {
				p.notice(i18n.T(i18n.ErrorDeletePinned))
				return
			}
		}
		if p.app.config.GetUntracked().Clipboard.Content.ConfirmDelete {
			p.confirmDelete(id)
			return
		}
	}
	if action == "open" {
		p.openItem(id)
		return
	}
	if action == "paste" || action == "plain" || action == "copy" || action == "copyPlain" {
		p.write(id, action)
		return
	}
	ctx, store := p.app.ctx, p.app.store
	p.app.jobs.Go(func() {
		var err error
		switch action {
		case "favorite":
			_, err = store.DB.ToggleFavorite(ctx, id)
		case "pin":
			_, err = store.DB.TogglePinned(ctx, id)
		case "delete", "confirmedDelete":
			err = store.Delete(ctx, id)
		}
		p.cx.Post(func() {
			if err != nil {
				p.notice(friendly(err))
			}
			p.reload(true)
		})
	})
}

func (p *panel) write(id, action string) {
	if p.writing {
		return
	}
	handle, ok := p.app.window.NativeHandle()
	if !ok {
		p.notice(tr("面板尚未就绪", "The panel is not ready"))
		return
	}
	target := native.Previous()
	before := native.Sequence()
	p.writing = true
	cfg := p.app.config.GetUntracked().Clipboard.Content
	copying := action == "copy" || action == "copyPlain"
	plain := action == "plain" || action == "copyPlain"
	if cfg.CopyPlain && action == "copy" {
		for _, item := range p.page.Get().Items {
			if item.ID == id {
				plain = item.Kind == database.KindText
				break
			}
		}
	}
	p.app.jobs.Go(func() {
		data, err := p.app.store.Restore(p.app.ctx, id, plain)
		var seq uint32
		if err == nil && p.app.ctx.Err() == nil {
			seq, err = native.Write(handle.Handle, data, before)
		}
		pasted := false
		if err == nil && !copying && p.app.ctx.Err() == nil {
			pasted = target.Paste(handle.Handle, seq)
		}
		p.cx.Post(func() {
			p.writing = false
			switch {
			case err != nil:
				p.notice(friendly(err))
			case copying:
				p.notice(tr("已复制", "Copied"))
				if cfg.CopyThenHideWindow && !p.pinned.Get() {
					p.hide()
				}
			case !pasted:
				p.notice(tr("已复制，请在目标窗口手动粘贴", "Copied. Paste in the destination window."))
			case !p.pinned.Get():
				p.hide()
			}
		})
	})
}

func (p *panel) footer() string {
	if text := p.status.Get(); text != "" {
		return text
	}
	if p.loading.Get() {
		return i18n.T(i18n.PanelLoading)
	}
	count := i18n.Tf(i18n.PanelCount, p.page.Get().Total)
	if f := p.filter.Get(); f != "" {
		for _, option := range filters() {
			if option.kind == f {
				return fmt.Sprintf("%s · %s", option.label, count)
			}
		}
	}
	return count
}

func (p *panel) hide() {
	p.dismiss()
	p.closePreview()
	p.interrupt()
	p.app.rememberPosition()
	p.app.window.Hide()
	if p.app.config.GetUntracked().Clipboard.Search.ClearOnHide {
		p.query.Set("")
	}
}

func (p *panel) selectRow(index int) {
	if p.selected.Get() != index {
		p.selected.Set(index)
		if p.previewing {
			p.updatePreview()
		}
	}
}
func (p *panel) collection(group string, fav bool) {
	if group == p.group.Get() && fav == p.favorite.Get() {
		return
	}
	p.favorite.Set(fav)
	p.group.Set(group)
	p.reload(false)
}
func (p *panel) refreshGroups() {
	p.groupRequest++
	req := p.groupRequest
	p.app.jobs.Go(func() {
		groups, err := p.app.store.DB.ListGroups(p.app.ctx)
		p.cx.Post(func() {
			if req != p.groupRequest {
				return
			}
			if err != nil {
				p.notice(friendly(err))
				return
			}
			p.groups.Set(groups)
			if id := p.group.Get(); id != "" {
				for _, g := range groups {
					if g.ID == id {
						return
					}
				}
				p.collection("", false)
			}
		})
	})
}
