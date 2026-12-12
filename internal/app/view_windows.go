// Geometry follows the macOS 2.0 panel and its navigation surface. Windows
// uses a single shaped HWND so both surfaces move and hide atomically.
package app

import (
	"math"
	"time"

	letsicons "github.com/ayangweb/nsgo-iconify/icons/lets-icons"
	"github.com/ayangweb/nsgo-iconify/icons/tabler"
	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

const (
	navHeight   = 42
	navGap      = 10
	panelRadius = 16
)

type colors struct {
	dark                                                                                            bool
	ink, muted, detail, surface, nav, chip, card, lift, line, field, accent, selection, destructive core.Color
}

func palette(cx *core.Scope) colors {
	c := colors{ink: core.RGB(0x1b1c20), muted: core.RGB(0x50535c), detail: core.RGB(0x626570),
		surface: core.RGBA(0xf3f6fc, .68), nav: core.RGBA(0xf6f8fc, .65), chip: core.RGBA(0xffffff, .69),
		card: core.RGBA(0xffffff, .34), lift: core.RGBA(0xffffff, .65), line: core.RGBA(0x191d28, .10), field: core.RGBA(0xffffff, .85),
		accent: core.RGB(0x0066d6), selection: core.RGB(0x0966d7), destructive: core.RGB(0xc72726)}
	if cx.Env().Dark() {
		c = colors{dark: true, ink: core.RGB(0xf5f5f7), muted: core.RGB(0xc2c3ca), detail: core.RGB(0xb8bac4),
			surface: core.RGBA(0x222328, .65), nav: core.RGBA(0x303136, .70), chip: core.RGBA(0xffffff, .18),
			card: core.RGBA(0xffffff, .067), lift: core.RGBA(0xffffff, .13), line: core.RGBA(0xffffff, .12), field: core.RGBA(0xffffff, .09),
			accent: core.RGB(0x61adff), selection: core.RGB(0x095fc6), destructive: core.RGB(0xff726a)}
	}
	if cx.Env().WindowMaterial() == desktop.WindowMaterialNone {
		c.surface, c.nav = core.RGB(0xe9ebf0), core.RGB(0xe5e7ee)
		if c.dark {
			c.surface, c.nav = core.RGB(0x25262a), core.RGB(0x2b2c31)
		}
	}
	return c
}

func glyph(svg *core.SVG, size core.Points, color core.Color) core.Node {
	return core.Icon{SVG: svg, Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), Color: color}}
}

func hint(label string) core.Node {
	return base.Tooltip{Delay: 480 * time.Millisecond, Offset: 6, PopupClass: "rounded-lg px-2 py-1 bg-zinc-800", Children: []core.Node{
		core.Text{Class: "text-xs text-white", Content: label},
	}}
}

func tool(c colors, label string, svg *core.SVG, active func() bool, fn func(core.PressEvent)) core.Node {
	return core.View{Role: core.RoleButton, Label: label, Selected: active, NoFocus: true,
		Class: "items-center justify-center cursor-pointer hover:bg-zinc-500/15 active:bg-zinc-500/25",
		Style: core.Style{Width: core.Pt(26), Height: core.Pt(26), CornerRadius: 7}, Tooltip: hint(label),
		OnPress: fn, Children: []core.Node{core.Icon{SVG: svg, StyleFunc: func() core.Style {
			color := c.muted
			if active != nil && active() {
				color = c.accent
			}
			return core.Style{Width: core.Pt(17), Height: core.Pt(17), Color: color}
		}}},
	}
}

func drag() core.Node {
	return core.View{Class: "flex-1 h-full", Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn}}
}

func (p *panel) shape(cx *core.Scope) {
	type geometry struct {
		hwnd          uintptr
		ratio         float32
		width, height core.Points
	}
	var last geometry
	cx.Effect(func() {
		handle, ok := desktop.NativeWindow(cx)
		if !ok || handle.Kind != desktop.NativeHandleWin32 {
			return
		}
		frame := desktop.Frame(cx)
		p.trackPreview()
		next := geometry{handle.Handle, cx.Env().PixelRatio(), frame.Width, frame.Height}
		if next != last && native.ClipPanel(next.hwnd, next.ratio, navHeight, navGap, panelRadius) {
			last = next
		}
	})
}

