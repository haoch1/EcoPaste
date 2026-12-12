package app

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"

	"github.com/ayangweb/nsgo-iconify/icons/tabler"
	"github.com/haoch1/EcoPaste/internal/capture"
	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/haoch1/EcoPaste/internal/native"
	"github.com/haoch1/EcoPaste/internal/settings"
	"github.com/nsgo-dev/nsgo/core"
)

func (w *preferencesWindow) pages(c colors, cfg settings.Settings) []core.Node {
	t := i18n.T
	cb := cfg.Clipboard
	switch w.tab.Get() {
	case 0:
		return []core.Node{
			section(c, t(i18n.SettingsStartup),
				w.toggle(c, t(i18n.SettingsAutoStart), cfg.General.AutoStart, func(s *settings.Settings, v bool) { s.General.AutoStart = v })),
			section(c, tr("系统托盘", "System tray"),
				w.toggle(c, tr("显示托盘图标", "Show tray icon"), cfg.General.TrayIcon, func(s *settings.Settings, v bool) { s.General.TrayIcon = v })),
			section(c, t(i18n.SettingsShortcutsGroup),
				w.shortcut(c, t(i18n.SettingsOpenClipboard), cfg.Shortcuts.OpenClipboard, func(s *settings.Settings, v string) { s.Shortcuts.OpenClipboard = v }),
				w.shortcut(c, t(i18n.SettingsOpenPreference), cfg.Shortcuts.OpenPreference, func(s *settings.Settings, v string) { s.Shortcuts.OpenPreference = v })),
		}
	case 1:
		return []core.Node{
			section(c, t(i18n.SettingsAppearanceGroup),
				picker(w, c, t(i18n.SettingsTheme), cfg.Appearance.Theme, []choice[settings.Theme]{
					{t(i18n.SettingsThemeAuto), settings.ThemeAuto}, {t(i18n.SettingsThemeLight), settings.ThemeLight}, {t(i18n.SettingsThemeDark), settings.ThemeDark},
				}, func(s *settings.Settings, v settings.Theme) { s.Appearance.Theme = v }),
				picker(w, c, t(i18n.SettingsLanguage), cfg.Appearance.Language, []choice[settings.Language]{
					{t(i18n.SettingsLanguageAuto), settings.LanguageAuto}, {t(i18n.SettingsLanguageZh), settings.LanguageZhCN}, {t(i18n.SettingsLanguageEn), settings.LanguageEnUS},
				}, func(s *settings.Settings, v settings.Language) { s.Appearance.Language = v })),
			section(c, t(i18n.SettingsDisplayDensity),
				picker(w, c, t(i18n.SettingsDensityLevel), cb.Display.Density, []choice[settings.Density]{
					{t(i18n.SettingsDensityCompact), settings.DensityCompact}, {t(i18n.SettingsDensityStandard), settings.DensityStandard}, {t(i18n.SettingsDensityComfortable), settings.DensityComfortable},
				}, func(s *settings.Settings, v settings.Density) { s.Clipboard.Display.Density = v })),
		}
	case 2:
		return w.clipboardPage(c, cb)
	case 3:
		return []core.Node{
			section(c, t(i18n.SettingsWindowOpen),
				picker(w, c, t(i18n.SettingsPosition), cb.Window.Position, []choice[settings.WindowPosition]{
					{t(i18n.SettingsPositionFollow), settings.PositionFollowCursor}, {t(i18n.SettingsPositionCenter), settings.PositionCenter}, {t(i18n.SettingsPositionKeep), settings.PositionRemember},
				}, func(s *settings.Settings, v settings.WindowPosition) { s.Clipboard.Window.Position = v }),
				w.toggle(c, t(i18n.SettingsRestoreSelection), cb.Window.RestoreSelection, func(s *settings.Settings, v bool) { s.Clipboard.Window.RestoreSelection = v }),
				w.toggle(c, t(i18n.SettingsScrollTop), cb.Window.ScrollToTopOnOpen, func(s *settings.Settings, v bool) { s.Clipboard.Window.ScrollToTopOnOpen = v }),
				w.toggle(c, t(i18n.SettingsSearchClear), cb.Search.ClearOnHide, func(s *settings.Settings, v bool) { s.Clipboard.Search.ClearOnHide = v })),
			section(c, t(i18n.SettingsInteractionContent),
				picker(w, c, t(i18n.SettingsMouseLeft), cb.Content.AutoPaste, []choice[settings.AutoPaste]{
					{t(i18n.SettingsDisabled), settings.AutoPasteDisabled}, {t(i18n.SettingsSingleClickPaste), settings.AutoPasteSingleClickPaste},
					{t(i18n.SettingsDoubleClickPaste), settings.AutoPasteDoubleClickPaste}, {t(i18n.SettingsSingleClickCopy), settings.AutoPasteSingleClickCopy},
					{t(i18n.SettingsDoubleClickCopy), settings.AutoPasteDoubleClickCopy},
				}, func(s *settings.Settings, v settings.AutoPaste) { s.Clipboard.Content.AutoPaste = v }),
				w.toggle(c, t(i18n.SettingsAutoFavorite), cb.Content.AutoFavorite, func(s *settings.Settings, v bool) { s.Clipboard.Content.AutoFavorite = v }),
				w.toggle(c, t(i18n.SettingsShowOriginal), cb.Content.ShowOriginalPreview, func(s *settings.Settings, v bool) { s.Clipboard.Content.ShowOriginalPreview = v }),
				w.toggle(c, t(i18n.SettingsCopyTextPlain), cb.Content.CopyPlain, func(s *settings.Settings, v bool) { s.Clipboard.Content.CopyPlain = v }),
				w.toggle(c, t(i18n.SettingsCopyThenHide), cb.Content.CopyThenHideWindow, func(s *settings.Settings, v bool) { s.Clipboard.Content.CopyThenHideWindow = v })),
		}
	case 4:
		return w.dataPage(c, cb)
	case 5:
		return w.systemPage(c)
	default:
		return w.aboutPage(c)
	}
}

