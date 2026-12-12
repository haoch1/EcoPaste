// Adapted from EcoPaste 2.0 table_row_layout and history_view.
package app

import (
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ayangweb/nsgo-iconify/icons/tabler"
	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/haoch1/EcoPaste/internal/presentation"
	"github.com/haoch1/EcoPaste/internal/settings"
	"github.com/nsgo-dev/nsgo/core"
)

var white = core.RGB(0xffffff)

func value[T any](ptr *T) (v T) {
	if ptr != nil {
		return *ptr
	}
	return v
}

func fallbackSymbol(item database.Item) *core.SVG {
	switch item.Kind {
	case database.KindImage:
		return tabler.Photo()
	case database.KindFiles:
		return tabler.Files()
	}
	switch value(item.SubKind) {
	case database.SubURL:
		return tabler.ExternalLink()
	case database.SubEmail:
		return tabler.Mail()
	case database.SubColor:
		return tabler.ColorSwatch()
	case database.SubPath:
		return tabler.FolderOpen()
	case database.SubHTML:
		return tabler.Code()
	}
	return tabler.FileText()
}

// Keep a fixed column for the source app. Its name is available on hover.
func appIcon(c colors, item database.Item, selected func() bool) core.Node {
	var child core.Node
	if src := value(item.SourceAppIcon); src != "" && len(src) <= 32768 {
		if data, err := base64.StdEncoding.DecodeString(src); err == nil && len(data) > 0 {
			child = core.Image{Style: core.Style{Width: core.Pt(30), Height: core.Pt(30)}, Source: core.ImageSource{Data: data}, ResizeMode: core.Contain}
		}
	}
	if child == nil {
		child = core.Icon{SVG: fallbackSymbol(item), StyleFunc: func() core.Style {
			color := c.detail
			if selected() {
				color = core.RGBA(0xffffff, .93)
			}
			return core.Style{Width: core.Pt(22), Height: core.Pt(22), Color: color}
		}}
	}
	icon := core.View{Class: "items-center justify-center", Style: core.Style{Width: core.Pt(30), Height: core.Pt(30)}, Children: []core.Node{child}}
	if name := value(item.SourceAppName); name != "" {
		icon.Label = name
		icon.Tooltip = hint(name)
	}
	return icon
}

