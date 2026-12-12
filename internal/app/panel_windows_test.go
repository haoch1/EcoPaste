package app

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func TestTimestamp(t *testing.T) {
	now := time.Date(2026, 12, 1, 18, 0, 0, 0, time.FixedZone("CST", 8*3600))
	for delta, want := range map[int]string{0: "18:00", -1: "11-30 18:00", -365: "2025-12-01 18:00"} {
		if got := stamp(now.AddDate(0, 0, delta).UTC(), now); got != want {
			t.Errorf("got %s want %s", got, want)
		}
	}
}

func TestSwatch(t *testing.T) {
	for _, s := range []string{"#123", "#112233", "#112233ff"} {
		if c, ok := swatch(s); !ok || c != core.RGB(0x112233) {
			t.Fatal(s)
		}
	}
	if _, ok := swatch("#fffff"); ok {
		t.Fatal("invalid color")
	}
}

// TestWindowsPanel opens only the production panel in a disposable database.
// No clipboard listener, global shortcuts or real user records are involved.
func TestWindowsPanel(t *testing.T) {
	out := os.Getenv("ECOPASTE_SMOKE_DIR")
	if out == "" {
		t.Skip("需要独立 Windows 桌面")
	}
	logo, err := os.ReadFile("../../cmd/ecopaste/Icon.png")
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(t.TempDir(), logo)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	photo, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "src/image/png/testdata/benchRGB.png"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "产品说明.pdf")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, data := range []clipboard.Payload{
		{Text: "周五下午两点，会议室 A"},
		{Text: "#1677FF"},
		{Files: []string{path}},
		{Text: "https://github.com/haoch1/EcoPaste"},
		{PNG: photo},
		{Text: "剪贴板支持搜索、收藏和置顶"},
	} {
		if ok, err := a.store.Capture(t.Context(), data, clipboard.Source{}); !ok || err != nil {
			t.Fatal("fixture", err)
		}
	}
	result, err := a.store.DB.Page(context.Background(), database.Query{})
	if err != nil || result.Total != 6 {
		t.Fatal("fixture query", err)
	}
	if _, err := a.store.DB.TogglePinned(t.Context(), result.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.DB.ToggleFavorite(t.Context(), result.Items[2].ID); err != nil {
		t.Fatal(err)
	}

	captured := make(chan bool, 1)
	nsgo.Run(func(cx *core.Scope) {
		desktop.SetShutdownMode(cx, desktop.ShutdownOnExplicit)
		a.open(cx)
		a.panel.pinned.Set(true)
		a.show()
		cx.AfterFunc(2*time.Second, func() {
			if a.panel.page.Get().Total != 6 || !a.window.Visible() {
				t.Error("主面板未加载")
				cx.Quit()
				return
			}
			a.panel.move(1)
			a.panel.hover.Set(a.panel.current())
			cx.AfterFunc(350*time.Millisecond, func() {
				a.panel.surface.Capture(nil, func(data []byte, err error) {
					if err != nil {
						t.Error(err)
						cx.Quit()
						return
					}
					if err := os.WriteFile(filepath.Join(out, "panel.png"), data, 0600); err != nil {
						t.Error(err)
					}
					img, err := png.Decode(bytes.NewReader(data))
					if err != nil || img.Bounds().Dx() < 400 || img.Bounds().Dy() < 520 {
						t.Error("主面板尺寸异常", err)
					} else {
						t.Log("主面板像素尺寸", img.Bounds())
						colors := make(map[uint32]bool)
						for y := 0; y < img.Bounds().Dy(); y += 4 {
							for x := 0; x < img.Bounds().Dx(); x += 4 {
								r, g, b, _ := img.At(x, y).RGBA()
								colors[(r>>8)<<16|(g>>8)<<8|b>>8] = true
							}
						}
						if len(colors) < 30 {
							t.Errorf("窗口截图可能是空白的，颜色数量 %d", len(colors))
						}
					}
					captured <- true
					a.panel.searchFor("收藏")
					cx.AfterFunc(650*time.Millisecond, func() {
						if a.panel.page.Get().Total != 1 || a.panel.current() != result.Items[0].ID {
							t.Error("搜索与选中状态不一致")
						}
						cx.Quit()
					})
				})
			})
		})
	}, nsgo.Appearance(core.AppearanceLight), nsgo.InstanceKey("test-panel"))
	select {
	case <-captured:
	default:
		t.Error("没有收到面板截图")
	}
}
