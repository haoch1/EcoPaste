package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const panelTimeout = 4 * time.Second

type historyUI struct {
	*nsgotest.Surface
	host  *nsgotest.App
	panel *panel
}

// Mount only the panel. The real clipboard listener, shortcuts, and tray
// belong to Application.Run and are deliberately outside this fixture.
func testPanel(t *testing.T, count int) historyUI {
	t.Helper()
	lang := i18n.Current()
	t.Cleanup(func() { i18n.SetLanguage(string(lang)) })
	a, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	for i := count; i > 0; i-- {
		text := fmt.Sprintf("示例记录 %03d", i)
		if ok, err := a.store.Capture(t.Context(), clipboard.Payload{Text: text}, clipboard.Source{}); !ok || err != nil {
			t.Fatalf("写入 %q 失败，已保存=%t，错误=%v", text, ok, err)
		}
	}
	host := nsgotest.StartApp(t, func(cx *core.Scope) {
		a.open(cx)
		a.window.Show()
		a.panel.reload(false)
	}, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop, Locale: "zh-CN"}))
	ui := historyUI{Surface: host.Surface("id:history-panel"), host: host, panel: a.panel}
	ui.WaitFor(fmt.Sprintf("text:%d 条记录", count), panelTimeout)
	return ui
}

func (ui historyUI) filterBy(label string) {
	ui.Press("label:筛选")
	ui.host.ChoosePopup(label)
}

func TestHistoryInteractions(t *testing.T) {
	ui := testPanel(t, 3)
	ui.Focus("label:搜索剪贴板")
	ui.Key("down")
	if got := ui.panel.selected.Get(); got != 1 {
		t.Fatalf("向下选择后索引为 %d，期望 1", got)
	}
	ui.Key("ctrl+d")
	ui.WaitUntil(panelTimeout, func() bool {
		items := ui.panel.page.Get().Items
		return len(items) == 3 && items[1].IsFavorite
	})
	ui.Press("label:收藏")
	ui.WaitFor("text:1 条记录", panelTimeout)
	ui.Find("label:示例记录 002")

	ui.filterBy("图片")
	ui.WaitFor("text:收藏中没有图片记录", panelTimeout)
	ui.Find("text:图片 · 0 条记录")
	ui.Press("label:全部")
	ui.WaitFor("text:暂无图片记录", panelTimeout)
	ui.filterBy("全部")
	ui.WaitFor("text:3 条记录", panelTimeout)

	ui.Type("label:搜索剪贴板", "003")
	ui.WaitFor("text:1 条记录", panelTimeout)
	ui.Find("label:示例记录 003")
	ui.Key("escape")
	ui.WaitFor("text:3 条记录", panelTimeout)
	ui.WaitForGone("label:清空搜索", panelTimeout)
}

func TestHistoryEmptyStates(t *testing.T) {
	ui := testPanel(t, 0)
	ui.Find("text:暂无剪贴板记录")
	ui.Press("label:收藏")
	ui.WaitFor("text:暂无收藏记录", panelTimeout)
	ui.Type("label:搜索剪贴板", "示例")
	ui.WaitFor("text:没有匹配结果", panelTimeout)
	ui.Press("label:清空搜索")
	ui.WaitFor("text:暂无收藏记录", panelTimeout)
}

