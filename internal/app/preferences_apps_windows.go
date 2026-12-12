package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ayangweb/nsgo-iconify/icons/tabler"
	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/haoch1/EcoPaste/internal/sourceapp"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func (w *preferencesWindow) appRules(c colors) core.Node {
	rules := core.NewSignalFunc(w.scope, w.app.store.SourceApps.Permissions(), nil)
	summary := func() string {
		var capture, wake int
		for _, rule := range rules.Get() {
			if rule.Mode == sourceapp.ModeBlockCapture || rule.Mode == sourceapp.ModeBlockCaptureAndWake {
				capture++
			}
			if rule.Mode == sourceapp.ModeBlockWake || rule.Mode == sourceapp.ModeBlockCaptureAndWake {
				wake++
			}
		}
		if capture+wake == 0 {
			return tr("所有应用均可记录和唤起面板", "No capture or shortcut restrictions")
		}
		return fmt.Sprintf(tr("%d 个应用不记录 · %d 个应用禁用快捷键", "Capture blocked for %d · Shortcut disabled for %d"), capture, wake)
	}
	title := i18n.T(i18n.SettingsAppsSection)
	open := func() {
		if w.busy.GetUntracked() || w.sheet.GetUntracked() != nil {
			return
		}
		w.message.Set("")
		rules.Set(w.app.store.SourceApps.Permissions())
		w.sheet.Set(&prompt{title: title, button: tr("完成", "Done"),
			detail: tr("同名程序共用规则。新增应用默认不记录，禁用快捷键仅在该应用位于前台时生效。",
				"Rules match the executable name. New apps start with capture off. Shortcut rules apply while the app is active."),
			content: func(cx *core.Scope, c colors) core.Node {
				editor := &appRuleEditor{window: w, cx: cx, rules: rules, query: core.NewSignal(cx, ""), warning: core.NewSignal(cx, "")}
				return editor.view(c)
			},
		})
	}
	return core.Dynamic(func(*core.Scope) core.Node {
		return section(c, "", settingRow(c, title, summary(), actionButton(c, tr("管理", "Manage"), false, false, open)))
	})
}

// Only configured applications are shown. Windows identifies an app by
// its case-insensitive executable name, just as the clipboard listener does.
type appRuleEditor struct {
	window         *preferencesWindow
	cx             *core.Scope
	rules          *core.Signal[[]sourceapp.Permission]
	query, warning *core.Signal[string]
}

func (e *appRuleEditor) view(c colors) core.Node {
	filtered := core.NewMemoFunc(e.cx, func() []sourceapp.Permission {
		query := strings.ToLower(strings.TrimSpace(e.query.Get()))
		if query == "" {
			return e.rules.Get()
		}
		var rows []sourceapp.Permission
		for _, rule := range e.rules.Get() {
			if strings.Contains(rule.AppID, query) {
				rows = append(rows, rule)
			}
		}
		return rows
	}, nil)
	search := tr("搜索应用", "Search apps")
	// Resize the list without remounting the editor or losing the query.
	height := func() core.Length {
		rows := min(6, max(2, int((e.cx.Env().WindowFrame().Height-260)/42)))
		return core.Pt(core.Points(42 * rows))
	}
	return core.View{Class: "gap-2", Children: []core.Node{
		core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
			base.Input{TestID: "app-rule-search", Class: "flex-1", Label: search, Placeholder: search, Value: e.query.Get, MaxLength: 255,
				OnChange: func(s string) { e.query.Set(s); e.warning.Set("") },
				Style: core.Style{FontSize: 13, Height: core.Pt(30), Padding: core.Edges{Left: 10, Right: 10}, Background: c.field, Color: c.ink,
					PlaceholderColor: c.detail, BorderColor: c.line, BorderWidth: 1, CornerRadius: 8, CaretColor: c.accent}},
			actionButton(c, tr("添加", "Add"), false, false, e.pick),
		}},
		core.Scroll{TestID: "app-rule-list", Class: "px-2.5", StyleFunc: func() core.Style { return core.Style{Background: c.card, CornerRadius: 10, Height: height()} }, Children: []core.Node{
			core.Each(filtered.Get, func(rule sourceapp.Permission) string { return rule.AppID },
				func(_ *core.Scope, rule func() sourceapp.Permission, index func() int) core.Node {
					return e.row(c, rule, index)
				}),
			core.Show{When: func() bool { return len(filtered.Get()) == 0 }, Then: func(*core.Scope) core.Node {
				return core.View{Class: "items-center justify-center", StyleFunc: func() core.Style { return core.Style{Height: height()} }, Children: []core.Node{
					core.Text{Content: tr("没有匹配的应用", "No matching apps"), Style: core.Style{FontSize: 13, Color: c.detail}},
				}}
			}},
		}},
		core.Show{When: func() bool { return e.warning.Get() != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: e.warning.Get, Style: core.Style{Color: c.destructive, FontSize: 12, LineHeight: 16}}
		}},
	}}
}

type appModeOption struct {
	mode  sourceapp.Mode
	label i18n.Key
	short string
}

