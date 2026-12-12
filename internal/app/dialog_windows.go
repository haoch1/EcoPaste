package app

import (
	"strings"

	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// A single modal owns keyboard focus. Neither selecting nor typing within it
// can invoke the panel's Enter-to-paste or delete actions.
type prompt struct {
	title, detail, button    string
	field, initial           string
	limit                    int
	danger, required, masked bool
	content                  func(*core.Scope, colors) core.Node
	accept                   func(string)
}

func actionButton(c colors, label string, primary, danger bool, run func()) core.Node {
	bg, fg := c.field, c.ink
	if primary {
		bg = core.RGB(0x0966d7)
		fg = white
	}
	if danger {
		bg = core.RGB(0xc62b2e)
		fg = white
	}
	return core.View{Role: core.RoleButton, Label: label,
		Class:    "items-center justify-center cursor-pointer px-3.5 hover:opacity-85 active:opacity-70",
		Style:    core.Style{Background: bg, Height: core.Pt(30), MinWidth: core.Pt(62), CornerRadius: 8, BorderWidth: 1, BorderColor: c.line},
		OnPress:  func(core.PressEvent) { run() },
		Children: []core.Node{core.Text{Content: label, Style: core.Style{FontSize: 13, FontWeight: 500, Color: fg}, MaxLines: 1}},
	}
}

func dialog(cx *core.Scope, c colors, req *prompt, dismiss func()) core.Node {
	input := core.NewSignal(cx, req.initial)
	warn := core.NewSignal(cx, "")
	save := func() {
		v := input.Get()
		if !req.masked {
			v = strings.TrimSpace(v)
		}
		if req.required && v == "" {
			warn.Set(tr("请填写此项", "This field is required"))
			return
		}
		dismiss()
		if req.accept != nil {
			req.accept(v)
		}
	}
	bg := core.RGB(0xf8f9fc)
	if c.dark {
		bg = core.RGB(0x313237)
	}
	rows := []core.Node{core.Text{Content: req.title, Style: core.Style{FontSize: 16, LineHeight: 22, FontWeight: 600, Color: c.ink}}}
	if req.detail != "" {
		rows = append(rows, core.Text{Content: req.detail, Style: core.Style{FontSize: 13, LineHeight: 19, Color: c.muted}})
	}
	if req.field != "" {
		rows = append(rows, base.Input{
			Label: req.field, Placeholder: req.field, AutoFocus: true, Masked: req.masked, Value: input.Get, MaxLength: req.limit,
			Style: core.Style{FontSize: 14, Height: core.Pt(36), Padding: core.Edges{Left: 10, Right: 10}, Background: c.field, Color: c.ink,
				PlaceholderColor: c.detail, BorderWidth: 1, BorderColor: c.accent, CornerRadius: 8, CaretColor: c.accent},
			OnChange: func(text string) { input.Set(text); warn.Set("") }, OnSubmit: func(string) { save() },
		}, core.Show{When: func() bool { return warn.Get() != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: warn.Get, Style: core.Style{Color: c.destructive, FontSize: 12}}
		}})
	}
	if req.content != nil {
		rows = append(rows, req.content(cx, c))
	}
	var actions []core.Node
	if req.accept != nil {
		actions = append(actions, actionButton(c, i18n.T(i18n.CommonCancel), false, false, dismiss))
	}
	actions = append(actions, actionButton(c, req.button, true, req.danger, save))
	rows = append(rows, core.View{Class: "flex-row items-center justify-end gap-2 pt-1", Children: actions})
	return core.Modal{Role: core.RoleDialog, Label: req.title, Class: "items-center justify-center px-5", Style: core.Style{Background: core.RGBA(0x111624, .25)},
		OnRequestClose: func(string) { dismiss() },
		Children:       []core.Node{core.View{Class: "w-full p-5 gap-3", Style: core.Style{MaxWidth: core.Pt(340), CornerRadius: 17, Background: bg, BorderWidth: 1, BorderColor: c.line}, Children: rows}},
	}
}

func (p *panel) present(req *prompt) { p.closePreview(); p.sheet.Set(req) }
func (p *panel) dismiss() {
	if p.sheet.Get() != nil {
		p.sheet.Set(nil)
		p.search.Focus()
	}
}
func (p *panel) sheetView() core.Node {
	return core.Show{When: func() bool { return p.sheet.Get() != nil }, Then: func(cx *core.Scope) core.Node {
		return dialog(cx, palette(cx), p.sheet.Get(), p.dismiss)
	}}
}

