// Windows implementation of the seven EcoPaste 2.0 settings tabs.
package app

import (
	"github.com/ayangweb/nsgo-iconify/icons/tabler"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/haoch1/EcoPaste/internal/settings"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"time"
)

type preferencesWindow struct {
	app     *Application
	scope   *core.Scope
	window  *desktop.Window
	tab     *core.Signal[int]
	sheet   *core.Signal[*prompt]
	message *core.Signal[string]
	busy    *core.Signal[bool]
	counts  *core.Signal[database.ItemCounts]
}

func (a *Application) showPreferences() {
	a.panel.closePreview()
	if a.prefs != nil && !a.prefs.window.Closed() {
		a.prefs.window.Show()
		a.prefs.window.Focus()
		a.prefs.loadCounts()
		return
	}
	w := &preferencesWindow{app: a}
	a.prefs = w
	w.window = desktop.OpenWindow(a.scope, desktop.WindowOptions{
		Title: "EcoPaste", Key: "preferences", Width: 504, Height: 420, Material: desktop.WindowMaterialMica,
		Constraints: core.WindowConstraints{MinWidth: 480, MinHeight: 380, MaxWidth: 780, MaxHeight: 820},
	}, w.render)
	w.window.Focus()
	w.loadCounts()
}

func (w *preferencesWindow) loadCounts() {
	w.app.jobs.Go(func() {
		counts, err := w.app.store.DB.Counts(w.app.ctx)
		if err == nil {
			w.scope.Post(func() { w.counts.Set(counts) })
		}
	})
}

func (w *preferencesWindow) render(cx *core.Scope) core.Node {
	w.scope = cx
	desktop.CurrentWindow(cx).OnClosing(cx, func(closing *desktop.WindowClosing) {
		if w.busy.Get() {
			closing.Cancel()
			return
		}
		if w.app.prefs == w {
			w.app.prefs = nil
		}
	})
	w.tab = core.NewSignal(cx, 0)
	w.sheet = core.NewSignal(cx, (*prompt)(nil))
	w.message = core.NewSignal(cx, "")
	w.busy = core.NewSignal(cx, false)
	w.counts = core.NewSignal(cx, database.ItemCounts{})
	measured := core.NewSignal(cx, core.Points(0))
	var lastHeight, lastAvailable core.Points
	cx.Effect(func() {
		pageHeight := measured.Get()
		env := cx.Env()
		frame := desktop.Frame(cx)
		if pageHeight <= 0 || frame.Height <= 0 || env.Minimized() || env.Maximized() || env.FullScreen() {
			return
		}
		area := workArea(env.Display())
		if area.Size.Height == 0 || (lastHeight == pageHeight && lastAvailable == area.Size.Height) {
			return
		}
		lastHeight, lastAvailable = pageHeight, area.Size.Height
		chrome := max(0, min(100, frame.Height-env.Window().Height))
		target := preferencesFrame(frame, area, chrome, pageHeight)
		if target.Height > 0 && (target.Height != frame.Height || target.Move) {
			desktop.SetWindowFrame(cx, target)
		}
	})
	cx.OnKey("escape", func() {
		if w.sheet.Get() != nil {
			w.sheet.Set(nil)
			return
		}
		if !w.busy.Get() {
			w.window.Close()
		}
	})
	cx.Effect(func() {
		if w.message.Get() != "" && !w.busy.Get() {
			cx.AfterFunc(5800*time.Millisecond, func() { w.message.Set("") })
		}
	})
	return core.View{TestID: "preferences", Class: "flex-1", Children: []core.Node{
		core.Dynamic(func(cx *core.Scope) core.Node {
			cfg := w.app.config.Get()
			c := palette(cx)
			return core.View{Class: "flex-1", Style: core.Style{Background: c.surface}, Children: []core.Node{
				w.tabs(c),
				core.Dynamic(func(cx *core.Scope) core.Node {
					page := w.pages(c, *cfg)
					return core.Scroll{Class: "flex-1", Children: []core.Node{
						core.View{Class: "px-7 pt-5 pb-6 gap-5", Children: page, OnLayout: func(b core.Bounds) { measured.Set(b.Size.Height) }},
					}}
				}),
				core.Show{When: func() bool { return w.message.Get() != "" }, Then: func(*core.Scope) core.Node {
					return core.View{Class: "px-7 pb-3", Children: []core.Node{core.Text{Role: core.RoleStatus,
						MaxLines: 3, ContentFunc: w.message.Get, Style: core.Style{FontSize: 12, LineHeight: 17, Color: c.ink}}}}
				}},
			}}
		}),
		core.Dynamic(func(cx *core.Scope) core.Node {
			if req := w.sheet.Get(); req != nil {
				return dialog(cx, palette(cx), req, func() { w.sheet.Set(nil) })
			}
			return core.View{}
		}),
	}}
}

