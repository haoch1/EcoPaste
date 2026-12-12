package app

import (
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

var (
	ink   = core.RGB(0x172238)
	muted = core.RGB(0x596579)
	blue  = core.RGB(0x1677ff)
	white = core.RGB(0xffffff)
	line  = core.RGBA(0x40536b, 0.13)
)

func icon(svg *core.SVG, size core.Points, color core.Color) core.Node {
	return core.Icon{SVG: svg, Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), Color: color}}
}

func button(label string, svg *core.SVG, selected func() bool, click func()) core.Node {
	normal := muted
	if label == "删除记录" {
		normal = core.RGB(0xd14444)
	}
	size, glyph := core.Points(30), core.Points(17)
	if selected == nil {
		size, glyph = 24, 15
	}
	return core.View{
		Role: core.RoleButton, Label: label, NoFocus: true,
		Class: "items-center justify-center cursor-pointer hover:bg-slate-200/70 active:bg-slate-300/70",
		StyleFunc: func() core.Style {
			s := core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: 8}
			if selected != nil && selected() {
				s.Background = blue
			}
			return s
		},
		OnPress: func(core.PressEvent) { click() },
		Tooltip: base.Tooltip{Delay: 420 * time.Millisecond, Offset: 5, PopupClass: "rounded-md px-2 py-1 bg-slate-800", Children: []core.Node{core.Text{Class: "text-xs text-white", Content: label}}},
		Children: []core.Node{core.Icon{SVG: svg, StyleFunc: func() core.Style {
			color := normal
			if selected != nil && selected() {
				color = white
			}
			return core.Style{Width: core.Pt(glyph), Height: core.Pt(glyph), Color: color}
		}}},
	}
}

func (p *panel) view(cx *core.Scope) core.Node {
	// One material for the whole surface, including the header and count.
	return core.View{Class: "flex-1 overflow-hidden",
		StyleFunc: func() core.Style {
			tint := core.RGBA(0xf5f8fe, 0.63)
			if cx.Env().WindowMaterial() == desktop.WindowMaterialNone {
				tint = core.RGB(0xf3f6fb)
			}
			return core.Style{Background: tint}
		},
		Children: []core.Node{
			p.header(),
			core.List{
				Ref: &p.list, Class: "flex-1", Gap: 8, EstimatedSize: 74,
				Count: func() int { return len(p.page.Get().Items) },
				Key:   func(i int) any { return p.page.Get().Items[i].ID },
				Row: func(cx *core.Scope, row core.ListRow) core.Node {
					// NSGo recycles cells. Always look up the current item before binding actions.
					return core.Dynamic(func(cx *core.Scope) core.Node {
						items, i := p.page.Get().Items, row.Index()
						if i < 0 || i >= len(items) {
							return core.View{}
						}
						return p.card(items[i], i)
					})
				},
				Empty: p.empty(), OnLoadMore: p.more, LoadMoreThreshold: 1,
				OnViewableItemsChange: func(rows core.ViewableItems) {
					if n := len(rows.Viewable); n > 0 {
						p.first = rows.Viewable[0].Index
						p.last = rows.Viewable[n-1].Index
					}
				},
			},
			core.View{Class: "h-8 px-4 justify-center", Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
				Children: []core.Node{core.Text{Style: core.Style{FontSize: 12, Color: muted}, ContentFunc: p.footer, MaxLines: 1}}},
		}}
}

func (p *panel) empty() core.Node {
	return core.View{Class: "items-center justify-center gap-3", Style: core.Style{Height: core.Pt(310)},
		Children: []core.Node{
			icon(lucide.ClipboardList(), 32, core.RGB(0x8595af)),
			core.Text{Style: core.Style{FontSize: 14, Color: muted}, ContentFunc: func() string {
				switch {
				case p.loading.Get():
					return "正在读取…"
				case p.query.Get() != "":
					return "没有匹配的记录"
				case p.filter.Get() != "":
					return "当前分类暂无记录"
				case p.favorite.Get():
					return "暂无收藏"
				default:
					return "复制后，内容会显示在这里"
				}
			}},
		}}
}

