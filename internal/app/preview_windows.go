package app

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ayangweb/nsgo-iconify/icons/tabler"
	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/presentation"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// Preview loads only the selected row and never executes a file or HTML.
// A stale read must not reveal data after the user moves or closes the panel.
type previewContent struct {
	title, meta, text, image string
}

func (p *panel) togglePreview() {
	if p.preview.Visible() {
		p.closePreview()
		return
	}
	if p.current() == "" {
		return
	}
	if p.preview.Closed() {
		p.preview = desktop.OpenPanel(p.cx, desktop.PanelOptions{Width: 390, Height: 320,
			NoActivate: true, Material: desktop.WindowMaterialAcrylic}, p.previewView)
	}
	frame := desktop.Frame(p.surface)
	index := p.selected.Get() - p.first
	mid := frame.Y + min(max(116+core.Points(index)*64, 100), max(100, frame.Height-36))
	anchor := core.Bounds{Origin: core.Point{X: frame.X - 8, Y: mid}, Size: core.Size{Width: frame.Width + 16}}
	if err := p.preview.ShowAt(anchor, core.PlaceRight); err != nil {
		p.notice(tr("无法打开预览", "Cannot show preview"))
		return
	}
	p.updatePreview()
}

func (p *panel) closePreview() {
	p.previewRequest++
	if p.preview.Visible() {
		p.preview.Hide()
	}
	p.previewValue.Set(nil)
}
func (p *panel) updatePreview() {
	id := p.current()
	if id == "" {
		p.closePreview()
		return
	}
	p.previewRequest++
	token := p.previewRequest
	p.previewValue.Set(nil)
	redact := p.app.config.GetUntracked().Clipboard.Sensitive.RedactsSecrets()
	p.app.jobs.Go(func() {
		item, err := p.app.store.DB.FindByID(p.app.ctx, id)
		data := &previewContent{title: tr("无法加载预览", "Preview unavailable")}
		if err == nil && item != nil {
			data.title = presentation.TypeName(string(item.Kind), string(value(item.SubKind)))
			data.meta = stamp(item.CreatedAt, time.Now())
			switch item.Kind {
			case database.KindImage:
				data.image = p.app.store.ImagePath(item.Content)
				data.meta = fmt.Sprintf("%d × %d  ·  %s", value(item.Width), value(item.Height), presentation.FormatBytes(value(item.Size)))
				if data.image == "" {
					data.text = tr("图片不可用", "Image unavailable")
				}
			case database.KindFiles:
				paths := clipboard.DecodeFiles(item.Content)
				data.text = strings.Join(paths[:min(200, len(paths))], "\n\n")
				if len(paths) > 200 {
					data.text += "\n…"
				}
			case database.KindText:
				data.text = value(item.SearchText)
				if data.text == "" {
					data.text = item.Content
				}
				if item.IsSensitive && redact {
					data.text = clipboard.MaskSecret(data.text)
				}
			}
			data.text = previewExcerpt(data.text)
		}
		p.cx.Post(func() {
			if token == p.previewRequest && p.preview.Visible() && p.current() == id {
				p.previewValue.Set(data)
			}
		})
	})
}

// Limit layout memory, not the data written back to the clipboard.
func previewExcerpt(text string) string {
	const limit = 32 << 10
	if len(text) <= limit {
		return text
	}
	idx := limit
	for idx > 0 && !utf8.RuneStart(text[idx]) {
		idx--
	}
	return text[:idx] + "…"
}

func (p *panel) previewView(cx *core.Scope) core.Node {
	p.previewScope = cx
	return core.Dynamic(func(cx *core.Scope) core.Node {
		c := palette(cx)
		content := p.previewValue.Get()
		if content == nil {
			return core.View{Class: "flex-1", Style: core.Style{Background: c.surface}}
		}
		var body core.Node
		if content.image != "" {
			body = core.Image{Class: "flex-1 w-full", ResizeMode: core.Contain, Source: core.Src(content.image), Label: content.title}
		} else {
			body = core.Scroll{Class: "flex-1", Children: []core.Node{
				core.Text{Content: content.text, Style: core.Style{Color: c.ink, FontSize: 14, LineHeight: 22}, Selectable: core.SelectableOn},
			}}
		}
		return core.View{TestID: "preview", Class: "flex-1 p-4 gap-3", Style: core.Style{Background: c.surface}, Children: []core.Node{
			core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
				core.Text{Class: "flex-1", Content: content.title, Style: core.Style{FontSize: 15, FontWeight: 600, Color: c.ink}},
				core.Text{Content: content.meta, Style: core.Style{FontSize: 12, Color: c.muted}},
				tool(c, tr("关闭预览", "Close preview"), tabler.X(), nil, func(core.PressEvent) { p.closePreview() }),
			}}, body,
		}}
	})
}
