// Geometry follows the macOS 2.0 panel and its navigation surface. Windows
// uses a single shaped HWND so both surfaces move and hide atomically.
package app

import (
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
		surface: core.RGBA(0xeceef4, .58), nav: core.RGBA(0xedeff6, .6), chip: core.RGBA(0xffffff, .74),
		card: core.RGBA(0xffffff, .45), lift: core.RGBA(0xffffff, .76), line: core.RGBA(0x191d28, .10), field: core.RGBA(0xffffff, .85),
		accent: core.RGB(0x0068d9), selection: core.RGB(0x0966d7), destructive: core.RGB(0xc72726)}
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

func (p *panel) navigation(c colors) core.Node {
	return core.View{Class: "flex-row items-center pl-3 pr-2", Style: core.Style{Height: core.Pt(navHeight), CornerRadius: navHeight / 2, Background: c.nav, Gap: 5},
		Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				items := []core.Node{
					p.capsule(c, i18n.T(i18n.PanelAll), "", false, core.RGB(0x9899a1)),
					p.capsule(c, i18n.T(i18n.PanelFavorites), "", true, core.RGB(0xff375f)),
				}
				groups := p.groups.Get()
				// Reserve the last slot for the chosen collection when it is off the bar.
				available := 2
				if p.surface.Env().WindowFrame().Width < 385 || i18n.Current() == i18n.LanguageEnUS {
					available = 1
				}
				for i := 0; i < min(len(groups), available); i++ {
					g := groups[i]
					if i == available-1 && len(groups) > available {
						for _, candidate := range groups[i:] {
							if candidate.ID == p.group.Get() {
								g = candidate
								break
							}
						}
					}
					items = append(items, p.capsule(c, g.Name, g.ID, false, core.RGB(0x6456cb)))
				}
				if len(groups) > available {
					items = append(items, tool(c, tr("所有分组", "All Groups"), tabler.Dots(), nil, p.groupsMenu))
				}
				return core.View{Class: "flex-row items-center", Style: core.Style{Gap: 5}, Children: items}
			}),
			drag(),
			tool(c, i18n.T(i18n.PanelNewGroup), tabler.Plus(), nil, func(core.PressEvent) { p.editGroup("", "") }),
		},
	}
}

func (p *panel) capsule(c colors, title, id string, fav bool, dot core.Color) core.Node {
	active := func() bool { return p.favorite.Get() == fav && p.group.Get() == id }
	v := core.View{Class: "flex-row items-center justify-center cursor-pointer hover:bg-zinc-500/10",
		NoFocus: true, Role: core.RoleButton, Label: title, Selected: active,
		StyleFunc: func() core.Style {
			s := core.Style{Height: core.Pt(30), CornerRadius: 15, Gap: 6, Padding: core.Edges{Left: 11, Right: 11}}
			if active() {
				s.Background = c.chip
			}
			return s
		},
		OnPress: func(core.PressEvent) { p.collection(id, fav) },
		Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), CornerRadius: 5, Background: dot}},
			core.Text{Content: title, MaxLines: 1, StyleFunc: func() core.Style {
				s := core.Style{FontSize: 13, Color: c.muted}
				if id != "" {
					s.MaxWidth = core.Pt(46)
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
	return core.List{Ref: &p.list, Class: "flex-1", Gap: 10, EstimatedSize: 56,
		Count: func() int { return len(p.page.Get().Items) },
		Key:   func(i int) any { return p.page.Get().Items[i].ID },
		Row: func(cx *core.Scope, row core.ListRow) core.Node {
			return core.Dynamic(func(cx *core.Scope) core.Node {
				items, i := p.page.Get().Items, row.Index()
				if i < 0 || i >= len(items) {
					return core.View{}
				}
				return p.row(c, items[i], i)
			})
		},
		Empty: p.empty(c), OnLoadMore: p.more, LoadMoreThreshold: 1,
		OnViewableItemsChange: func(rows core.ViewableItems) {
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