func (p *panel) header() core.Node {
	input := base.Input{Ref: &p.search, Class: "flex-1 h-full", AutoFocus: true, Value: p.query.Get,
		Placeholder: "搜索剪贴板...", Label: "搜索剪贴板", MaxLength: 256,
		Style:    core.Style{FontSize: 14, Color: ink, CaretColor: blue, PlaceholderColor: core.RGB(0x7b879b)},
		OnChange: p.searchFor, OnSubmit: func(string) { p.action(p.current(), "paste") },
	}
	field := core.View{Class: "flex-1 flex-row items-center gap-2 px-2.5", Style: core.Style{
		Height: core.Pt(36), Background: core.RGBA(0xffffff, 0.82), BorderWidth: 1, BorderColor: line, CornerRadius: 10,
	}, Children: []core.Node{
		icon(lucide.Search(), 16, muted), input,
		core.Show{When: func() bool { return p.query.Get() != "" }, Then: func(*core.Scope) core.Node {
			return button("清空搜索", lucide.X(), nil, func() { p.searchFor(""); p.search.Focus() })
		}},
	}}
	switchScope := func(fav bool) {
		if p.favorite.Get() != fav {
			p.favorite.Set(fav)
			p.reload(false)
		}
	}
	filters := []core.Node{
		button("历史", lucide.Grid2x2(), func() bool { return !p.favorite.Get() }, func() { switchScope(false) }),
		button("收藏", lucide.Star(), p.favorite.Get, func() { switchScope(true) }),
		core.View{Class: "mx-1", Style: core.Style{Width: core.Pt(1), Height: core.Pt(16), Background: line}},
	}
	for _, f := range []struct {
		name, kind string
		svg        *core.SVG
	}{
		{"文本", "text", lucide.FileText()}, {"图片", "image", lucide.Image()}, {"文件", "files", lucide.Folder()},
	} {
		active := func() bool { return p.filter.Get() == f.kind }
		filters = append(filters, button(f.name, f.svg, active, func() {
			if active() {
				p.filter.Set("")
			} else {
				p.filter.Set(f.kind)
			}
			p.reload(false)
		}))
	}
	filters = append(filters, core.View{Class: "flex-1 h-full", Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn}})
	return core.View{Class: "px-3 pt-3 pb-2 gap-2", Children: []core.Node{
		core.View{Class: "flex-row items-center gap-2.5", Children: []core.Node{
			core.View{Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn}, Children: []core.Node{
				core.Image{Class: "size-7", Label: "EcoPaste", Source: core.ImageSource{Data: p.app.icon}, ResizeMode: core.Contain},
			}},
			field,
			button("固定窗口", lucide.Pin(), p.pinned.Get, func() { p.pinned.Set(!p.pinned.Get()) }),
		}},
		core.View{Class: "flex-row items-center gap-1.5 h-8", Children: filters},
	}}
}

func kind(item database.Item) (string, *core.SVG) {
	switch item.Kind {
	case database.KindFiles:
		return "文件", lucide.Folder()
	case database.KindImage:
		return "图片", lucide.Image()
	}
	if item.SubKind != nil {
		switch *item.SubKind {
		case database.SubHTML:
			return "HTML", lucide.CodeXml()
		case database.SubRTF:
			return "富文本", lucide.FileText()
		case database.SubURL:
			return "链接", lucide.Link2()
		case database.SubEmail:
			return "邮箱", lucide.Mail()
		case database.SubPath:
			return "路径", lucide.Folder()
		case database.SubColor:
			return "色值", lucide.Palette()
		}
	}
	return "文本", lucide.FileText()
}

func stamp(t, now time.Time) string {
	t = t.In(now.Location())
	if t.Year() != now.Year() {
		return t.Format("2006-01-02 15:04")
	}
	if t.YearDay() != now.YearDay() {
		return t.Format("01-02 15:04")
	}
	return t.Format("15:04")
}

func sourceIcon(item database.Item, fallback *core.SVG) core.Node {
	if item.SourceAppIcon != nil && len(*item.SourceAppIcon) < 32768 {
		if data, err := base64.StdEncoding.DecodeString(*item.SourceAppIcon); err == nil && len(data) > 0 {
			return core.Image{Class: "size-4", Source: core.ImageSource{Data: data}, ResizeMode: core.Contain}
		}
	}
	return icon(fallback, 15, muted)
}

