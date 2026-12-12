package app

import (
	"bytes"
	"database/sql"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/database"
	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/haoch1/EcoPaste/internal/settings"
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

// A deterministic landscape exercises thumbnail sizing and color channels
// without downloading a photo or reading anything from the desktop.
func samplePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 640, 288))
	for x := 0; x < 640; x++ {
		for y := 0; y < 288; y++ {
			u, v := float64(x)/640, float64(y)/288
			sky := math.Min(1, v*1.7)
			c := color.RGBA{uint8(82 + 166*sky), uint8(152 + 72*sky), uint8(231 - 25*sky), 255}
			if math.Hypot((u-.66)*640, (v-.35)*288) < 30 {
				c = color.RGBA{255, 248, 215, 255}
			}
			for i, ridge := range []color.RGBA{{158, 178, 205, 255}, {91, 144, 188, 255}, {39, 98, 149, 255}, {23, 58, 100, 255}} {
				z := float64(i)
				if v > .46+.14*z+.09*math.Sin(u*6+z*2)+.04*math.Cos(u*15+z)+.022*math.Sin(u*32+z) {
					c = ridge
				}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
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
	cfg := a.preferences.Snapshot()
	cfg.Appearance.Language = settings.LanguageZhCN
	cfg.Appearance.Theme = settings.ThemeLight
	if err := a.preferences.Replace(cfg); err != nil {
		t.Fatal(err)
	}
	group, err := a.store.DB.CreateGroup(t.Context(), "旅行")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.store.DB.CreateGroup(t.Context(), "工作"); err != nil {
		t.Fatal(err)
	}
	root := os.Getenv("SystemRoot")
	notes := native.SourceInfo(filepath.Join(root, "System32", "notepad.exe"))
	files := native.SourceInfo(filepath.Join(root, "explorer.exe"))
	paint := native.SourceInfo(filepath.Join(root, "System32", "mspaint.exe"))
	web := native.SourceInfo(filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"))
	path := filepath.Join(t.TempDir(), "大理徒步路线.pdf")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	entries := []struct {
		data   clipboard.Payload
		source clipboard.Source
	}{
		{clipboard.Payload{Text: "周六 08:30 在车站东广场集合"}, notes},
		{clipboard.Payload{Text: "https://github.com/ayangweb/EcoPaste"}, web},
		{clipboard.Payload{Text: "拍摄清单\n三脚架、广角镜头、备用电池"}, notes},
		{clipboard.Payload{Text: "#3388EF"}, paint},
		{clipboard.Payload{Files: []string{path}}, files},
		{clipboard.Payload{Text: "https://www.openstreetmap.org/"}, web},
		{clipboard.Payload{PNG: samplePNG(t)}, paint},
		{clipboard.Payload{Text: "大理 · 洱海骑行路线\n龙龛码头出发，沿生态廊道骑到喜洲。"}, notes},
	}
	for _, entry := range entries {
		if ok, err := a.store.Capture(t.Context(), entry.data, entry.source); !ok || err != nil {
			t.Fatal("fixture", err)
		}
	}
	// Space out the timestamps in the disposable history. Both IDs and all
	// display data still go through the production capture and query paths.
	db, err := sql.Open("sqlite", filepath.Join(a.root, "ecopaste.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	for index, minutes := range []int{182, 92, 51, 35, 22, 13, 5, 0} {
		at := now.Add(-time.Duration(minutes) * time.Minute).Format("2006-01-02T15:04:05.000000000Z")
		if _, err = db.Exec("UPDATE clipboard_items SET created_at=?, updated_at=? WHERE rowid=(SELECT rowid FROM clipboard_items ORDER BY rowid LIMIT 1 OFFSET ?)", at, at, index); err != nil {
			t.Fatal(err)
		}
	}
	result, err := a.store.DB.Page(t.Context(), database.Query{})
	if err != nil || result.Total != int64(len(entries)) {
		t.Fatal("fixture query", err)
	}
	if _, err := a.store.DB.TogglePinned(t.Context(), result.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.DB.ToggleFavorite(t.Context(), result.Items[2].ID); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 1, 3} {
		if err = a.store.DB.SetGroup(t.Context(), result.Items[i].ID, &group.ID); err != nil {
			t.Fatal(err)
		}
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	captured := make(chan bool, 1)
	nsgo.Run(func(cx *core.Scope) {
		desktop.SetShutdownMode(cx, desktop.ShutdownOnExplicit)
		a.open(cx)
		p := a.panel
		p.pinned.Set(true)
		a.show()
		var imageAnchor core.Bounds
		type shot struct {
			name   string
			enter  func()
			verify func() bool
			prefs  bool
		}
		stages := []shot{
			{"panel", nil, func() bool {
				if h, ok := desktop.NativeWindow(p.surface); !ok {
					t.Error("缺少主窗口句柄")
				} else if err := validatePanelRegion(h.Handle, p.surface.Env().PixelRatio()); err != nil {
					t.Error(err)
				}
				groups := p.groups.Get()
				return p.page.Get().Total == int64(len(entries)) && len(groups) == 2 && groups[0].ID == group.ID && groups[1].Name == "工作" && a.window.Visible()
			}, false},
			{"preview", func() { p.move(1); p.togglePreview() }, func() bool {
				imageAnchor = p.previewAnchor
				return p.preview.Visible() && p.previewValue.Get() != nil && p.previewValue.Get().image != "" && imageAnchor.Size.Height > 0
			}, false},
			{"preview-link", func() { p.move(1) }, func() bool {
				v := p.previewValue.Get()
				return p.preview.Visible() && v != nil && v.text == "https://www.openstreetmap.org/" && p.previewAnchor.Origin.Y > imageAnchor.Origin.Y
			}, false},
			{"search", func() { p.searchFor("大理") }, func() bool { return !p.loading.Get() && p.page.Get().Total == 2 && p.current() == result.Items[0].ID }, false},
			{"empty", func() { p.searchFor("山城夜景") }, func() bool { return !p.loading.Get() && p.page.Get().Total == 0 && p.current() == "" }, false},
			{"group", func() { p.searchFor(""); p.collection(group.ID, false) }, func() bool { return !p.loading.Get() && p.page.Get().Total == 3 }, false},
			{"settings", a.showPreferences, func() bool { return a.prefs != nil && a.prefs.window.Visible() }, true},
		}
		for i, name := range []string{"appearance", "clipboard", "interaction", "data", "system", "about"} {
			stages = append(stages, shot{"settings-" + name, func() { a.prefs.tab.Set(i + 1) }, func() bool { return a.prefs.tab.Get() == i+1 }, true})
		}
		stages = append(stages, shot{"appearance-dark", func() {
			a.prefs.window.Close()
			a.applyAppearance(settings.Appearance{Language: settings.LanguageZhCN, Theme: settings.ThemeDark})
			p.collection("", false)
		}, func() bool { return p.surface.Env().Dark() && p.page.Get().Total == int64(len(entries)) }, false})
		var next func(int)
		next = func(index int) {
			if index >= len(stages) {
				captured <- true
				cx.Quit()
				return
			}
			scene := stages[index]
			if scene.enter != nil {
				scene.enter()
			}
			delay := 480 * time.Millisecond
			if index == 0 {
				delay = 1800 * time.Millisecond
			}
			cx.AfterFunc(delay, func() {
				if !scene.verify() {
					t.Errorf("%s 状态异常，当前列表 %d 条", scene.name, p.page.Get().Total)
				}
				surface := p.surface
				if scene.name == "preview" || scene.name == "preview-link" {
					if p.previewScope == nil {
						t.Error("预览窗口未创建")
						cx.Post(func() { next(index + 1) })
						return
					}
					surface = p.previewScope
				}
				if scene.prefs {
					if a.prefs == nil || a.prefs.scope == nil {
						cx.Quit()
						return
					}
					surface = a.prefs.scope
				}
				surface.Capture(nil, func(data []byte, err error) {
					if err != nil {
						t.Errorf("%s 截图错误 %v", scene.name, err)
					} else {
						checkSnapshot(t, out, scene.name, data, scene.prefs)
					}
					cx.Post(func() { next(index + 1) })
				})
			})
		}
		next(0)
	}, nsgo.Appearance(core.AppearanceLight), nsgo.InstanceKey("test-panel"))
	select {
	case <-captured:
	default:
		t.Error("未完成窗口截图")
	}
}

func checkSnapshot(t *testing.T, out, name string, data []byte, prefs bool) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(out, name+".png"), data, 0600); err != nil {
		t.Error(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Error(err)
		return
	}
	minW, minH := 400, 520
	if name == "preview" {
		minW, minH = 400, 230
	}
	if name == "preview-link" {
		minW, minH = 360, 92
		// A mostly empty monochrome view can be valid. Verify both the
		// header and the link, rather than counting antialiasing colors.
		if img.Bounds().Dy() > 160 {
			t.Errorf("短链接预览留白过多 %v", img.Bounds())
		}
		header, body := 0, 0
		for x := 0; x < img.Bounds().Dx(); x++ {
			h, b := false, false
			for y := 0; y < img.Bounds().Dy(); y++ {
				r, _, _, _ := img.At(x, y).RGBA()
				if r>>8 < 150 {
					if y < 48 {
						h = true
					} else {
						b = true
					}
				}
			}
			if h {
				header++
			}
			if b {
				body++
			}
		}
		if header < 20 || body < 100 {
			t.Errorf("预览缺少标题或链接文字 %d/%d", header, body)
		}
	}
	if prefs {
		minW, minH = 480, 350
	}
	if img.Bounds().Dx() < minW || img.Bounds().Dy() < minH {
		t.Errorf("%s 窗口尺寸异常 %v", name, img.Bounds())
	}
	colors := make(map[uint32]bool)
	for y := 0; y < img.Bounds().Dy(); y += 4 {
		for x := 0; x < img.Bounds().Dx(); x += 4 {
			r, g, b, _ := img.At(x, y).RGBA()
			colors[(r>>8)<<16|(g>>8)<<8|b>>8] = true
		}
	}
	if name != "preview-link" && len(colors) < 30 {
		t.Errorf("%s 截图可能是空白，颜色数量 %d", name, len(colors))
	}
	t.Log(name, img.Bounds())
}
