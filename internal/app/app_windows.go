// Package app connects the EcoPaste history model to Windows desktop surfaces.
package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/haoch1/EcoPaste/internal/settings"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

type Application struct {
	placement   panelPlacement
	root        string
	icon        []byte
	store       *clipboard.Store
	preferences *settings.Store
	config      *core.Signal[*settings.Settings]
	ctx         context.Context
	cancel      context.CancelFunc
	jobs        sync.WaitGroup
	window      *desktop.Window
	panel       *panel
	scope       *core.Scope
	prefs       *preferencesWindow
	hotkeys     *core.Scope
	tray        *desktop.Tray
	paused      atomic.Bool
	cleaning    atomic.Bool
	Background  bool
}

func New(root string, icon []byte) (*Application, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	prefs, e := settings.Open(filepath.Join(root, settings.FileName))
	if e != nil {
		return nil, e
	}
	s, e := clipboard.Open(root)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Application{root: root, icon: icon, store: s, preferences: prefs, ctx: ctx, cancel: cancel}, nil
}

func (a *Application) Close() {
	a.cancel()
	a.jobs.Wait()
	a.store.DB.Close()
}

func tr(zh, en string) string {
	if i18n.Current() == i18n.LanguageEnUS {
		return en
	}
	return zh
}

func (a *Application) Run(cx *core.Scope) {
	desktop.SetShutdownMode(cx, desktop.ShutdownOnExplicit)
	initial := a.preferences.Snapshot()
	initial.General.AutoStart = native.AutoStart()
	a.mount(cx, initial)
	desktop.OnReopen(cx, a.show)
	desktop.OnQuitRequest(cx, func(*desktop.QuitRequest) {
		if a.window.Visible() {
			a.rememberPosition()
		}
	})
	a.syncDesktop(nil)
	a.monitor(cx)
	a.cleanup()
	if !a.Background {
		a.show()
	}
}

// Keep platform actions outside the view tree. Tests can mount the panel
// without registering shortcuts or starting a clipboard listener.
func (a *Application) open(cx *core.Scope) {
	a.mount(cx, a.preferences.Snapshot())
}
func (a *Application) mount(cx *core.Scope, initial settings.Settings) {
	a.scope = cx
	a.config = core.NewSignal(cx, &initial)
	a.applyAppearance(initial.Appearance)
	a.panel = newPanel(cx, a)
	width, height := panelSize(cx.Env().Display().VisibleFrame.Size)
	a.window = desktop.OpenPanel(cx, desktop.PanelOptions{Width: width, Height: height, Material: desktop.WindowMaterialAcrylic}, a.panel.render)
	a.panel.refreshGroups()
}

func panelSize(work core.Size) (core.Points, core.Points) {
	w, h := core.Points(420), core.Points(560+navHeight+navGap)
	if work.Width > 0 {
		w = min(w, max(300, work.Width-24))
	}
	if work.Height > 0 {
		h = min(h, max(300, work.Height-24))
	}
	return w, h
}

func (a *Application) applyAppearance(v settings.Appearance) {
	lang := i18n.ResolveLanguage(string(v.Language), a.scope.Env().Locale())
	i18n.SetLanguage(string(lang))
	theme := map[settings.Theme]core.Appearance{settings.ThemeAuto: core.AppearanceSystem, settings.ThemeDark: core.AppearanceDark, settings.ThemeLight: core.AppearanceLight}
	a.scope.SetAppearance(theme[v.Theme])
}

func (a *Application) syncDesktop(old *settings.Settings) {
	cfg := a.config.GetUntracked()
	if old == nil || old.Shortcuts != cfg.Shortcuts {
		if a.hotkeys != nil {
			a.hotkeys.Dispose()
		}
		// Register under the new child owner, never the settings button that
		// happened to trigger the update. Disposing the child releases both.
		keys := a.scope.Child()
		a.hotkeys = keys
		keys.Post(func() {
			for key, fn := range map[string]func(){cfg.Shortcuts.OpenClipboard: a.toggle, cfg.Shortcuts.OpenPreference: a.showPreferences} {
				if key == "" {
					continue
				}
				shortcut := desktop.RegisterHotKey(keys, strings.ToLower(key), fn)
				keys.Effect(func() {
					switch shortcut.State() {
					case desktop.HotKeyTaken, desktop.HotKeyUnsupported:
						a.panel.notice(key + tr(" 不可用，请在设置里更改", " unavailable, change it in Settings"))
						a.ensureTray()
					}
				})
			}
		})
	}
	if cfg.General.TrayIcon {
		a.ensureTray()
		a.tray.SetTooltip("EcoPaste · " + cfg.Shortcuts.OpenClipboard)
	} else if a.tray != nil && (old == nil || old.General.TrayIcon) {
		a.tray.Remove()
		a.tray = nil
	}
}

