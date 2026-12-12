package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// Use the actual list and key bindings with NSGo's headless desktop driver.
// This never touches the OS clipboard or sends a keystroke into another app.
func testPanel(t *testing.T, count int) (*panel, *nsgotest.Surface) {
	t.Helper()
	a, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	for i := count; i > 0; i-- {
		text := fmt.Sprintf("示例记录 %03d", i)
		if ok, e := a.store.Capture(t.Context(), clipboard.Payload{Text: text}, clipboard.Source{}); !ok || e != nil {
			t.Fatal(e)
		}
	}
	ui := nsgotest.StartApp(t, func(cx *core.Scope) {
		a.open(cx)
		a.window.Show()
		a.panel.reload(false)
	}, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	panel := ui.Surface("index:1")
	panel.WaitFor(fmt.Sprintf("text:共 %d 项", count), 4*time.Second)
	return a.panel, panel
}

func TestHistoryInteractions(t *testing.T) {
	p, ui := testPanel(t, 3)
	ui.Focus("label:搜索剪贴板")
	ui.Key("down")
	if got := p.selected.Get(); got != 1 {
		t.Fatalf("arrow selected %d", got)
	}
	ui.Key("ctrl+d")
	ui.WaitUntil(3*time.Second, func() bool { return p.page.Get().Items[1].IsFavorite })
	ui.Press("label:收藏")
	ui.WaitFor("text:共 1 项", 3*time.Second)
	ui.Find("text:示例记录 002")
	ui.Press("label:图片")
	ui.WaitFor("text:共 0 项", 3*time.Second)
	ui.Press("label:图片")
	ui.WaitFor("text:共 1 项", 3*time.Second)
	ui.Press("label:历史")
	ui.WaitFor("text:共 3 项", 3*time.Second)
	ui.Type("label:搜索剪贴板", "003")
	ui.WaitFor("text:共 1 项", 3*time.Second)
	ui.Find("text:示例记录 003")
	ui.Key("escape")
	ui.WaitFor("text:共 3 项", 3*time.Second)
	ui.Key("ctrl+delete")
	ui.WaitFor("text:共 2 项", 3*time.Second)
	if ui.Exists("text:示例记录 001") {
		t.Error("删除后仍然显示旧记录")
	}
}

func TestKeyboardPagination(t *testing.T) {
	p, ui := testPanel(t, pageSize+4)
	ui.Focus("label:搜索剪贴板")
	for range 11 {
		ui.Key("pagedown")
	}
	ui.WaitUntil(4*time.Second, func() bool { return len(p.page.Get().Items) == pageSize+4 })
	for range 3 {
		ui.Key("pagedown")
	}
	ui.WaitFor("text:示例记录 064", 3*time.Second)
	if p.selected.Get() != 63 {
		t.Fatal("未选中最后一条记录")
	}
	ui.Key("ctrl+p")
	ui.WaitFor("text:示例记录 001", 3*time.Second)
	if p.selected.Get() != 0 || !p.page.Get().Items[0].IsPinned {
		t.Error("置顶后没有跟随原选中项")
	}
}
