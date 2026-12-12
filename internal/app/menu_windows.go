package app

import (
	"errors"
	"strings"

	"github.com/ayangweb/nsgo-iconify/icons/tabler"
	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

type category struct {
	label, kind string
	icon        *core.SVG
}

// Collection (all, favorite, group) and content type are orthogonal.
func filters() []category {
	return []category{
		{i18n.T(i18n.PanelAll), "", tabler.Clipboard()},
		{i18n.T(i18n.PanelTextCategory), "text", tabler.FileText()},
		{i18n.T(i18n.PanelImageCategory), "image", tabler.Photo()},
		{i18n.T(i18n.PanelFilesCategory), "files", tabler.Files()},
		{i18n.T(i18n.SubKindURL), "url", tabler.ExternalLink()},
		{i18n.T(i18n.SubKindEmail), "email", tabler.Mail()},
		{i18n.T(i18n.SubKindColor), "color", tabler.ColorSwatch()},
		{i18n.T(i18n.SubKindPath), "path", tabler.FolderOpen()},
	}
}
func menuItem(label string, svg *core.SVG, fn func()) desktop.MenuItem {
	return desktop.MenuItem{Label: label, Icon: desktop.MenuIcon{SVG: svg, Template: true}, OnSelect: fn}
}
func (p *panel) popup(items []desktop.MenuItem, at core.Point) {
	p.menus++
	desktop.PopupMenu(p.surface, items, at, func() { p.menus-- })
}
func (p *panel) filterMenu(e core.PressEvent) {
	var items []desktop.MenuItem
	for _, f := range filters() {
		item := menuItem(f.label, f.icon, func() {
			if p.filter.Get() != f.kind {
				p.filter.Set(f.kind)
				p.reload(false)
			}
		})
		item.Checkable = true
		item.Checked = p.filter.Get() == f.kind
		items = append(items, item)
	}
	p.popup(items, core.Point{X: e.PagePosition.X - e.Position.X, Y: e.PagePosition.Y - e.Position.Y + 26})
}
func (p *panel) groupsMenu(e core.PressEvent) {
	var items []desktop.MenuItem
	for _, g := range p.groups.Get() {
		items = append(items, desktop.MenuItem{Label: g.Name, Checkable: true, Checked: p.group.Get() == g.ID, OnSelect: func() { p.collection(g.ID, false) }})
	}
	p.popup(items, e.PagePosition)
}
func (p *panel) groupMenu(id, name string, at core.Point) {
	p.popup([]desktop.MenuItem{
		menuItem(i18n.T(i18n.PanelRenameGroup), tabler.Pencil(), func() { p.editGroup(id, name) }),
		menuItem(i18n.T(i18n.PanelDeleteGroup), tabler.Trash(), func() {
			p.present(&prompt{title: i18n.Tf(i18n.GroupDeleteTitle, name), detail: i18n.T(i18n.GroupDeleteBody), button: i18n.T(i18n.CommonDelete), danger: true,
				accept: func(string) { p.mutate(true, func() error { return p.app.store.DB.DeleteGroup(p.app.ctx, id) }) }})
		}),
	}, at)
}

func (p *panel) rowMenu(row database.Item, at core.Point) {
	id := row.ID
	act := func(action string) func() { return func() { p.action(id, action) } }
	items := []desktop.MenuItem{
		menuItem(i18n.T(i18n.MenuPaste), tabler.Clipboard(), act("paste")),
		menuItem(i18n.T(i18n.MenuCopy), tabler.Copy(), act("copy")),
	}
	if row.Kind == database.KindText {
		items = append(items, menuItem(i18n.T(i18n.MenuCopyPlain), tabler.FileText(), act("copyPlain")))
	}
	switch {
	case row.Kind == database.KindImage:
		items = append(items, menuItem(i18n.T(i18n.MenuSaveImage), tabler.PhotoDown(), func() { p.saveImage(id) }))
	case row.Kind == database.KindFiles || value(row.SubKind) == database.SubPath:
		items = append(items, menuItem(tr("在资源管理器中显示", "Show in Explorer"), tabler.FolderOpen(), act("open")))
	case value(row.SubKind) == database.SubURL:
		items = append(items, menuItem(i18n.T(i18n.MenuOpenLink), tabler.ExternalLink(), act("open")))
	case value(row.SubKind) == database.SubEmail:
		items = append(items, menuItem(i18n.T(i18n.MenuSendEmail), tabler.Mail(), act("open")))
	}
	favorite, pin, note := i18n.MenuFavorite, i18n.MenuPin, i18n.MenuAddNote
	if row.IsFavorite {
		favorite = i18n.MenuUnfavorite
	}
	if row.IsPinned {
		pin = i18n.MenuUnpin
	}
	if value(row.Note) != "" {
		note = i18n.MenuEditNote
	}
	items = append(items, desktop.MenuItem{Separator: true},
		menuItem(i18n.T(favorite), tabler.Star(), act("favorite")),
		menuItem(i18n.T(pin), tabler.Pin(), act("pin")),
		menuItem(i18n.T(note), tabler.Note(), func() { p.editNote(id) }))
	var groups []desktop.MenuItem
	move := func(group *string) func() {
		return func() { p.mutate(false, func() error { return p.app.store.DB.SetGroup(p.app.ctx, id, group) }) }
	}
	groups = append(groups, desktop.MenuItem{Label: i18n.T(i18n.MenuUngrouped), Checkable: true, Checked: row.GroupID == nil, OnSelect: move(nil)})
	for _, g := range p.groups.Get() {
		groups = append(groups, desktop.MenuItem{Label: g.Name, Checkable: true, Checked: value(row.GroupID) == g.ID, OnSelect: move(&g.ID)})
	}
	groups = append(groups, desktop.MenuItem{Separator: true}, menuItem(i18n.T(i18n.PanelNewGroup), tabler.Plus(), func() { p.editGroupFor("", "", id) }))
	folder := menuItem(i18n.T(i18n.MenuMoveToGroup), tabler.Folder(), nil)
	folder.Items = groups
	items = append(items, folder)
	if !row.IsFavorite && !row.IsPinned {
		items = append(items, desktop.MenuItem{Separator: true}, menuItem(i18n.T(i18n.CommonDelete), tabler.Trash(), act("delete")))
	}
	p.popup(items, at)
}

func (p *panel) mutate(groups bool, run func() error) {
	p.app.jobs.Go(func() {
		err := run()
		p.cx.Post(func() {
			if err != nil {
				p.notice(friendly(err))
				return
			}
			if groups {
				p.refreshGroups()
			}
			p.reload(true)
		})
	})
}

func (p *panel) openItem(id string) {
	p.app.jobs.Go(func() {
		row, err := p.app.store.DB.FindByID(p.app.ctx, id)
		if err == nil && row != nil {
			switch {
			case row.Kind == database.KindFiles:
				paths := clipboard.DecodeFiles(row.Content)
				if len(paths) > 0 {
					err = native.RevealFile(paths[0])
				} else {
					err = clipboard.ErrMissing
				}
			case value(row.SubKind) == database.SubURL:
				err = native.ExportURL(strings.TrimSpace(row.Content))
			case value(row.SubKind) == database.SubEmail:
				err = native.ExportURL("mailto:" + strings.TrimSpace(row.Content))
			case value(row.SubKind) == database.SubPath:
				err = native.RevealFile(strings.TrimSpace(row.Content))
			default:
				err = errors.New("unsupported")
			}
		}
		if err != nil || row == nil {
			p.cx.Post(func() { p.notice(tr("无法打开这条记录", "Cannot open this item")) })
		}
	})
}

func (p *panel) saveImage(id string) {
	p.app.jobs.Go(func() {
		data, err := p.app.store.Restore(p.app.ctx, id, false)
		p.cx.Post(func() {
			if err != nil || len(data.PNG) == 0 {
				p.notice(tr("无法读取图片", "Cannot read the image"))
				return
			}
			p.menus++
			p.surface.SaveFile(core.SaveOptions{Name: "EcoPaste.png", MIME: "image/png", Data: data.PNG}, func(saved bool, path string, err error) {
				p.menus--
				if err != nil {
					p.notice(tr("保存失败", "Save failed"))
				} else if saved {
					p.notice(tr("图片已保存", "Image saved"))
				}
			})
		})
	})
}