func (a *Application) ensureTray() {
	if a.tray != nil {
		return
	}
	a.tray = desktop.NewTray(a.scope, desktop.TrayOptions{Icon: a.icon, Tooltip: "EcoPaste", OnClick: a.toggle, Menu: func() []desktop.MenuItem {
		cfg := a.config.GetUntracked()
		pause := tr("暂停采集", "Pause Capture")
		if a.paused.Load() {
			pause = tr("继续采集", "Resume Capture")
		}
		return []desktop.MenuItem{
			{Label: tr("剪贴板", "Clipboard") + "    " + cfg.Shortcuts.OpenClipboard, OnSelect: a.toggle},
			{Label: tr("设置…", "Settings…") + "    " + cfg.Shortcuts.OpenPreference, OnSelect: a.showPreferences},
			{Separator: true},
			{Label: pause, OnSelect: func() { a.paused.Store(!a.paused.Load()) }},
			{Label: tr("读取当前剪贴板", "Capture Now"), OnSelect: func() { a.capture(true) }},
			{Separator: true},
			{Label: tr("退出 EcoPaste", "Quit EcoPaste"), Role: desktop.MenuQuit},
		}
	}})
}

func (a *Application) toggle() {
	if a.window.Visible() {
		a.panel.hide()
		return
	}
	if !a.store.SourceApps.BlocksWake(native.ForegroundApp()) {
		a.show()
	}
}

func (a *Application) show() {
	native.RememberCurrent()
	p := a.panel
	cfg := a.config.GetUntracked().Clipboard
	if !cfg.Window.RestoreSelection {
		p.favorite.Set(false)
		p.group.Set("")
		p.filter.Set("")
	}
	p.clock.Set(time.Now())
	a.showPositioned(cfg.Window.Position)
	p.reload(!cfg.Window.ScrollToTopOnOpen)
}

func (a *Application) monitor(cx *core.Scope) {
	changed := make(chan struct{}, 1)
	a.jobs.Go(func() {
		if err := native.Listen(a.ctx, changed); err != nil {
			cx.Post(func() {
				native.Dialog(tr("剪贴板监听启动失败，请退出后重试。", "Could not monitor the clipboard. Restart EcoPaste."))
			})
		}
	})
	a.jobs.Go(func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		var last uint32
		for {
			select {
			case <-a.ctx.Done():
				return
			case t := <-tick.C:
				cx.Post(func() {
					if a.window.Visible() {
						a.panel.clock.Set(t)
					}
					a.cleanup()
				})
			case <-changed:
				seq := native.Sequence()
				if seq != 0 && seq == last {
					continue
				}
				last = seq
				a.capture(false)
			}
		}
	})
}

func (a *Application) capture(manual bool) {
	if !manual && a.paused.Load() {
		return
	}
	capture := func() {
		cfg := a.preferences.Snapshot().Clipboard
		data, source, err := native.SnapshotWithPolicy(cfg.Capture.Order, a.store.SourceApps)
		if errors.Is(err, native.ErrBusy) {
			select {
			case <-a.ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
			data, source, err = native.SnapshotWithPolicy(cfg.Capture.Order, a.store.SourceApps)
		}
		var saved bool
		if err == nil && (manual || !a.paused.Load()) {
			saved, err = a.store.CaptureWith(a.ctx, data, source, cfg)
		}
		if a.ctx.Err() != nil {
			return
		}
		if saved || err != nil || manual {
			a.scope.Post(func() {
				if saved {
					if a.window.Visible() {
						a.panel.reload(true)
					}
					if cfg.History.MaxCount > 0 {
						a.cleanup()
					}
				}
				if manual {
					a.show()
				}
				if err != nil {
					a.panel.notice(friendly(err))
				}
			})
		}
	}
	if manual {
		a.jobs.Go(capture)
	} else {
		capture()
	}
}

func (a *Application) cleanup() {
	limit := a.config.GetUntracked().Clipboard.History
	older := clipboard.RetentionCutoff(limit.Retention, time.Now())
	if (older == nil && limit.MaxCount == 0) || !a.cleaning.CompareAndSwap(false, true) {
		return
	}
	a.jobs.Go(func() {
		defer a.cleaning.Store(false)
		err := a.store.CleanupHistory(a.ctx, older, int(limit.MaxCount))
		a.scope.Post(func() {
			if err != nil {
				a.panel.notice(friendly(err))
			} else if a.window.Visible() {
				a.panel.reload(true)
			}
		})
	})
}

func friendly(err error) string {
	if errors.Is(err, database.ErrProtected) {
		return tr("请先取消收藏或置顶", "Remove the favorite or pin before deleting")
	}
	for _, known := range []error{native.ErrBusy, native.ErrChanged, native.ErrWrite, clipboard.ErrTooLarge, clipboard.ErrMissing, clipboard.ErrPlain, clipboard.ErrImage, clipboard.ErrCorrupt} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "操作失败，请检查目录权限与磁盘空间"
}