func (e *appRuleEditor) row(c colors, rule func() sourceapp.Permission, index func() int) core.Node {
	id := rule().AppID
	icon := tabler.AppWindow()
	if sourceapp.DefaultMode(id) == sourceapp.ModeBlockCapture {
		icon = tabler.ShieldLock()
	}
	options := []appModeOption{
		{sourceapp.ModeAllowed, i18n.SettingsAppModeAllowed, tr("不限制", "Allow all")},
		{sourceapp.ModeBlockCapture, i18n.SettingsAppModeBlockCapture, tr("不记录", "No capture")},
		{sourceapp.ModeBlockWake, i18n.SettingsAppModeBlockWake, tr("禁用快捷键", "No shortcut")},
		{sourceapp.ModeBlockCaptureAndWake, i18n.SettingsAppModeBlockCaptureAndWake, tr("同时禁用", "Block both")},
	}
	current := func() appModeOption {
		mode := rule().Mode
		for _, opt := range options {
			if opt.mode == mode {
				return opt
			}
		}
		return options[0]
	}
	menu := func(event core.PressEvent) {
		if e.window.busy.GetUntracked() {
			return
		}
		var items []desktop.MenuItem
		for _, opt := range options {
			items = append(items, desktop.MenuItem{Label: i18n.T(opt.label), Radio: true, Checked: rule().Mode == opt.mode,
				OnSelect: func() { e.save(id, opt.mode, "") }})
		}
		desktop.PopupMenu(e.cx, items, core.Point{X: event.PagePosition.X - event.Position.X, Y: event.PagePosition.Y - event.Position.Y + 28}, nil)
	}
	return core.View{Children: []core.Node{
		core.Show{When: func() bool { return index() > 0 }, Then: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Height: core.Pt(1), Background: c.line}}
		}},
		core.View{Class: "flex-row items-center gap-2", Style: core.Style{Height: core.Pt(41)}, Children: []core.Node{
			glyph(icon, 18, c.muted),
			core.View{Class: "flex-1", Tooltip: hint(id), Children: []core.Node{core.Text{Content: id, MaxLines: 1, Style: core.Style{FontSize: 13, Color: c.ink}}}},
			core.View{Role: core.RoleButton, Label: i18n.Tf(i18n.SettingsAppModeA11y, id), HintFunc: func() string { return i18n.T(current().label) }, OnPress: menu,
				Class: "flex-row items-center justify-between gap-2 px-2.5 cursor-pointer hover:opacity-80 active:opacity-70",
				Style: core.Style{Height: core.Pt(28), MinWidth: core.Pt(108), Background: c.field, BorderWidth: 1, BorderColor: c.line, CornerRadius: 7},
				Children: []core.Node{
					core.Text{ContentFunc: func() string { return current().short }, MaxLines: 1, Style: core.Style{FontSize: 13, Color: c.ink}},
					glyph(tabler.ChevronDown(), 14, c.muted),
				}},
		}},
	}}
}

func (e *appRuleEditor) pick() {
	w := e.window
	if w.busy.GetUntracked() {
		return
	}
	w.scope.PickFiles(core.PickFilesOptions{Title: tr("选择应用", "Choose an App"), Types: []string{".exe"}, TypesName: tr("Windows 应用", "Windows Applications")},
		func(files []core.File, err error) {
			if e.cx.Disposed() {
				return
			}
			if err != nil {
				e.warning.Set(tr("无法选择应用", "Could not choose an app"))
				return
			}
			if len(files) == 0 {
				return
			}
			path := files[0].Path
			if !filepath.IsAbs(path) {
				e.warning.Set(tr("请选择本地的 .exe 文件", "Select a local .exe file"))
				return
			}
			e.save(strings.ToLower(filepath.Base(path)), sourceapp.ModeBlockCapture, path)
		})
}

func (e *appRuleEditor) save(id string, mode sourceapp.Mode, path string) {
	w := e.window
	if e.cx.Disposed() || w.busy.GetUntracked() {
		return
	}
	w.busy.Set(true)
	e.warning.Set("")
	w.app.jobs.Go(func() {
		store, ctx := w.app.store, w.app.ctx
		var err error
		if path != "" {
			// A file picker filter is only a hint. Never probe a network share,
			// launch the binary or persist its full installation path.
			if filepath.Ext(id) != ".exe" || id == ".exe" || strings.Contains(id, ":") || clipboard.CheckFiles(ctx, []string{path}) != nil {
				err = clipboard.ErrMissing
			} else if info, statErr := os.Lstat(path); statErr != nil || !info.Mode().IsRegular() {
				err = clipboard.ErrMissing
			}
		}
		old, exists := store.SourceApps.PermissionFor(id)
		// Selecting an existing executable focuses its rule without replacing
		// a previous choice, including an explicit override of a default.
		if err == nil && (!exists || (path == "" && old.Mode != mode)) {
			err = store.DB.SaveSourceAppPermission(ctx, id, mode, sourceapp.OriginUser)
			if err == nil {
				store.SourceApps.Apply(sourceapp.Permission{AppID: id, Mode: mode, Origin: sourceapp.OriginUser})
			}
		}
		w.scope.Post(func() {
			w.busy.Set(false)
			if err != nil {
				message := tr("无法保存应用规则，请重试", "Could not save the rule. Try again.")
				if err == clipboard.ErrMissing {
					message = tr("请选择本地的 .exe 文件", "Select a local .exe file")
				}
				if e.cx.Disposed() {
					w.message.Set(message)
				} else {
					e.warning.Set(message)
				}
				return
			}
			e.rules.Set(store.SourceApps.Permissions())
			if path != "" && !e.cx.Disposed() {
				e.query.Set(id)
			}
		})
	})
}