func (p *panel) row(c colors, item database.Item, i int) core.Node {
	id := item.ID
	selected := func() bool { return p.selected.Get() == i }
	hover := func() bool { return p.hover.Get() == id }
	cfg := p.app.config.GetUntracked().Clipboard
	lines, imgHeight, fileCount := cfg.Display.Density.Metrics()
	text := value(item.Summary)
	if item.IsSensitive && cfg.Sensitive.RedactsSecrets() {
		text = clipboard.MaskSecret(text)
	}
	row := presentation.HistoryRowAt(presentation.HistoryItem{
		ID: id, Kind: string(item.Kind), SubKind: string(value(item.SubKind)), Title: text,
		CreatedAt: item.CreatedAt, Favorite: item.IsFavorite, Pinned: item.IsPinned,
	}, p.clock.GetUntracked())
	style := func() core.Style {
		s := core.Style{CornerRadius: 10, MinHeight: core.Pt(52), Gap: 11, Padding: core.Edges{Left: 5, Right: 16, Top: 7, Bottom: 7}, Background: c.card}
		if selected() {
			s.Background = c.selection
		} else if hover() {
			s.Background = c.lift
		}
		return s
	}
	sub := func() core.Style {
		color := c.detail
		if selected() {
			color = core.RGBA(0xffffff, .86)
		}
		return core.Style{FontSize: 11.5, LineHeight: 15, Color: color}
	}
	detail := core.Text{MaxLines: 1, StyleFunc: sub, ContentFunc: func() string {
		label := presentation.TypeName(row.Kind, row.SubKind)
		if item.CreatedAt.IsZero() {
			return label
		}
		return label + " · " + presentation.RelativeTime(p.clock.Get(), item.CreatedAt)
	}}
	meta := core.View{Class: "flex-row items-center gap-1.5", Tooltip: hint(stamp(item.CreatedAt, time.Now())), Children: []core.Node{detail}}
	for _, mark := range []struct {
		show  bool
		svg   *core.SVG
		color core.Color
	}{{row.Favorite, tabler.StarFilled(), core.RGB(0xf3a617)}, {row.Pinned, tabler.Pin(), c.accent}} {
		if mark.show {
			meta.Children = append(meta.Children, core.Icon{SVG: mark.svg, StyleFunc: func() core.Style {
				color := mark.color
				if selected() {
					color = white
				}
				return core.Style{Width: core.Pt(12), Height: core.Pt(12), Color: color}
			}})
		}
	}
	body := func() core.Node {
		if note := value(item.Note); note != "" && !(cfg.Content.ShowOriginalPreview && hover()) {
			return rowText(c, i18n.T(i18n.NoteDetailPrefix)+note, selected, 1, false, p.match)
		}
		if item.Kind == database.KindImage {
			w, h := float64(value(item.Width)), float64(value(item.Height))
			if w > 0 && h > 0 {
				scale := min(1, float64(imgHeight)/h, float64(max(160, p.surface.Env().WindowFrame().Width-90))/w)
				return core.Image{Source: core.Src(p.app.store.Thumbnail(item.Content)), ResizeMode: core.Contain, Label: tr("图片缩略图", "Image thumbnail"),
					Style: core.Style{Width: core.Pt(core.Points(max(1, w*scale))), Height: core.Pt(core.Points(max(1, h*scale))), CornerRadius: 5}}
			}
		}
		if item.Kind == database.KindFiles {
			names := strings.Split(text, "\n")
			var files []core.Node
			for j, name := range names {
				if j >= int(fileCount) {
					break
				}
				if j == int(fileCount)-1 && len(names) > int(fileCount) {
					name += " …"
				}
				files = append(files, core.View{Class: "flex-row items-center gap-1.5", Children: []core.Node{
					core.Icon{SVG: tabler.File(), StyleFunc: func() core.Style { s := sub(); s.Height = core.Pt(16); s.Width = core.Pt(16); return s }},
					core.View{Class: "flex-1", Children: []core.Node{rowText(c, name, selected, 1, false, p.match)}},
				}})
			}
			return core.View{Class: "gap-0.5", Children: files}
		}
		title := rowText(c, row.Title, selected, int(lines), false, p.match)
		if row.Preview != "" && lines > 1 {
			title = rowText(c, row.Title, selected, 1, false, p.match)
			return core.View{Class: "gap-0.5", Children: []core.Node{title, rowText(c, row.Preview, selected, int(lines)-1, true, p.match)}}
		}
		if value(item.SubKind) == database.SubColor {
			if color, ok := swatch(row.Title); ok {
				return core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
					core.View{Style: core.Style{Width: core.Pt(17), Height: core.Pt(17), CornerRadius: 5, Background: color, BorderWidth: 1, BorderColor: core.RGBA(0x808080, .32)}}, title,
				}}
			}
		}
		return title
	}
	var content core.Node
	if value(item.Note) != "" && cfg.Content.ShowOriginalPreview {
		content = core.Dynamic(func(*core.Scope) core.Node { return body() })
	} else {
		content = body()
	}
	return core.View{Class: "px-2.5", Children: []core.Node{
		core.View{Class: "flex-row items-center", Selected: selected, NoFocus: true, Role: core.RoleButton, Label: row.Title, StyleFunc: style,
			OnMouseEnter: func(core.MouseEvent) { p.hover.Set(id) }, OnMouseLeave: func(core.MouseEvent) {
				if hover() {
					p.hover.Set("")
				}
			},
			OnPress: func(e core.PressEvent) {
				p.selectRow(i)
				switch cfg.Content.AutoPaste {
				case settings.AutoPasteSingleClickPaste:
					if e.Clicks == 1 {
						p.action(id, "paste")
					}
				case settings.AutoPasteSingleClickCopy:
					if e.Clicks == 1 {
						p.action(id, "copy")
					}
				case settings.AutoPasteDoubleClickPaste:
					if e.Clicks == 2 {
						p.action(id, "paste")
					}
				case settings.AutoPasteDoubleClickCopy:
					if e.Clicks == 2 {
						p.action(id, "copy")
					}
				}
			},
			OnContextMenu: func(e core.ContextMenuEvent) { p.selectRow(i); p.rowMenu(item, e.PagePosition) },
			Children: []core.Node{
				appIcon(c, item, selected),
				core.View{Class: "flex-1", Style: core.Style{Gap: 5}, Children: []core.Node{content, meta}},
			}},
	}}
}

func rowText(c colors, text string, selected func() bool, lines int, preview bool, match *regexp.Regexp) core.Node {
	label := core.Text{Content: text, MaxLines: lines, EllipsizeMode: core.EllipsizeTail, StyleFunc: func() core.Style {
		s := core.Style{FontSize: 14, LineHeight: 19, Color: c.ink}
		if preview {
			s.FontSize = 13
			s.LineHeight = 18
			s.Color = c.muted
		}
		if selected() {
			s.Color = white
		}
		return s
	}}
	if match != nil {
		from := 0
		for _, r := range match.FindAllStringIndex(text, 32) {
			if r[0] > from {
				label.Spans = append(label.Spans, core.Span{Content: text[from:r[0]]})
			}
			label.Spans = append(label.Spans, core.Span{Content: text[r[0]:r[1]], Style: core.Style{Background: core.RGB(0xffde80), Color: core.RGB(0x302306), CornerRadius: 3}})
			from = r[1]
		}
		if len(label.Spans) > 0 {
			label.Content = ""
			if from < len(text) {
				label.Spans = append(label.Spans, core.Span{Content: text[from:]})
			}
		}
	}
	return label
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
