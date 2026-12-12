package app

import (
	"context"
	"fmt"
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
	return &panel{cx: cx, app: a, query: core.NewSignal(cx, ""), filter: core.NewSignal(cx, ""),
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
		if active && !p.pinned.Get() && win.Visible() {
			win.Hide()
		}
		active = false
	})
	bind := func(key string, fn func()) { cx.OnKeyWith(key, core.KeyOptions{When: core.KeyAlways}, fn) }
	bind("escape", func() {
		if p.query.Get() != "" {
			p.searchFor("")
		} else {
			win.Hide()
		}
	})
	bind("ctrl+f", p.search.Focus)
	bind("ctrl+k", p.search.Focus)
	bind("ctrl+d", func() { p.action(p.current(), "favorite") })
	bind("ctrl+p", func() { p.action(p.current(), "pin") })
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
	p.stopStatus = p.cx.AfterFunc(3*time.Second, func() { p.status.Set("") })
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
	i := max(0, min(n-1, p.selected.Get()+delta))
	p.selected.Set(i)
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
	p.interrupt()
	p.loading.Set(true)
	p.stopSearch = p.cx.AfterFunc(85*time.Millisecond, func() { p.reload(false) })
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
	q := database.Query{Keyword: p.query.Get(), Filter: p.filter.Get(), Limit: pageSize}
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
				p.notice("无法读取历史记录")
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
			p.page.Set(&next)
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
	if action == "paste" || action == "plain" || action == "copy" {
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
		case "delete":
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
		p.notice("面板尚未就绪")
		return
	}
	target := native.Previous()
	before := native.Sequence()
	p.writing = true
	p.app.jobs.Go(func() {
		data, err := p.app.store.Restore(p.app.ctx, id, action == "plain")
		var seq uint32
		if err == nil && p.app.ctx.Err() == nil {
			seq, err = native.Write(handle.Handle, data, before)
		}
		pasted := false
		if err == nil && action != "copy" && p.app.ctx.Err() == nil {
			pasted = target.Paste(handle.Handle, seq)
		}
		p.cx.Post(func() {
			p.writing = false
			switch {
			case err != nil:
				p.notice(friendly(err))
			case action == "copy":
				p.notice("已复制")
			case !pasted:
				p.notice("已复制，请在目标窗口手动粘贴")
			case !p.pinned.Get():
				p.app.window.Hide()
			}
		})
	})
}

func (p *panel) footer() string {
	if text := p.status.Get(); text != "" {
		return text
	}
	if p.loading.Get() {
		return "正在查找…"
	}
	return fmt.Sprintf("共 %d 项", p.page.Get().Total)
}