func TestHistoryGroups(t *testing.T) {
	ui := testPanel(t, 3)
	ui.Press("label:新建分组…")
	ui.WaitFor("label:分组名称", panelTimeout)
	ui.Press("label:保存")
	ui.WaitFor("text:请填写此项", panelTimeout)
	ui.Type("label:分组名称", "工作")
	ui.Press("label:保存")
	ui.WaitFor("label:工作", panelTimeout)
	ui.Press("label:工作")
	ui.WaitFor("text:该分组暂无记录", panelTimeout)

	ui.Press("label:全部")
	ui.WaitFor("text:3 条记录", panelTimeout)
	ui.RightClick("label:示例记录 002")
	ui.host.ChoosePopup("移动到分组", "工作")
	ui.WaitUntil(panelTimeout, func() bool {
		items := ui.panel.page.Get().Items
		return len(items) == 3 && items[1].GroupID != nil
	})
	ui.Press("label:工作")
	ui.WaitFor("text:1 条记录", panelTimeout)
	ui.Find("label:示例记录 002")
	ui.filterBy("图片")
	ui.WaitFor("text:该分组下没有图片记录", panelTimeout)
	ui.filterBy("全部")
	ui.WaitFor("text:1 条记录", panelTimeout)

	ui.RightClick("label:工作")
	ui.host.ChoosePopup("删除当前分组…")
	ui.WaitFor("text:删除“工作”分组？", panelTimeout)
	ui.Press("label:删除")
	ui.WaitForGone("label:工作", panelTimeout)
	ui.WaitFor("text:3 条记录", panelTimeout)
	ui.Find("label:示例记录 002")
}

func TestPanelAndItemPinsAreIndependent(t *testing.T) {
	ui := testPanel(t, 1)
	p := ui.panel
	ui.Focus("label:搜索剪贴板")
	before := p.pinned.Get()
	ui.Key("ctrl+p")
	if p.pinned.Get() == before || p.page.Get().Items[0].IsPinned {
		t.Fatal("窗口固定不应修改记录")
	}
	ui.Key("ctrl+t")
	ui.WaitUntil(panelTimeout, func() bool { return len(p.page.Get().Items) == 1 && p.page.Get().Items[0].IsPinned })
	ui.Key("ctrl+delete")
	ui.WaitFor("text:"+i18n.T(i18n.ErrorDeletePinned), panelTimeout)
	if p.sheet.Get() != nil || p.pinned.Get() == before {
		t.Fatal("置顶记录必须受保护，窗口固定状态保持不变")
	}
}

func TestHistoryConfirmDelete(t *testing.T) {
	ui := testPanel(t, 1)
	ui.Focus("label:搜索剪贴板")
	ui.Key("ctrl+delete")
	ui.WaitFor("text:删除这条记录？", panelTimeout)
	ui.Press("label:取消")
	ui.WaitForGone("text:删除这条记录？", panelTimeout)
	ui.Find("label:示例记录 001")
	ui.Key("ctrl+delete")
	ui.WaitFor("text:删除这条记录？", panelTimeout)
	ui.Press("label:删除")
	ui.WaitFor("text:0 条记录", panelTimeout)
	ui.WaitFor("text:暂无剪贴板记录", panelTimeout)
	ui.WaitForGone("label:示例记录 001", panelTimeout)
}

func TestHistoryClearKeepsProtectedItems(t *testing.T) {
	ui := testPanel(t, 3)
	ui.Focus("label:搜索剪贴板")
	ui.Key("ctrl+t")
	ui.WaitUntil(panelTimeout, func() bool {
		items := ui.panel.page.Get().Items
		return len(items) == 3 && items[0].IsPinned
	})
	ui.Key("down")
	ui.Key("ctrl+d")
	ui.WaitUntil(panelTimeout, func() bool {
		items := ui.panel.page.Get().Items
		return len(items) == 3 && items[1].IsFavorite
	})
	ui.Press("label:清除历史…")
	ui.WaitFor("text:清除历史记录？", panelTimeout)
	ui.Press("label:清除历史")
	ui.WaitFor("text:2 条记录", panelTimeout)
	ui.Find("label:示例记录 001")
	ui.Find("label:示例记录 002")
	ui.WaitForGone("label:示例记录 003", panelTimeout)
}