func (w *preferencesWindow) clipboardPage(c colors, cb settings.Clipboard) []core.Node {
	t := i18n.T
	sizes := func(current uint32, values ...uint32) []choice[uint32] {
		var choices []choice[uint32]
		found := false
		for _, v := range values {
			found = found || v == current
			choices = append(choices, choice[uint32]{fmt.Sprintf("%d MB", v), v})
		}
		if !found {
			choices = append(choices, choice[uint32]{fmt.Sprintf("%d MB", current), current})
		}
		return choices
	}
	retention := []choice[settings.Retention]{
		{t(i18n.SettingsRetentionForever), settings.Retention{Unit: settings.RetentionForever}},
		{t(i18n.SettingsRetention1Hour), settings.Retention{Value: 1, Unit: settings.RetentionHours}},
		{t(i18n.SettingsRetention6Hours), settings.Retention{Value: 6, Unit: settings.RetentionHours}},
		{t(i18n.SettingsRetention1Day), settings.Retention{Value: 1, Unit: settings.RetentionDays}},
		{t(i18n.SettingsRetention3Days), settings.Retention{Value: 3, Unit: settings.RetentionDays}},
		{t(i18n.SettingsRetention7Days), settings.Retention{Value: 7, Unit: settings.RetentionDays}},
		{t(i18n.SettingsRetention2Weeks), settings.Retention{Value: 2, Unit: settings.RetentionWeeks}},
		{t(i18n.SettingsRetention1Month), settings.Retention{Value: 1, Unit: settings.RetentionMonths}},
		{t(i18n.SettingsRetention3Months), settings.Retention{Value: 3, Unit: settings.RetentionMonths}},
		{t(i18n.SettingsRetention1Year), settings.Retention{Value: 365, Unit: settings.RetentionDays}},
	}
	return []core.Node{
		section(c, t(i18n.SettingsCaptureLimits),
			picker(w, c, t(i18n.SettingsMaxText), cb.Capture.MaxTextMB, sizes(cb.Capture.MaxTextMB, 1, 2, 4, 8, 16, 32, 64, 128), func(s *settings.Settings, v uint32) { s.Clipboard.Capture.MaxTextMB = v }),
			picker(w, c, t(i18n.SettingsMaxImage), cb.Capture.MaxImageMB, sizes(cb.Capture.MaxImageMB, 10, 25, 50, 100, 128), func(s *settings.Settings, v uint32) { s.Clipboard.Capture.MaxImageMB = v })),
		w.priorityList(c, cb.Capture.Order),
		section(c, t(i18n.SettingsHistoryTitle),
			picker(w, c, t(i18n.SettingsSort), cb.Content.Sort, []choice[settings.Sort]{
				{t(i18n.SettingsSortRecent), settings.SortUpdatedAt}, {t(i18n.SettingsSortCreated), settings.SortCreatedAt}, {t(i18n.SettingsSortUseCount), settings.SortUseCount},
			}, func(s *settings.Settings, v settings.Sort) { s.Clipboard.Content.Sort = v }),
			picker(w, c, t(i18n.SettingsRetention), cb.History.Retention, retention, func(s *settings.Settings, v settings.Retention) { s.Clipboard.History.Retention = v }),
			picker(w, c, t(i18n.SettingsMaxCount), cb.History.MaxCount, []choice[uint32]{
				{t(i18n.SettingsUnlimited), 0}, {t(i18n.SettingsMaxCount1000), 1000}, {t(i18n.SettingsMaxCount5000), 5000}, {t(i18n.SettingsMaxCount10000), 10000},
			}, func(s *settings.Settings, v uint32) { s.Clipboard.History.MaxCount = v })),
		w.appRules(c),
	}
}