func (p *panel) confirmDelete(id string) {
	p.present(&prompt{title: tr("删除这条记录？", "Delete this item?"), detail: tr("此操作无法撤销。原文件不会被删除。", "This cannot be undone. Original files are kept."),
		danger: true, button: i18n.T(i18n.CommonDelete), accept: func(string) { p.action(id, "confirmedDelete") }})
}

func (p *panel) confirmClear() {
	p.present(&prompt{title: tr("清除历史记录？", "Clear history?"),
		detail: tr("所有分组中未收藏、未置顶的记录都将删除。此操作无法撤销。", "Removes history across all groups except favorites and pinned items. This cannot be undone."),
		danger: true, button: tr("清除历史", "Clear History"), accept: func(string) {
			p.mutate(false, func() error { return p.app.store.ClearHistory(p.app.ctx, false, false) })
		}})
}

func (p *panel) editGroup(id, name string) { p.editGroupFor(id, name, "") }
func (p *panel) editGroupFor(id, name, item string) {
	title := i18n.GroupNewTitle
	if id != "" {
		title = i18n.GroupRenameTitle
	}
	p.present(&prompt{title: i18n.T(title), button: i18n.T(i18n.CommonSave), field: i18n.T(i18n.GroupNameLabel), initial: name, required: true, limit: 32,
		accept: func(s string) {
			p.mutate(true, func() error {
				if id != "" {
					return p.app.store.DB.RenameGroup(p.app.ctx, id, s)
				}
				group, err := p.app.store.DB.CreateGroup(p.app.ctx, s)
				if err == nil && item != "" {
					err = p.app.store.DB.SetGroup(p.app.ctx, item, &group.ID)
				}
				return err
			})
		}})
}

func (p *panel) editNote(id string) {
	if id == "" {
		return
	}
	var note string
	for _, row := range p.page.Get().Items {
		if row.ID == id {
			note = value(row.Note)
			break
		}
	}
	p.present(&prompt{title: i18n.T(i18n.NoteEditTitle), detail: i18n.T(i18n.NoteEditBody), button: i18n.T(i18n.CommonSave),
		field: i18n.T(i18n.NoteDetail), initial: note, limit: 512,
		accept: func(text string) {
			auto := p.app.config.GetUntracked().Clipboard.Content.AutoFavorite
			p.mutate(false, func() error {
				var v *string
				if text != "" {
					v = &text
				}
				if err := p.app.store.DB.SetNote(p.app.ctx, id, v); err != nil {
					return err
				}
				if auto && v != nil {
					return p.app.store.DB.MarkFavorite(p.app.ctx, id)
				}
				return nil
			})
		}})
}

func (p *panel) showKeys() {
	p.present(&prompt{title: i18n.T(i18n.PanelShortcutsTitle), button: tr("完成", "Done"),
		content: func(cx *core.Scope, c colors) core.Node {
			var rows []core.Node
			for _, kv := range [][2]string{
				{tr("显示或隐藏", "Show or hide"), p.app.config.GetUntracked().Shortcuts.OpenClipboard},
				{tr("搜索", "Search"), "Ctrl+F"},
				{tr("切换记录", "Move selection"), "↑  ↓"},
				{tr("按序号粘贴", "Paste by number"), "Ctrl+1 … 0"},
				{tr("预览", "Preview"), tr("空格", "Space")},
				{tr("粘贴", "Paste"), "Enter"},
				{tr("粘贴纯文本", "Paste plain text"), "Shift+Enter"},
				{tr("打开或定位", "Open or reveal"), "Ctrl+O"},
				{tr("收藏", "Favorite"), "Ctrl+D"},
				{i18n.T(i18n.MenuCopy), "Ctrl+C"},
				{i18n.T(i18n.MenuPin), "Ctrl+T"},
				{tr("编辑备注", "Edit note"), "Ctrl+M"},
				{i18n.T(i18n.PanelPinWindow), "Ctrl+P"},
				{i18n.T(i18n.PanelNewGroup), "Ctrl+N"},
				{tr("删除", "Delete"), "Ctrl+Delete"},
			} {
				rows = append(rows, core.View{Class: "flex-row items-center h-6", Children: []core.Node{
					core.Text{Class: "flex-1", Content: kv[0], Style: core.Style{Color: c.ink, FontSize: 13}},
					core.Text{Content: kv[1], Style: core.Style{Color: c.detail, FontSize: 12}},
				}})
			}
			return core.Scroll{Style: core.Style{Height: core.Pt(min(288, max(100, p.surface.Env().WindowFrame().Height-186)))}, Children: rows}
		}})
}