func (p *panel) view(cx *core.Scope) core.Node {
	p.shape(cx)
	return core.View{TestID: "history-panel", Class: "flex-1", Children: []core.Node{
		core.Dynamic(func(cx *core.Scope) core.Node {
			c := palette(cx)
			p.app.config.Get()
			return core.View{Class: "flex-1", Style: core.Style{Gap: navGap}, Children: []core.Node{
				p.navigation(c),
				core.View{Class: "flex-1 overflow-hidden", Style: core.Style{Background: c.surface, CornerRadius: panelRadius}, Children: []core.Node{
					p.header(c), p.history(c), p.footerView(c),
				}},
			}}
		}), p.sheetView(),
	}}
}

// Fit labels using the same DirectWrite metrics as the UI. Compact only
// when needed. Never let a long group displace the two fixed collections,
// the add button or the draggable area.
type collectionTab struct {
	title, id string
	favorite  bool
	dot       core.Color
	width     core.Points
}

func fitTabs(width core.Points, tabs []collectionTab, active string) (visible []collectionTab, pad, gap core.Points, overflow bool) {
	const reserved = 12 + 8 + 26 + 5 + 20
	free := max(0, width-reserved)
	pad, gap = 11, 5
	span := func(t collectionTab) core.Points { return 2*pad + 16 + t.width + gap }
	total := core.Points(0)
	for _, t := range tabs {
		total += span(t)
	}
	if total > free {
		pad, gap = 6, 2
		total = 0
		for _, t := range tabs {
			total += span(t)
		}
	}
	if total <= free {
		return tabs, pad, gap, false
	}
	overflow = len(tabs) > 2
	if overflow {
		free -= 26 + gap
	}
	for i, t := range tabs {
		if i < 2 || span(t) <= free {
			visible = append(visible, t)
			free -= span(t)
		} else {
			break
		}
	}
	if active != "" {
		for _, t := range tabs[len(visible):] {
			if t.id != active {
				continue
			}
			for span(t) > free && len(visible) > 2 {
				free += span(visible[len(visible)-1])
				visible = visible[:len(visible)-1]
			}
			if free >= 2*pad+16+gap+18 {
				t.width = min(t.width, free-2*pad-16-gap)
				visible = append(visible, t)
			}
			break
		}
	}
	return
}

func (p *panel) navigation(c colors) core.Node {
	return core.View{Class: "flex-row items-center pl-3 pr-2", Style: core.Style{Height: core.Pt(navHeight), CornerRadius: navHeight / 2, Background: c.nav, Gap: 5},
		Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				tabs := []collectionTab{{title: i18n.T(i18n.PanelAll), dot: core.RGB(0x9899a1)}, {title: i18n.T(i18n.PanelFavorites), favorite: true, dot: core.RGB(0xff375f)}}
				for _, g := range p.groups.Get() {
					tabs = append(tabs, collectionTab{title: g.Name, id: g.ID, dot: core.RGB(0x5856d6)})
				}
				for i := range tabs {
					size := cx.MeasureText(tabs[i].title, core.Font{Size: 13, Weight: 500})
					tabs[i].width = min(132, core.Points(math.Ceil(float64(size.Width)))+1)
				}
				width := cx.Env().Window().Width
				if width <= 0 {
					width = 420
				}
				visible, pad, gap, more := fitTabs(width, tabs, p.group.Get())
				var items []core.Node
				for _, tab := range visible {
					items = append(items, p.capsule(c, tab, pad))
				}
				if more {
					items = append(items, tool(c, tr("所有分组", "All Groups"), tabler.Dots(), nil, p.groupsMenu))
				}
				return core.View{Class: "flex-row items-center", Style: core.Style{Gap: gap}, Children: items}
			}),
			drag(),
			tool(c, i18n.T(i18n.PanelNewGroup), tabler.Plus(), nil, func(core.PressEvent) { p.editGroup("", "") }),
		}}
}

func (p *panel) capsule(c colors, tab collectionTab, pad core.Points) core.Node {
	title, id, fav, dot := tab.title, tab.id, tab.favorite, tab.dot
	active := func() bool { return p.favorite.Get() == fav && p.group.Get() == id }
	v := core.View{Class: "flex-row items-center justify-center cursor-pointer hover:bg-zinc-500/10",
		NoFocus: true, Role: core.RoleButton, Label: title, Selected: active,
		StyleFunc: func() core.Style {
			s := core.Style{Height: core.Pt(30), CornerRadius: 15, Gap: 6, Padding: core.Edges{Left: pad, Right: pad}}
			if active() {
				s.Background = c.chip
			}
			return s
		},
		OnPress: func(core.PressEvent) { p.collection(id, fav) },
		Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), CornerRadius: 5, Background: dot}},
			core.Text{Content: title, MaxLines: 1, EllipsizeMode: core.EllipsizeTail, StyleFunc: func() core.Style {
				s := core.Style{FontSize: 13, Color: c.muted}
				if id != "" {
					s.MaxWidth = core.Pt(tab.width)
				}
				if active() {
					s.Color = c.ink
					s.FontWeight = 500
				}
				return s
			}},
		},
	}
	if id != "" {
		v.Tooltip = hint(title)
		v.OnContextMenu = func(e core.ContextMenuEvent) { p.groupMenu(id, title, e.PagePosition) }
	}
	return v
}