func (w *preferencesWindow) priorityList(c colors, order []capture.Kind) core.Node {
	labels := map[capture.Kind]string{capture.Files: tr("文件", "Files"), capture.Image: tr("图片", "Image"), capture.HTML: "HTML", capture.RTF: "RTF", capture.Text: i18n.T(i18n.SettingsCaptureText)}
	var rows []core.Node
	for i, k := range capture.NormalizeOrder(order) {
		change := func(j int) {
			w.apply(func(s *settings.Settings) {
				values := capture.NormalizeOrder(s.Clipboard.Capture.Order)
				values[i], values[j] = values[j], values[i]
				s.Clipboard.Capture.Order = values
			})
		}
		var moves []core.Node
		if i > 0 {
			moves = append(moves, tool(c, i18n.T(i18n.SettingsMoveUp)+" "+labels[k], tabler.ChevronUp(), nil, func(core.PressEvent) { change(i - 1) }))
		}
		if i+1 < len(labels) {
			moves = append(moves, tool(c, i18n.T(i18n.SettingsMoveDown)+" "+labels[k], tabler.ChevronDown(), nil, func(core.PressEvent) { change(i + 1) }))
		} else {
			moves = append(moves, core.View{Style: core.Style{Width: core.Pt(30)}})
		}
		rows = append(rows, settingRow(c, labels[k], "", core.View{Class: "flex-row items-center gap-1", Children: moves}))
	}
	return section(c, i18n.T(i18n.SettingsCaptureOrder), rows...)
}