func (w *preferencesWindow) tabs(c colors) core.Node {
	labels := []i18n.Key{i18n.SettingsTabGeneral, i18n.SettingsTabAppearance, i18n.SettingsTabClipboard, i18n.SettingsTabInteraction,
		i18n.SettingsTabData, i18n.SettingsTabSystem, i18n.SettingsTabAbout}
	icons := []*core.SVG{tabler.Settings(), tabler.Palette(), tabler.Clipboard(), tabler.Keyboard(), tabler.Database(), tabler.DeviceDesktop(), tabler.InfoCircle()}
	var tabs []core.Node
	for index, key := range labels {
		name := i18n.T(key)
		active := func() bool { return w.tab.Get() == index }
		color := func() core.Color {
			if active() {
				return c.accent
			}
			return c.muted
		}
		tabs = append(tabs, core.View{Class: "flex-1 cursor-pointer justify-center items-center gap-1 hover:bg-zinc-500/10",
			Role: core.RoleTab, Label: name, Selected: active,
			StyleFunc: func() core.Style {
				s := core.Style{Height: core.Pt(54), CornerRadius: 11}
				if active() {
					s.Background = c.line
				}
				return s
			},
			OnPress: func(core.PressEvent) {
				w.tab.Set(index)
				if index == 4 {
					w.loadCounts()
				}
			},
			Children: []core.Node{
				core.Icon{SVG: icons[index], StyleFunc: func() core.Style { return core.Style{Width: core.Pt(20), Height: core.Pt(20), Color: color()} }},
				core.Text{Content: name, MaxLines: 1, AdjustsFontSizeToFit: true, MinimumFontScale: .88, StyleFunc: func() core.Style { return core.Style{Color: color(), FontSize: 12} }},
			},
		})
	}
	return core.View{Role: core.RoleTabList, Class: "flex-row items-center px-3 py-2 gap-1 border-b", Style: core.Style{BorderColor: c.line}, Children: tabs}
}

func (w *preferencesWindow) apply(change func(*settings.Settings)) {
	previous := w.app.config.GetUntracked()
	next := w.app.preferences.Snapshot()
	next.General.AutoStart = previous.General.AutoStart
	change(&next)
	changedStart := previous.General.AutoStart != next.General.AutoStart
	if changedStart {
		if err := native.SetAutoStart(next.General.AutoStart); err != nil {
			w.message.Set(tr("无法修改登录启动项", "Could not change startup preference"))
			return
		}
	}
	if err := w.app.preferences.Replace(next); err != nil {
		if changedStart {
			_ = native.SetAutoStart(previous.General.AutoStart)
		}
		w.message.Set(tr("设置未保存，请检查输入和存储权限", "Could not save. Check the value and directory permissions."))
		return
	}
	if previous.Appearance != next.Appearance {
		w.app.applyAppearance(next.Appearance)
	}
	w.app.config.Set(&next)
	if previous.General.TrayIcon != next.General.TrayIcon || previous.Shortcuts != next.Shortcuts {
		w.app.scope.Post(func() { w.app.syncDesktop(previous) })
	}
	if previous.Clipboard.History != next.Clipboard.History {
		w.app.cleanup()
	}
	if previous.Clipboard.Content.Sort != next.Clipboard.Content.Sort {
		w.app.panel.reload(false)
	}
	if previous.Clipboard.Sensitive != next.Clipboard.Sensitive {
		w.app.panel.closePreview()
	}
}