func (p *panel) header(c colors) core.Node {
	input := base.Input{Ref: &p.search, Class: "flex-1 h-full", AutoFocus: true, Value: p.query.Get,
		Placeholder: i18n.T(i18n.PanelSearchPlaceholder), Label: i18n.T(i18n.PanelSearchPlaceholder), MaxLength: 256,
		Style:    core.Style{FontSize: 14, Color: c.ink, CaretColor: c.accent, PlaceholderColor: c.muted},
		OnChange: p.searchFor, OnSubmit: func(string) { p.action(p.current(), "paste") }}
	return core.View{Class: "flex-row items-center pl-4 pr-2.5", Style: core.Style{Height: core.Pt(45), Gap: 2}, Children: []core.Node{
		input,
		core.Show{When: func() bool { return p.query.Get() != "" }, Then: func(*core.Scope) core.Node {
			return tool(c, tr("清空搜索", "Clear Search"), tabler.CircleX(), nil, func(core.PressEvent) { p.searchFor(""); p.search.Focus() })
		}},
		tool(c, i18n.T(i18n.PanelClearHistory), tabler.Trash(), nil, func(core.PressEvent) { p.confirmClear() }),
		tool(c, i18n.T(i18n.PanelFilter), tabler.Filter(), func() bool { return p.filter.Get() != "" }, p.filterMenu),
		tool(c, tr("设置", "Settings"), tabler.Settings(), nil, func(core.PressEvent) { p.app.showPreferences() }),
		core.Dynamic(func(*core.Scope) core.Node {
			svg := letsicons.Pin()
			if p.pinned.Get() {
				svg = letsicons.PinFill()
			}
			return tool(c, i18n.T(i18n.PanelPinWindow), svg, p.pinned.Get, func(core.PressEvent) { p.pinned.Set(!p.pinned.Get()) })
		}),
	}}
}

func (p *panel) history(c colors) core.Node {
	return core.List{Ref: &p.list, TestID: "history-list", Class: "flex-1", Gap: 10, EstimatedSize: 56,
		Count: func() int { return len(p.page.Get().Items) },
		Key:   func(i int) any { return p.page.Get().Items[i].ID },
		Row: func(cx *core.Scope, row core.ListRow) core.Node {
			return core.Dynamic(func(cx *core.Scope) core.Node {
				items, i := p.page.Get().Items, row.Index()
				if i < 0 || i >= len(items) {
					return core.View{}
				}
				// A List recycles its mounted views. Key anchors by the current
				// record, and never retain a ref after that row is unmounted.
				item := items[i]
				ref := &core.Ref{}
				p.rows[item.ID] = ref
				cx.Cleanup(func() {
					if p.rows[item.ID] == ref {
						delete(p.rows, item.ID)
					}
				})
				return core.View{Ref: ref, OnLayout: func(core.Bounds) { p.trackPreview() }, Children: []core.Node{p.row(c, item, i)}}
			})
		},
		Empty: p.empty(c), OnLoadMore: p.more, LoadMoreThreshold: 1,
		OnScroll: func(core.ScrollEvent) { p.trackPreview() },
		OnViewableItemsChange: func(rows core.ViewableItems) {
			p.trackPreview()
			if n := len(rows.Viewable); n > 0 {
				p.first = rows.Viewable[0].Index
				p.last = rows.Viewable[n-1].Index
			}
		},
	}
}

func (p *panel) footerView(c colors) core.Node {
	return core.View{Class: "flex-row items-center pl-3.5 pr-2.5", Style: core.Style{Height: core.Pt(34)},
		Children: []core.Node{
			core.View{Class: "flex-1 h-full justify-center", Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn}, Children: []core.Node{
				core.Text{Role: core.RoleStatus, ContentFunc: p.footer, MaxLines: 1, Style: core.Style{FontSize: 12, Color: c.detail}},
			}},
			tool(c, i18n.T(i18n.PanelShortcutsTitle)+" · Ctrl+K", tabler.Keyboard(), nil, func(core.PressEvent) { p.showKeys() }),
		}}
}