func (w *preferencesWindow) dataPage(c colors, cb settings.Clipboard) []core.Node {
	t := i18n.T
	n := w.counts.Get()
	return []core.Node{
		section(c, t(i18n.SettingsHistorySensitive),
			picker(w, c, t(i18n.SettingsSecretHandling), cb.Sensitive.Handling, []choice[settings.SecretHandling]{
				{t(i18n.SettingsSecretSkip), settings.SecretHandlingSkip}, {t(i18n.SettingsSecretMask), settings.SecretHandlingMask}, {t(i18n.SettingsSecretShow), settings.SecretHandlingShow},
			}, func(s *settings.Settings, v settings.SecretHandling) { s.Clipboard.Sensitive.Handling = v })),
		section(c, t(i18n.SettingsDeletionBehavior),
			w.toggle(c, t(i18n.SettingsDeleteConfirm), cb.Content.ConfirmDelete, func(s *settings.Settings, v bool) { s.Clipboard.Content.ConfirmDelete = v })),
		section(c, t(i18n.SettingsStorage),
			settingRow(c, t(i18n.SettingsDataDir), w.app.root, actionButton(c, t(i18n.SettingsOpen), false, false, func() {
				if err := native.OpenFolder(w.app.root); err != nil {
					w.message.Set(tr("无法打开数据目录", "Could not open data directory"))
				}
			})),
			settingRow(c, t(i18n.SettingsHistoryTitle), fmt.Sprintf(tr("文本 %d  ·  图片 %d  ·  文件 %d", "Text %d  ·  Images %d  ·  Files %d"), n.Text, n.Images, n.Files),
				core.Text{Content: i18n.Tf(i18n.PanelCount, n.Items), Style: core.Style{Color: c.muted, FontSize: 13}})),
		section(c, t(i18n.SettingsBackupIntro), core.View{Class: "flex-row items-center justify-end p-3 gap-2", Children: []core.Node{
			actionButton(c, t(i18n.SettingsExportBackup), false, false, w.exportBackup), actionButton(c, t(i18n.SettingsImportBackup), false, false, w.importBackup),
		}}),
	}
}

func (w *preferencesWindow) systemPage(c colors) []core.Node {
	t := i18n.T
	label := func(v string) core.Node {
		return core.Text{Content: v, Style: core.Style{FontSize: 13, Color: c.muted}}
	}
	arch := map[string]string{"amd64": "x64", "arm64": "ARM64"}[runtime.GOARCH]
	return []core.Node{
		section(c, t(i18n.SettingsDiagnostics),
			settingRow(c, tr("运行环境", "Platform"), "", label("Windows · "+arch)),
			settingRow(c, tr("采集服务", "Capture service"), "", label(map[bool]string{true: tr("已暂停", "Paused"), false: tr("运行中", "Running")}[w.app.paused.Load()]))),
		section(c, t(i18n.SettingsMaintenance), settingRow(c, tr("恢复默认设置", "Restore defaults"), tr("保留剪贴板历史、应用规则和备份。", "History, application rules and backups are kept."), actionButton(c, t(i18n.SettingsReset), false, false, func() {
			w.sheet.Set(&prompt{title: t(i18n.SettingsResetTitle), detail: t(i18n.SettingsResetBody), danger: true, button: t(i18n.SettingsResetConfirm), accept: func(string) {
				w.apply(func(s *settings.Settings) { *s = settings.Default() })
			}})
		}))),
	}
}

func (w *preferencesWindow) aboutPage(c colors) []core.Node {
	t := i18n.T
	link := func(label, url string) core.Node {
		return actionButton(c, label, false, false, func() {
			if err := native.ExportURL(url); err != nil {
				w.message.Set(tr("无法打开链接", "Could not open link"))
			}
		})
	}
	return []core.Node{
		core.View{Class: "items-center gap-1.5 pt-3 pb-2", Children: []core.Node{
			core.Image{Source: core.ImageSource{Data: w.app.icon}, ResizeMode: core.Contain, Class: "size-20"},
			core.Text{Content: "EcoPaste", Style: core.Style{FontSize: 23, FontWeight: 650, Color: c.ink}},
			core.Text{Content: tr("2.0 · Windows 开发版", "2.0 · Windows development build"), Style: core.Style{FontSize: 13, Color: c.muted}},
		}},
		section(c, "",
			settingRow(c, t(i18n.SettingsAboutSource), "", link("GitHub", "https://github.com/haoch1/EcoPaste")),
			settingRow(c, tr("上游项目", "Upstream project"), "", link("ayangweb/EcoPaste", "https://github.com/ayangweb/EcoPaste")),
			settingRow(c, t(i18n.SettingsAboutLicense), "", link("Apache-2.0", "https://www.apache.org/licenses/LICENSE-2.0"))),
	}
}

