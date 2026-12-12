package app

import (
	"testing"

	"github.com/haoch1/EcoPaste/internal/settings"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func TestSettingsShortcuts(t *testing.T) {
	cases := []struct {
		key  string
		mods core.Modifiers
		want string
	}{
		{"c", core.Modifiers{Alt: true}, "Alt+C"},
		{"space", core.Modifiers{Control: true, Shift: true}, "Ctrl+Shift+Space"},
		{"7", core.Modifiers{Control: true, Alt: true}, "Ctrl+Alt+7"},
		{"f12", core.Modifiers{}, "F12"},
		{"f13", core.Modifiers{}, ""},
		{"f", core.Modifiers{}, ""},
		{"shift", core.Modifiers{Shift: true}, ""},
		{"escape", core.Modifiers{Alt: true}, ""},
		{"z", core.Modifiers{Platform: true, Control: true}, ""},
	}
	for _, tc := range cases {
		got, ok := shortcutName(core.KeyEvent{Key: tc.key, Modifiers: tc.mods})
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("key %q, modifiers %+v: %q, %v", tc.key, tc.mods, got, ok)
		}
	}
}

func TestCollectionBarReservesControls(t *testing.T) {
	tabs := []collectionTab{{width: 27}, {width: 27}, {id: "work", width: 84}, {id: "other", width: 132}, {id: "active", width: 132}}
	for _, width := range []core.Points{300, 380, 420, 860} {
		visible, pad, gap, overflow := fitTabs(width, tabs, "active")
		if len(visible) < 3 || visible[0] != tabs[0] || visible[1] != tabs[1] || visible[len(visible)-1].id != "active" {
			t.Errorf("width %v hides selected group: %v", width, visible)
		}
		used := core.Points(12 + 8 + 26 + 5 + 20)
		if overflow {
			used += 26 + gap
		}
		for _, tab := range visible {
			used += tab.width + 16 + 2*pad + gap
		}
		if used > width {
			t.Errorf("%v > %v", used, width)
		}
		if width == 860 && (overflow || pad != 11 || gap != 5) {
			t.Error("wide panel unnecessarily compacted")
		}
	}
}

func TestSettingsFrameAdaptsToPage(t *testing.T) {
	frame := desktop.WindowFrame{X: 200, Y: 300, Width: 504, Height: 459}
	area := displayRect(0, 0, 1280, 800)
	compact := preferencesFrame(frame, area, 39, 145)
	if compact.Height != 459 || compact.Move {
		t.Fatalf("short page: %+v", compact)
	}
	tall := preferencesFrame(frame, area, 39, 1200)
	if !tall.Move || tall.X != frame.X || tall.Height != 719 || tall.Y+tall.Height > 788 {
		t.Fatalf("tall page: %+v", tall)
	}
}

func TestSettingsLanguageDensityAndRecording(t *testing.T) {
	ui := testPanel(t, 2)
	ui.Press("label:设置")
	prefs := ui.host.Surface("id:preferences")
	prefs.WaitFor("text:Alt+C", panelTimeout)
	prefs.Press("label:外观")
	prefs.Press("label:信息密度")
	ui.host.ChoosePopup("紧凑")
	prefs.WaitFor("text:紧凑", panelTimeout)
	prefs.Press("label:通用")
	prefs.Press("label:Alt+C")
	prefs.WaitFor("text:请按下快捷键", panelTimeout)
	prefs.Key("ctrl+shift+v")
	prefs.WaitFor("text:Ctrl+Shift+V", panelTimeout)
	cfg := ui.panel.app.preferences.Snapshot()
	if cfg.Clipboard.Display.Density != settings.DensityCompact || cfg.Shortcuts.OpenClipboard != "Ctrl+Shift+V" {
		t.Fatal("preferences not persisted")
	}
	prefs.Press("label:外观")
	prefs.Press("label:语言")
	ui.host.ChoosePopup("English")
	prefs.WaitFor("text:English", panelTimeout)
	if ui.panel.app.preferences.Snapshot().Appearance.Language != settings.LanguageEnUS {
		t.Fatal("language not applied")
	}
}