func section(c colors, name string, rows ...core.Node) core.Node {
	var stack []core.Node
	for i, row := range rows {
		if i > 0 {
			stack = append(stack, core.View{Class: "mx-4", Style: core.Style{Height: core.Pt(1), Background: c.line}})
		}
		stack = append(stack, row)
	}
	var parts []core.Node
	if name != "" {
		parts = append(parts, core.Text{Class: "pl-0.5", Content: name, Style: core.Style{FontSize: 13, FontWeight: 600, Color: c.ink}})
	}
	parts = append(parts, core.View{Class: "overflow-hidden", Style: core.Style{CornerRadius: 12, Background: c.card}, Children: stack})
	return core.View{Class: "gap-2", Children: parts}
}

func settingRow(c colors, title, detail string, control core.Node) core.Node {
	labels := []core.Node{core.Text{Content: title, Style: core.Style{FontSize: 13.5, LineHeight: 19, Color: c.ink}}}
	if detail != "" {
		labels = append(labels, core.Text{Content: detail, MaxLines: 3, Style: core.Style{FontSize: 12, LineHeight: 17, Color: c.detail}})
	}
	return core.View{Class: "flex-row items-center px-4 py-2 gap-3", Style: core.Style{MinHeight: core.Pt(44)}, Children: []core.Node{
		core.View{Class: "flex-1 gap-0.5", Children: labels}, control,
	}}
}

func (w *preferencesWindow) toggle(c colors, title string, on bool, set func(*settings.Settings, bool)) core.Node {
	bg := core.RGBA(0x85858e, .42)
	if on {
		bg = core.RGB(0x0a73e8)
	}
	side := "items-start"
	if on {
		side = "items-end"
	}
	return settingRow(c, title, "", base.Switch{
		Label: title, Checked: func() bool { return on }, OnChange: func(v bool) { w.apply(func(s *settings.Settings) { set(s, v) }) },
		Class: "cursor-pointer py-0.5", TrackClass: "justify-center " + side,
		TrackStyle: core.Style{Width: core.Pt(38), Height: core.Pt(23), CornerRadius: 12, Padding: core.Edges{Left: 2, Right: 2}, Background: bg},
		ThumbStyle: core.Style{Width: core.Pt(19), Height: core.Pt(19), CornerRadius: 10, Background: white},
	})
}

type choice[T comparable] struct {
	label string
	value T
}

func picker[T comparable](w *preferencesWindow, c colors, title string, current T, options []choice[T], set func(*settings.Settings, T)) core.Node {
	value := tr("自定义", "Custom")
	for _, option := range options {
		if option.value == current {
			value = option.label
			break
		}
	}
	return settingRow(c, title, "", core.View{Role: core.RoleButton, Label: title, Class: "flex-row items-center gap-2 px-2.5 cursor-pointer hover:opacity-80",
		Style: core.Style{Height: core.Pt(28), CornerRadius: 7, Background: c.field, BorderColor: c.line, BorderWidth: 1},
		OnPress: func(e core.PressEvent) {
			var menu []desktop.MenuItem
			for _, option := range options {
				menu = append(menu, desktop.MenuItem{Label: option.label, Checked: option.value == current, Checkable: true,
					OnSelect: func() {
						if current != option.value {
							w.apply(func(cfg *settings.Settings) { set(cfg, option.value) })
						}
					},
				})
			}
			desktop.PopupMenu(w.scope, menu, core.Point{X: e.PagePosition.X - e.Position.X, Y: e.PagePosition.Y - e.Position.Y + 28}, nil)
		},
		Children: []core.Node{core.Text{Content: value, Style: core.Style{Color: c.ink, FontSize: 13}}, glyph(tabler.ChevronDown(), 14, c.muted)},
	})
}

// NSGo reports an outer Windows frame and a content size. Keep the chrome
// separate when following the active settings page, anchored at the top.
func preferencesFrame(current desktop.WindowFrame, area core.Bounds, chrome, page core.Points) desktop.WindowFrame {
	if area.Size.Height <= 0 || current.Width <= 0 {
		return desktop.WindowFrame{}
	}
	const nav = 71
	height := min(max(nav+page, 420), 680) + chrome
	height = min(height, max(380+chrome, area.Size.Height-24))
	next := desktop.WindowFrame{Height: height}
	bottom := area.Origin.Y + area.Size.Height - 12
	if current.Y+height > bottom {
		next.X = current.X
		next.Y = max(area.Origin.Y, bottom-height)
		next.Move = next.Y != current.Y
	}
	return next
}