// A global shortcut would otherwise swallow the chord being recorded before
// the preferences window can see it. Restore both registrations on dismissal.
func (w *preferencesWindow) shortcut(c colors, title, value string, set func(*settings.Settings, string)) core.Node {
	if value == "" {
		value = i18n.T(i18n.SettingsShortcutIdle)
	}
	return settingRow(c, title, "", actionButton(c, value, false, false, func() {
		w.sheet.Set(&prompt{title: title, detail: tr("按下 Ctrl 或 Alt 与字母、数字或空格的组合，也可单独使用 F1–F12。", "Press Ctrl or Alt with a letter, number or Space, or press F1–F12."), button: i18n.T(i18n.CommonCancel),
			content: func(cx *core.Scope, c colors) core.Node {
				if w.app.hotkeys != nil {
					w.app.hotkeys.Dispose()
					w.app.hotkeys = nil
					cx.Cleanup(func() {
						w.app.scope.Post(func() {
							if w.app.hotkeys == nil {
								w.app.syncDesktop(nil)
							}
						})
					})
				}
				ref := &core.Ref{}
				cx.Post(ref.Focus)
				feedback := core.NewSignal(cx, i18n.T(i18n.SettingsRecording))
				return core.View{Class: "items-center justify-center cursor-pointer", Style: core.Style{Background: c.field, BorderColor: c.accent, BorderWidth: 1, Height: core.Pt(45), CornerRadius: 9},
					Ref: ref, Focusable: func() bool { return true }, OnPress: func(core.PressEvent) { ref.Focus() }, OnKeyDown: func(e core.KeyEvent) bool {
						if e.Key == "escape" {
							w.sheet.Set(nil)
							return true
						}
						if e.Repeat {
							return true
						}
						chord, ok := shortcutName(e)
						if !ok {
							return true
						}
						cfg := w.app.preferences.Snapshot()
						set(&cfg, chord)
						if strings.EqualFold(cfg.Shortcuts.OpenClipboard, cfg.Shortcuts.OpenPreference) {
							feedback.Set(tr("该组合已用于另一项操作", "Already assigned to the other action"))
							return true
						}
						w.sheet.Set(nil)
						w.apply(func(s *settings.Settings) { set(s, chord) })
						return true
					}, Children: []core.Node{core.Text{ContentFunc: feedback.Get, Style: core.Style{Color: c.accent, FontSize: 13, FontWeight: 500}}}}
			}})
	}))
}

func shortcutName(e core.KeyEvent) (string, bool) {
	k := strings.ToLower(e.Key)
	m := e.Modifiers
	if m.Platform {
		return "", false
	}
	if strings.HasPrefix(k, "f") && len(k) > 1 {
		n, err := strconv.Atoi(k[1:])
		if err != nil || n < 1 || n > 12 {
			return "", false
		}
	} else if (!m.Control && !m.Alt) || (k != "space" && (len(k) != 1 || !strings.Contains("0123456789abcdefghijklmnopqrstuvwxyz", k))) {
		return "", false
	}
	parts := make([]string, 0, 4)
	if m.Control {
		parts = append(parts, "Ctrl")
	}
	if m.Alt {
		parts = append(parts, "Alt")
	}
	if m.Shift {
		parts = append(parts, "Shift")
	}
	key := strings.ToUpper(k)
	if k == "space" {
		key = "Space"
	}
	return strings.Join(append(parts, key), "+"), true
}
