// Package app ties the desktop surfaces and OS callbacks to a single store.
package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

const Shortcut = "alt+q"
const about = "EcoPaste 2.0.0 开发版\n\nWindows 原生剪贴板管理工具\n使用 Alt+Q 打开面板，回车粘贴。\n历史记录与图片仅保存在本机。\n\n基于 ayangweb/EcoPaste · Apache-2.0\ngithub.com/haoch1/EcoPaste"

type Application struct {
	root   string
	icon   []byte
	store  *clipboard.Store
	ctx    context.Context
	cancel context.CancelFunc
	jobs   sync.WaitGroup
	window *desktop.Window
	panel  *panel
}

func New(root string, icon []byte) (*Application, error) {
	s, e := clipboard.Open(root)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Application{root: root, icon: icon, store: s, ctx: ctx, cancel: cancel}, nil
}

func (a *Application) Close() {
	a.cancel()
	a.jobs.Wait()
	a.store.DB.Close()
}

func (a *Application) Run(cx *core.Scope) {
	desktop.SetShutdownMode(cx, desktop.ShutdownOnExplicit)
	a.open(cx)
	hotkey := desktop.RegisterHotKey(cx, Shortcut, a.toggle)
	cx.Effect(func() {
		switch hotkey.State() {
		case desktop.HotKeyTaken, desktop.HotKeyUnsupported:
			a.panel.notice("Alt+Q 不可用，请点击托盘图标打开")
		}
	})
	desktop.NewTray(cx, desktop.TrayOptions{
		Icon: a.icon, Tooltip: "EcoPaste · Alt+Q", OnClick: a.toggle,
		Menu: func() []desktop.MenuItem {
			return []desktop.MenuItem{
				{Label: "显示或隐藏面板", OnSelect: a.toggle},
				{Label: "打开数据目录", OnSelect: func() {
					if native.OpenFolder(a.root) != nil {
						native.Dialog("无法打开数据目录")
					}
				}},
				{Label: "关于 EcoPaste", OnSelect: func() { native.Dialog(about) }},
				{Separator: true},
				{Label: "退出 EcoPaste", Role: desktop.MenuQuit},
			}
		},
	})
	a.monitor(cx)
	a.show()
}

func (a *Application) open(cx *core.Scope) {
	a.panel = newPanel(cx, a)
	a.window = desktop.OpenPanel(cx, desktop.PanelOptions{
		Width: 420, Height: 580, Material: desktop.WindowMaterialAcrylic,
	}, a.panel.render)
}

func (a *Application) toggle() {
	if a.window.Visible() {
		a.window.Hide()
		return
	}
	a.show()
}

func (a *Application) show() {
	native.RememberCurrent()
	a.window.Show()
	p := a.panel
	p.search.Focus()
	p.reload(false)
}

func (a *Application) monitor(cx *core.Scope) {
	changed := make(chan struct{}, 1)
	a.jobs.Go(func() {
		if err := native.Listen(a.ctx, changed); err != nil {
			cx.Post(func() { native.Dialog("剪贴板监听启动失败，请退出后重试。") })
		}
	})
	a.jobs.Go(func() {
		var last uint32
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-changed:
			}
			// Several notifications can refer to the same delayed rendering.
			seq := native.Sequence()
			if seq != 0 && seq == last {
				continue
			}
			data, source, err := native.Snapshot()
			if errors.Is(err, native.ErrBusy) {
				select {
				case <-a.ctx.Done():
					return
				case <-time.After(100 * time.Millisecond):
				}
				data, source, err = native.Snapshot()
			}
			last = seq
			if err == nil {
				var saved bool
				saved, err = a.store.Capture(a.ctx, data, source)
				if saved {
					cx.Post(func() {
						// Hidden panels read the latest page just once, when reopened.
						if a.window.Visible() {
							a.panel.reload(false)
						}
					})
				}
			}
			if err != nil && a.ctx.Err() == nil {
				text := friendly(err)
				cx.Post(func() { a.panel.notice(text) })
			}
		}
	})
}

func friendly(err error) string {
	for _, known := range []error{native.ErrBusy, native.ErrChanged, native.ErrWrite, clipboard.ErrTooLarge, clipboard.ErrMissing, clipboard.ErrPlain, clipboard.ErrImage, clipboard.ErrCorrupt} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "操作失败，请检查目录权限与磁盘空间"
}