func (p *panel) card(item database.Item, i int) core.Node {
	label, svg := kind(item)
	name := item.ID
	hover := func() bool { return p.hover.Get() == name }
	controls := core.Show{When: hover, Then: func(*core.Scope) core.Node {
		fav, pin := "收藏记录", "置顶记录"
		if item.IsFavorite {
			fav = "取消收藏"
		}
		if item.IsPinned {
			pin = "取消置顶"
		}
		return core.View{Class: "flex-row items-center gap-0.5", Children: []core.Node{
			button("复制", lucide.Copy(), nil, func() { p.action(name, "copy") }),
			button(fav, lucide.Star(), nil, func() { p.action(name, "favorite") }),
			button(pin, lucide.Pin(), nil, func() { p.action(name, "pin") }),
			button("删除记录", lucide.Trash(), nil, func() { p.action(name, "delete") }),
		}}
	}, Else: func(*core.Scope) core.Node {
		var icons []core.Node
		if item.IsFavorite {
			icons = append(icons, icon(lucide.Star(), 13, core.RGB(0xc07803)))
		}
		if item.IsPinned {
			icons = append(icons, icon(lucide.Pin(), 13, blue))
		}
		return core.View{Class: "flex-row items-center gap-1", Children: icons}
	}}
	info := core.View{Class: "flex-row items-center gap-1.5 h-6", Children: []core.Node{
		sourceIcon(item, svg),
		core.Text{Content: label, Style: core.Style{Color: muted, FontSize: 12}},
		core.View{Class: "flex-1"}, controls,
		core.Text{Content: stamp(item.UpdatedAt, time.Now()), Style: core.Style{Color: muted, FontSize: 12}},
	}}
	return core.View{Class: "px-3", Children: []core.Node{
		core.View{Class: "px-3 py-2 gap-1", StyleFunc: func() core.Style {
			s := core.Style{BorderWidth: 1, CornerRadius: 12, BorderColor: line, Background: core.RGBA(0xffffff, 0.8)}
			if p.selected.Get() == i {
				s.Background = core.RGBA(0xe6f4ff, 0.95)
				s.BorderColor = blue
			} else if hover() {
				s.Background = white
				s.BorderColor = core.RGBA(0x1677ff, 0.4)
			}
			return s
		},
			OnMouseEnter: func(core.MouseEvent) { p.hover.Set(name) },
			OnMouseLeave: func(core.MouseEvent) {
				if hover() {
					p.hover.Set("")
				}
			},
			NoFocus: true, OnPress: func(e core.PressEvent) {
				p.selected.Set(i)
				if e.Clicks >= 2 {
					p.action(name, "paste")
				}
			},
			Children: []core.Node{info, p.body(item)},
		},
	}}
}

func (p *panel) body(item database.Item) core.Node {
	if item.Kind == database.KindImage && item.Width != nil && item.Height != nil && *item.Width > 0 && *item.Height > 0 {
		w, h := float64(*item.Width), float64(*item.Height)
		ratio := min(1.0, 238/w, 112/h)
		return core.View{Class: "flex-row py-1", Children: []core.Node{core.Image{
			Style:  core.Style{Width: core.Pt(core.Points(max(1, w*ratio))), Height: core.Pt(core.Points(max(1, h*ratio))), CornerRadius: 7},
			Source: core.Src(p.app.store.Thumbnail(item.Content)), ResizeMode: core.Contain, Label: "图片缩略图",
		}}}
	}
	text := ""
	if item.Summary != nil {
		text = *item.Summary
	}
	color := ink
	var parts []core.Node
	if item.SubKind != nil {
		switch *item.SubKind {
		case database.SubURL, database.SubEmail:
			color = core.RGB(0x1066d7)
		case database.SubColor:
			if c, ok := swatch(text); ok {
				parts = append(parts, core.View{Class: "size-5", Style: core.Style{CornerRadius: 5, Background: c, BorderColor: line, BorderWidth: 1}})
			}
		}
	}
	parts = append(parts, core.Text{Class: "flex-1", Content: text, MaxLines: 2, EllipsizeMode: core.EllipsizeTail,
		Style: core.Style{FontSize: 15, LineHeight: 22, Color: color}})
	return core.View{Class: "flex-row items-center gap-2", Children: parts}
}

func swatch(text string) (core.Color, bool) {
	if !strings.HasPrefix(text, "#") {
		return core.Color(0), false
	}
	hex := text[1:]
	if len(hex) == 3 || len(hex) == 4 {
		hex = strings.Repeat(hex[0:1], 2) + strings.Repeat(hex[1:2], 2) + strings.Repeat(hex[2:3], 2)
	}
	if len(hex) != 6 && len(hex) != 8 {
		return core.Color(0), false
	}
	v, e := strconv.ParseUint(hex[:6], 16, 24)
	return core.RGB(uint32(v)), e == nil
}