func TestKeyboardPagination(t *testing.T) {
	const count = pageSize + 4
	ui := testPanel(t, count)
	p := ui.panel
	ui.Focus("label:搜索剪贴板")
	for range (pageSize - 5) / 5 {
		ui.Key("pagedown")
	}
	ui.WaitUntil(panelTimeout, func() bool { return len(p.page.Get().Items) == count })
	ui.Key("pagedown")
	ui.Key("pagedown")
	last := fmt.Sprintf("label:示例记录 %03d", count)
	ui.WaitFor(last, panelTimeout)
	id := p.current()
	if id == "" || p.selected.Get() != count-1 {
		t.Fatal("未选中最后一条记录")
	}
	ui.Key("ctrl+t")
	ui.WaitUntil(panelTimeout, func() bool {
		items := p.page.Get().Items
		return p.selected.Get() == 0 && len(items) > 0 && items[0].ID == id && items[0].IsPinned
	})
	ui.WaitFor(last, panelTimeout)
}

func TestPreviewTracksSelectionAndClipping(t *testing.T) {
	ui := testPanel(t, 24)
	p := ui.panel
	ui.Focus("label:搜索剪贴板")
	ui.Key("ctrl+space")
	defer func() {
		if t.Failed() {
			b, ok := p.list.Bounds()
			t.Logf("previewing=%v visible=%v value=%+v mounted=%v list=%+v anchor=%+v rows=%d", p.previewing, p.preview.Visible(), p.previewValue.Get(), ok, b, p.previewAnchor, len(p.rows))
		}
	}()
	showing := func(text string) bool {
		v := p.previewValue.Get()
		return p.preview.Visible() && v != nil && v.text == text
	}
	ui.WaitUntil(panelTimeout, func() bool { return showing("示例记录 001") })
	before := p.previewAnchor
	ui.Key("down")
	ui.WaitUntil(panelTimeout, func() bool { return showing("示例记录 002") && p.previewAnchor.Origin.Y > before.Origin.Y })
	ui.ScrollTo("id:history-list", core.Point{Y: 700})
	ui.WaitUntil(panelTimeout, func() bool { return p.previewing && !p.preview.Visible() })
	ui.ScrollTo("id:history-list", core.Point{})
	ui.WaitUntil(panelTimeout, func() bool { return showing("示例记录 002") })
	ui.Key("escape")
	ui.WaitUntil(panelTimeout, func() bool { return !p.previewing && !p.preview.Visible() && p.previewValue.Get() == nil })
}

func TestPreviewAnchorUsesOnlyVisibleHeight(t *testing.T) {
	panel := core.Bounds{Origin: core.Point{X: -440, Y: 90}, Size: core.Size{Width: 420, Height: 612}}
	viewport := core.Bounds{Origin: core.Point{Y: 97}, Size: core.Size{Height: 481}}
	for _, tc := range []struct{ y, h, top, height core.Points }{
		{20, 77, 0, 0}, {84, 97, 187, 84}, {175, 98, 265, 98}, {550, 98, 640, 28}, {578, 73, 0, 0},
	} {
		r, ok := visibleAnchor(panel, viewport, core.Bounds{Origin: core.Point{Y: tc.y}, Size: core.Size{Height: tc.h}})
		if ok != (tc.height > 0) || r.Origin.Y != tc.top || r.Size.Height != tc.height || (ok && (r.Origin.X != -440 || r.Size.Width != 420)) {
			t.Errorf("row %+v, anchor %+v, visible %t", tc, r, ok)
		}
	}
}

func TestPreviewFitsContent(t *testing.T) {
	if s := previewSize(core.Size{}, 22, 800); s.Width != 380 || s.Height != 96 {
		t.Fatal("short link", s)
	}
	if s := previewSize(core.Size{}, 1800, 800); s.Height != 460 {
		t.Fatal("long document", s)
	}
	if s := previewSize(core.Size{Width: 640, Height: 288}, 0, 800); s.Width != 420 || s.Height != 245 {
		t.Fatal("landscape", s)
	}
	if s := previewSize(core.Size{Width: 100, Height: 2000}, 0, 350); s.Width != 270 || s.Height != 326 {
		t.Fatal("portrait on a small screen", s)
	}
}
