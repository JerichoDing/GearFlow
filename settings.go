package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"mygo-demo/locales"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type appSettings struct {
	SearchShortcut     string                  `json:"searchShortcut"`
	ClipboardShortcut  string                  `json:"clipboardShortcut"`
	AIShortcut         string                  `json:"aiShortcut,omitempty"`
	SettingsShortcut   string                  `json:"settingsShortcut,omitempty"`
	UpdateShortcut     string                  `json:"updateShortcut,omitempty"`
	QuitShortcut       string                  `json:"quitShortcut,omitempty"`
	ExcludedApps       string                  `json:"excludedApps,omitempty"`
	ExpiryDays         int                     `json:"expiryDays,omitempty"`
	ClipboardEnabled   bool                    `json:"clipboardEnabled"`
	ClipboardLimit     int                     `json:"clipboardLimit"`
	ClipboardPlacement string                  `json:"clipboardPlacement"`
	AutoPaste          bool                    `json:"autoPaste"`
	AIBaseURL          string                  `json:"aiBaseURL"`
	AIModel            string                  `json:"aiModel"`
	AIProvider         string                  `json:"aiProvider,omitempty"`
	AIConnections      map[string]aiConnection `json:"aiConnections,omitempty"`
	LocalTools         bool                    `json:"localTools"`
}

func defaultSettings() appSettings {
	key := "double-command"
	if runtime.GOOS != "darwin" {
		key = searchAccelerator
	}
	return appSettings{SearchShortcut: key, ClipboardShortcut: clipboardAccelerator, ClipboardEnabled: true, ClipboardLimit: 80, ClipboardPlacement: "bottom", AutoPaste: true, AIBaseURL: "https://api.openai.com/v1"}
}
func configPath(name string) string { return filepath.Join(filepath.Dir(historyPath()), name) }
func readSettings(path string) (appSettings, error) {
	v := defaultSettings()
	b, e := readBounded(path, 4<<20)
	if errors.Is(e, os.ErrNotExist) {
		return v, nil
	}
	if e != nil {
		return v, e
	}
	if strings.TrimSpace(string(b)) == "null" {
		return v, messageError(locales.StoreBlocked)
	}
	e = json.Unmarshal(b, &v)
	if e != nil {
		return defaultSettings(), e
	}
	if e = validateSettings(v); e != nil {
		return defaultSettings(), e
	}
	return v, nil
}
func credentialStore() mygo.SecretsModule {
	if mygo.App.IsPackaged() {
		return mygo.Secrets
	}
	return mygo.Secrets.Service("GearSys")
}

func aiSecretKey(base string) string {
	return fmt.Sprintf("ai-key-%x", sha256.Sum256([]byte(strings.TrimRight(strings.TrimSpace(base), "/"))))
}
func validateSettings(v appSettings) error {
	if strings.TrimSpace(v.AIBaseURL) != "" {
		if _, e := aiEndpoint(v.AIBaseURL); e != nil {
			return e
		}
	}
	if v.ExpiryDays < 0 || v.ExpiryDays > 3650 {
		return messageError(locales.InvalidDays)
	}
	if v.ClipboardLimit < 10 || v.ClipboardLimit > 80 {
		return messageError(locales.LimitRange)
	}
	if v.ClipboardPlacement != "bottom" && v.ClipboardPlacement != "right" {
		return messageError(locales.ChoosePlacement)
	}
	seen := make(map[ui.KeyShortcut]bool)
	for _, action := range v.featureShortcuts() {
		key := *action.binding
		if key == "" {
			continue
		}
		if key == "double-command" {
			if action.id != "search" || runtime.GOOS != "darwin" {
				return messageError(locales.DoubleCommandMacOnly)
			}
			continue
		}
		k, e := ui.ParseKeyShortcut(key)
		if e != nil || k.Key == 0 || k.Mods == 0 {
			return messageError(locales.ShortcutNeedsModifier)
		}
		if seen[k] {
			return messageError(locales.ShortcutConflict)
		}
		seen[k] = true
	}
	return nil
}
func writeSettings(path string, v appSettings) error {
	if e := validateSettings(v); e != nil {
		return e
	}
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	return persist(path, b)
}

type settingsPanel struct {
	updates                                 updateSettings
	language                                *ui.Signal[string]
	window                                  *mygo.Window
	app                                     *application
	tab                                     *ui.Signal[string]
	capture, paste, tools                   *ui.Signal[bool]
	searchMode                              *ui.Signal[string]
	saved                                   *ui.Signal[appSettings]
	apply                                   func(appSettings) error
	settingsKey, updateKey, quitKey         *ui.Signal[ui.KeyShortcut]
	searchKey, clipKey, aiKey               *ui.Signal[ui.KeyShortcut]
	exclude, expiry, limit, url, model, key *ui.Signal[string]
	provider                                *ui.Signal[string]
	pendingKeys                             map[string]string
	connections                             map[string]aiConnection
	models                                  *ui.Signal[[]string]
	modelStatus                             *liveText
	loadingModels                           *ui.Signal[bool]
	cancelModels                            context.CancelFunc
	status                                  *liveText
	placement                               *ui.Signal[string]
	clearArmed                              *ui.Signal[bool]
}

func newSettingsPanel(a *application) *settingsPanel {
	p := &settingsPanel{
		updates: newUpdateSettings(), updateKey: ui.NewSignal(ui.KeyShortcut{}),
		app: a, apply: a.applySettings, saved: ui.NewSignalFunc(a.settings, sameSettings),
		language: ui.NewSignal(""), tab: ui.NewSignal("search"), searchMode: ui.NewSignal("custom"),
		searchKey: ui.NewSignal(ui.KeyShortcut{}), clipKey: ui.NewSignal(ui.KeyShortcut{}), aiKey: ui.NewSignal(ui.KeyShortcut{}),
		settingsKey: ui.NewSignal(ui.KeyShortcut{}), quitKey: ui.NewSignal(ui.KeyShortcut{}),
		capture: ui.NewSignal(true), paste: ui.NewSignal(true), tools: ui.NewSignal(false),
		exclude: ui.NewSignal(""), expiry: ui.NewSignal("0"), limit: ui.NewSignal("80"), url: ui.NewSignal(""), model: ui.NewSignal(""), key: ui.NewSignal(""),
		provider: ui.NewSignal(""), models: ui.NewSignalFunc([]string(nil), slices.Equal[[]string]),
		modelStatus: newLiveText(), loadingModels: ui.NewSignal(false),
		status: newLiveText(), clearArmed: ui.NewSignal(false),
	}
	p.placement = ui.NewSignal("bottom")
	p.reload()
	return p
}
func (p *settingsPanel) reload() {
	v := p.app.settings
	p.saved.Set(v)
	p.updates.reset()
	p.searchMode.Set("custom")
	key := v.SearchShortcut
	if key == "double-command" {
		p.searchMode.Set("double-command")
		key = searchAccelerator
	}
	k, _ := ui.ParseKeyShortcut(key)
	c, _ := ui.ParseKeyShortcut(v.ClipboardShortcut)
	ai, _ := ui.ParseKeyShortcut(v.AIShortcut)
	p.searchKey.Set(k)
	p.clipKey.Set(c)
	p.aiKey.Set(ai)
	settings, _ := ui.ParseKeyShortcut(v.SettingsShortcut)
	quit, _ := ui.ParseKeyShortcut(v.QuitShortcut)
	p.settingsKey.Set(settings)
	update, _ := ui.ParseKeyShortcut(v.UpdateShortcut)
	p.updateKey.Set(update)
	p.quitKey.Set(quit)
	p.capture.Set(v.ClipboardEnabled)
	p.paste.Set(v.AutoPaste)
	p.tools.Set(v.LocalTools)
	p.exclude.Set(v.ExcludedApps)
	p.expiry.Set(strconv.Itoa(v.ExpiryDays))
	p.limit.Set(strconv.Itoa(v.ClipboardLimit))
	p.placement.Set(v.ClipboardPlacement)
	p.resetModelLookup()
	p.provider.Set(normalizedSettings(v).AIProvider)
	p.pendingKeys = make(map[string]string)
	p.connections = maps.Clone(v.AIConnections)
	p.url.Set(v.AIBaseURL)
	p.model.Set(v.AIModel)
	p.key.Set("")
	p.status.Set("")
	p.clearArmed.Set(false)
}

func (p *settingsPanel) shortcutDraftChanged() bool {
	active := p.saved.Get()
	switch p.tab.Get() {
	case "search":
		draft := p.searchShortcutDraft()
		return shortcutDisplay(draft) != shortcutDisplay(active.SearchShortcut)
	case "clipboard":
		return p.clipKey.Get().String() != shortcutDisplay(active.ClipboardShortcut)
	case "ai":
		return p.aiKey.Get().String() != shortcutDisplay(active.AIShortcut)
	}
	return false
}

func (p *settingsPanel) searchShortcutDraft() string {
	if p.searchMode.Get() == "double-command" {
		return "double-command"
	}
	return p.searchKey.Get().Accelerator()
}

func sameSettings(a, b appSettings) bool { return reflect.DeepEqual(a, b) }

func normalizedSettings(v appSettings) appSettings {
	v.AIBaseURL = strings.TrimRight(strings.TrimSpace(v.AIBaseURL), "/")
	v.AIModel = strings.TrimSpace(v.AIModel)
	if v.AIProvider != "custom" {
		v.AIProvider = providerForURL(v.AIBaseURL)
	}
	for _, action := range v.featureShortcuts() {
		if key, err := ui.ParseKeyShortcut(*action.binding); err == nil {
			*action.binding = key.Accelerator()
		}
	}
	return v
}

// Read the same reactive draft for the save button and the save operation.
// Language, history clearing and credential deletion take effect immediately.
func (p *settingsPanel) draftSettings() (appSettings, error) {
	v := appSettings{
		SearchShortcut: p.searchShortcutDraft(), ClipboardShortcut: p.clipKey.Get().Accelerator(), AIShortcut: p.aiKey.Get().Accelerator(),
		SettingsShortcut: p.settingsKey.Get().Accelerator(), UpdateShortcut: p.updateKey.Get().Accelerator(), QuitShortcut: p.quitKey.Get().Accelerator(),
		ClipboardEnabled: p.capture.Get(), AutoPaste: p.paste.Get(), LocalTools: p.tools.Get(),
		AIProvider: p.provider.Get(), AIConnections: p.connections, ClipboardPlacement: p.placement.Get(), AIBaseURL: p.url.Get(), AIModel: p.model.Get(),
	}
	n, err := strconv.Atoi(strings.TrimSpace(p.limit.Get()))
	if err != nil {
		return v, messageError(locales.InvalidHistoryLimit)
	}
	v.ClipboardLimit = n
	v.ExcludedApps = strings.TrimSpace(p.exclude.Get())
	v.ExpiryDays, err = strconv.Atoi(strings.TrimSpace(p.expiry.Get()))
	if err != nil {
		return v, messageError(locales.InvalidDays)
	}
	return normalizedSettings(v), nil
}

func (p *settingsPanel) hasChanges() bool {
	v, err := p.draftSettings()
	keyChanged := strings.TrimSpace(p.key.Get()) != ""
	saved := normalizedSettings(p.saved.Get())
	return p.updates.changed() || err != nil || keyChanged || len(p.pendingKeys) != 0 || !sameSettings(v, saved)
}

func settingsShortcutCap(value func() string, label string) {
	ui.Text(value).Label(label).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.Padding(3, 6), s.Radius(4), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(designMuted), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
}

func (p *settingsPanel) shortcutStatus() {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			ui.Show(func() bool { return p.tab.Get() == "search" || p.tab.Get() == "clipboard" }, func() {
				icon("keyboard", 13).Style(s.TextColor(s.Palette.TextMuted))
				ui.Text(locales.ActiveShortcut()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				settingsShortcutCap(func() string {
					key := p.saved.Get().SearchShortcut
					if p.tab.Get() == "clipboard" {
						key = p.saved.Get().ClipboardShortcut
					}
					if key == "" {
						return locales.Unassigned()
					}
					return shortcutDisplay(key)
				}, locales.ActiveShortcutLabel())
			})
			ui.Show(func() bool { return p.tab.Get() == "ai" }, func() {
				icon("keyboard", 13).Style(s.TextColor(s.Palette.TextMuted))
				settingsShortcutCap(func() string {
					if key := p.saved.Get().AIShortcut; key != "" {
						return shortcutDisplay(key)
					}
					return "Tab"
				}, locales.Enter())
				ui.Text(locales.Enter()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				keyCap(shortcutDisplay("CmdOrCtrl+Enter"))
				ui.Text(locales.Send()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
			ui.Show(p.shortcutDraftChanged, func() {
				ui.Text(locales.Unsaved()).Style(s.FontSize(10), s.TextColor(s.Palette.Warning), s.NoShrink(true))
			})
			ui.Show(func() bool { return p.tab.Get() == "permissions" }, func() {
				icon("shield", 13).Style(s.TextColor(s.Palette.TextMuted))
				ui.Text(locales.PermissionsOnDemand()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Show(func() bool { return p.status.Get() != "" }, func() {
			ui.Text(p.status.Get).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(2)).TooltipTruncated()
		})
	})
}
func (p *settingsPanel) show() {
	if p.window == nil || !p.window.IsVisible() {
		p.reload()
	}
	if p.window == nil {
		p.window = mygo.NewWindow(mygo.WindowOptions{Title: locales.SettingsTitle(), Width: 840, Height: 660, MinWidth: 740, MinHeight: 580, Content: ui.View(p.view)})
		p.window.OnHide(p.resetModelLookup)
		p.window.OnClose(func(e *mygo.CloseEvent) {
			if !p.app.quitting {
				e.PreventDefault()
				p.window.Hide()
			}
		})
	}
	p.window.Show()
	p.window.Focus()
}
func sectionTitle(title, detail string) {
	ui.Column().Style(s.Gap(5), s.MarginBottom(8)).Children(func() {
		ui.Text(title).Style(s.FontSize(21), s.FontWeight(600))
		ui.Text(detail).Style(s.FontSize(12), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
	})
}
func settingsGroup(glyph, title string, fn func()) {
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Padding(0, 0, 8, 0)).Children(func() {
			icon(glyph, 14).Style(s.TextColor(s.Palette.TextMuted))
			ui.Text(title).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
		})
		ui.Column().Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(fn)
	})
}
func settingsLine(title, detail string, fn func()) {
	ui.Row().Style(s.Gap(18), s.Align(s.Center), s.Padding(15, 0)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(500))
			if detail != "" {
				ui.Text(detail).Style(s.FontSize(11), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
			}
		})
		fn()
	})
}
func settingsToggle(value *ui.Signal[bool], title, detail string) {
	settingsLine(title, detail, func() { ui.Switch(value, "").Label(title) })
}
func settingsField(title string, fn func()) {
	ui.Row().Style(s.Gap(14), s.Align(s.Center), s.Padding(10, 0)).Children(func() {
		ui.Text(title).Style(s.Width(72), s.NoShrink(true), s.FontSize(12), s.FontWeight(500))
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(fn)
	})
}
func (p *settingsPanel) navigation(id, title, glyph string) {
	ui.ButtonBase().Label(title).Selected(func() bool { return p.tab.Get() == id }).Style(
		s.Width(s.Fill), s.Height(38), s.Padding(0, 11), s.Gap(10), s.Radius(7), s.Justify(s.Start),
		s.TextColor(s.Palette.TextMuted), s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Checked(s.Background(designAccentSoft), s.TextColor(designAccentInk)),
	).OnClick(func() { p.tab.Set(id) }).Children(func() {
		icon(glyph, 16)
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(500))
	})
}
func (p *settingsPanel) languagePicker() {
	label := func() string {
		switch p.language.Get() {
		case "zh-Hans":
			return "简体中文"
		case "en":
			return "English"
		default:
			return locales.FollowSystem()
		}
	}
	ui.ButtonBase().Label(locales.Language).Tooltip(locales.Language).Style(
		s.Width(s.Fill), s.Height(36), s.Padding(0, 11), s.Gap(8), s.Justify(s.Start),
		s.Radius(7), s.Hover(s.Background(s.Palette.SurfaceHover)),
	).Menu(func(m *ui.Menu) {
		for _, item := range []struct{ tag, title string }{
			{"", locales.FollowSystem()}, {"zh-Hans", "简体中文"}, {"en", "English"},
		} {
			m.Item(item.title).Radio(p.language.Peek() == item.tag).OnClick(func() {
				p.language.Set(item.tag)
				mygo.App.SetLocale(item.tag)
			})
		}
	}).Children(func() {
		icon("globe", 16)
		ui.Text(label).Style(s.Grow(1), s.FontSize(12))
		icon("chevron-right", 12)
	})
}

func (p *settingsPanel) view() {
	applyDesignTheme()
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Column().Style(s.Height(s.Fill), s.Width(196), s.NoShrink(true), s.Padding(24, 12, 16, 12), s.Gap(4), s.Background(designMuted), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Row().Style(s.Padding(0, 9), s.Gap(9), s.Align(s.Center), s.MarginBottom(30)).Children(func() {
				brandMark(30)
				ui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text("GearFlow").Style(s.FontSize(16), s.FontWeight(600))
					ui.Text(locales.Positioning).Style(s.MaxLines(3), s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.Text(locales.FeatureSettings()).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Padding(0, 11), s.MarginBottom(7))
			p.navigation("search", locales.SearchTab(), "search")
			p.navigation("clipboard", locales.ClipboardTab(), "clipboard")
			p.navigation("ai", locales.AiTab(), "sparkles")
			p.navigation("shortcuts", locales.GlobalShortcuts(), "keyboard")
			ui.Box().Style(s.Grow(1))
			ui.Divider().Style(s.Margin(12, 10))
			p.languagePicker()
			p.navigation("permissions", locales.Permissions(), "shield")
			p.navigation("about", locales.About(), "info")
		})
		ui.Column().Style(s.Height(s.Fill), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.ScrollView().Style(s.Grow(1), s.Height(0)).Children(func() {
				ui.Column().Style(s.Padding(28, 32), s.Gap(24)).Children(func() {
					ui.Show(func() bool { return p.tab.Get() == "search" }, p.searchSettings)
					ui.Show(func() bool { return p.tab.Get() == "clipboard" }, p.clipboardSettings)
					ui.Show(func() bool { return p.tab.Get() == "ai" }, p.aiSettings)
					ui.Show(func() bool { return p.tab.Get() == "shortcuts" }, p.allShortcuts)
					ui.Show(func() bool { return p.tab.Get() == "about" }, p.aboutSettings)
					ui.Show(func() bool { return p.tab.Get() == "permissions" }, func() { p.permissionSettings(); p.storageSettings() })
				})
			})
			ui.Divider()
			ui.Row().Style(s.Gap(8), s.Padding(14, 24), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				p.shortcutStatus()
				actionButton("", locales.Cancel(), false, func() {
					p.reload()
					if p.window != nil {
						p.window.Hide()
					}
				}).Style(s.BorderColor(s.Transparent), s.Background(s.Transparent))
				actionButton("check", locales.SaveSettings(), true, p.save).Disabled(func() bool { return !p.hasChanges() })
			})
		})
	})
}
func (p *settingsPanel) allShortcuts() {
	sectionTitle(locales.GlobalShortcuts(), locales.GlobalShortcutsHelp())
	settingsGroup("keyboard", locales.FeatureSettings(), func() {
		for i, action := range p.app.settings.featureShortcuts() {
			if i > 0 {
				ui.Divider()
			}
			settingsLine(action.label(), "", func() {
				switch action.id {
				case "search":
					p.searchShortcutPicker()
				case "clipboard":
					p.shortcutRecorder(p.clipKey, locales.ClipboardShortcut())
				case "ai":
					p.shortcutRecorder(p.aiKey, locales.AiShortcut())
				case "settings":
					p.shortcutRecorder(p.settingsKey, locales.SettingsShortcut())
				case "update":
					p.shortcutRecorder(p.updateKey, locales.UpdateShortcut())
				case "quit":
					p.shortcutRecorder(p.quitKey, locales.QuitShortcut())
				}
			})
		}
	})
}

func (p *settingsPanel) shortcutRecorder(key *ui.Signal[ui.KeyShortcut], label string) {
	ui.ShortcutRecorder(key).Label(label).OnRecording(p.recording).Style(s.Width(140))
}

func (p *settingsPanel) searchSettings() {
	sectionTitle(locales.SearchTab(), locales.SearchIntro())
	settingsGroup("keyboard", locales.Activation(), func() {
		help := locales.RecordShortcutHelp()
		if runtime.GOOS == "darwin" {
			help = locales.ChooseSearchShortcut()
		}
		settingsLine(locales.ActivationShortcut(), help, p.searchShortcutPicker)
		if runtime.GOOS == "darwin" {
			ui.Show(func() bool { return p.searchMode.Get() == "double-command" }, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(0, 0, 12, 0)).Children(func() {
					icon("shield", 13).Style(s.TextColor(s.Palette.TextMuted))
					ui.Text(locales.ShortcutAnywhere()).Style(s.Grow(1), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					iconButton("arrow-right", locales.ConfigureDoubleCommand(), func() { p.app.permissions.Show("input") })
				})
			})
		}
	})
	settingsGroup("search", locales.SearchExperience(), func() {
		settingsLine(locales.TypeToSearch(), locales.TypeToSearchHelp(), func() {
			icon("check", 16).Style(s.TextColor(designAccentInk))
		})
		ui.Divider()
		settingsLine(locales.SwitchToChat(), locales.SwitchToChatHelp(), func() { keyCap("Tab") })
	})
	ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
		keyCap("↑ ↓")
		hint(locales.Select())
		keyCap("Enter")
		hint(locales.Open())
		keyCap("Esc")
		hint(locales.Close())
	})
}

func (p *settingsPanel) searchShortcutPicker() {
	ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Show(func() bool { return p.searchMode.Get() != "double-command" }, func() {
			p.shortcutRecorder(p.searchKey, locales.SearchShortcut())
		})
		if runtime.GOOS != "darwin" {
			return
		}
		ui.ButtonBase().Label(locales.SearchShortcutOptions()).Tooltip(locales.SearchShortcutOptions()).Style(
			s.Height(34), s.Padding(0, 10), s.Gap(8), s.Radius(7), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Background(s.Palette.Surface), s.Hover(s.Background(s.Palette.SurfaceHover)),
		).Menu(func(m *ui.Menu) {
			for _, option := range []struct{ value, label string }{
				{"double-command", locales.DoubleCommand()}, {"custom", locales.CustomShortcut()},
			} {
				m.Item(option.label).Radio(p.searchMode.Peek() == option.value).OnClick(func() { p.searchMode.Set(option.value) })
			}
		}).Children(func() {
			ui.Show(func() bool { return p.searchMode.Get() == "double-command" }, func() {
				ui.Text(locales.DoubleCommand).Style(s.FontSize(12))
			})
			icon("chevron-down", 12)
		})
	})
}
func (p *settingsPanel) clipboardSettings() {
	sectionTitle(locales.ClipboardTab(), locales.ClipboardIntro())
	settingsGroup("sliders", locales.Placement(), func() {
		settingsLine(locales.Layout(), locales.LayoutHelp(), func() {
			ui.RadioGroup(func() {
				ui.Radio(p.placement, "bottom", locales.BottomLayout())
				ui.Radio(p.placement, "right", locales.RightLayout())
			}).Style(s.Gap(10))
		})
	})
	settingsGroup("clipboard", locales.CaptureAndPaste(), func() {
		settingsToggle(p.capture, locales.RecordHistory(), locales.RecordHistoryHelp())
		settingsLine(locales.ExpiryDays(), locales.ExpiryHint(), func() { ui.TextInput(p.expiry).Label(locales.ExpiryDays()).Style(s.Width(80), s.Height(34)) })
		settingsField(locales.ExcludeApps(), func() {
			ui.TextInput(p.exclude).Placeholder(locales.ExcludeHint()).Label(locales.ExcludeApps()).Style(s.Height(34))
		})
		ui.Divider()
		settingsToggle(p.paste, locales.DoubleClickPaste(), locales.DoubleClickPasteHelp())
	})
	settingsGroup("keyboard", locales.ShortcutsAndLimits(), func() {
		settingsLine(locales.ActivationShortcut(), locales.RecordClipboardHelp(), func() {
			p.shortcutRecorder(p.clipKey, locales.ClipboardShortcut())
		})
		ui.Divider()
		settingsLine(locales.RecentLimit(), locales.RecentLimitHelp(), func() {
			ui.TextInput(p.limit).Label(locales.HistoryLimit()).Style(s.Width(80), s.Height(34))
		})
	})
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Show(func() bool { return !p.clearArmed.Get() }, func() {
			actionButton("trash", locales.ClearRecent(), false, p.clearHistory).Style(s.TextColor(s.Palette.Danger), s.BorderColor(s.Transparent), s.Background(s.Transparent), s.Padding(0, 0))
		})
		ui.Show(func() bool { return p.clearArmed.Get() }, func() {
			actionButton("trash", locales.ConfirmClear(), false, p.clearHistory).Style(s.TextColor(s.Palette.Danger))
			iconButton("close", locales.CancelClear(), func() { p.clearArmed.Set(false) })
		})
	})
}
func (p *settingsPanel) clearHistory() {
	if !p.clearArmed.Peek() {
		p.clearArmed.Set(true)
		return
	}
	p.app.clips.clearUndo()
	p.app.clips.store.clearRecent()
	p.app.clips.refresh()
	p.clearArmed.Set(false)
	p.status.Show(locales.RecentCleared)
}
func (p *settingsPanel) aiSettings() {
	sectionTitle(locales.AiTab(), locales.AiIntro())
	settingsGroup("keyboard", locales.Activation(), func() {
		settingsLine(locales.ActivationShortcut(), locales.AiShortcutHelp(), func() {
			p.shortcutRecorder(p.aiKey, locales.AiShortcut())
		})
	})
	settingsGroup("globe", locales.Connection(), func() {
		p.connectionFields()
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(0, 0, 0, 86)).Children(func() {
			icon("lock", 12).Style(s.TextColor(s.Palette.TextMuted))
			ui.Text(locales.KeyStorage()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			iconButton("trash", locales.DeleteKey(), func() {
				if p.app.ai != nil && aiSecretKey(p.url.Peek()) == aiSecretKey(p.app.settings.AIBaseURL) {
					p.app.ai.stop()
				}
				p.resetModelLookup()
				if e := credentialStore().Delete(aiSecretKey(p.url.Peek())); e != nil {
					p.status.Show(e.Error)
				} else {
					p.key.Set("")
					p.status.Show(locales.KeyDeleted)
				}
			})
		})
	})
	settingsGroup("sliders", locales.LocalTools(), func() {
		if runtime.GOOS == "darwin" {
			settingsToggle(p.tools, locales.AllowLocalTools(), locales.AllowLocalToolsHelp())
		} else {
			settingsLine(locales.LocalSettingsTools(), locales.MacToolsOnly(), func() {})
		}
	})
	ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
		icon("info", 13).Style(s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.AiPrivacy()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}
func (p *settingsPanel) permissionSettings() {
	sectionTitle(locales.Permissions(), locales.PermissionsIntro())
	if runtime.GOOS != "darwin" {
		settingsGroup("shield", locales.NoExtraAccess(), func() {
			settingsLine(locales.ReadyToUse(), locales.NoMacPermissions(), func() { icon("check", 16).Style(s.TextColor(designAccentInk)) })
		})
		return
	}
	settingsGroup("shield", locales.SystemPermissions(), func() {
		for i, item := range []struct{ title, detail, kind, glyph string }{
			{locales.DoubleCommand(), locales.AccessibilitySearchHelp(), "input", "keyboard"},
			{locales.Accessibility(), locales.AccessibilityPasteHelp(), "paste", "clipboard"},
			{locales.FullDiskAccess(), locales.FullDiskAccessHelp(), "files", "folder"},
		} {
			item := item
			if i > 0 {
				ui.Divider()
			}
			ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(17, 0)).Children(func() {
				icon(item.glyph, 18).Style(s.TextColor(s.Palette.TextMuted))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
					ui.Text(item.title).Style(s.FontSize(13), s.FontWeight(500))
					ui.Text(item.detail).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				iconButton("arrow-right", locales.ConfigurePrefix()+item.title, func() { p.app.permissions.Show(item.kind) })
			})
		}
	})
	ui.Row().Style(s.Gap(7), s.Align(s.Start)).Children(func() {
		icon("info", 14).Style(s.TextColor(s.Palette.TextMuted))
		ui.Text(locales.BasicAccessHelp()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
	})
}
func (p *settingsPanel) recording(on bool) {
	p.app.shortcutRecording = on
	if on {
		if p.app.stopCommand != nil {
			p.app.stopCommand()
			p.app.stopCommand = nil
		}
		mygo.GlobalShortcut.UnregisterAll()
	} else {
		if err := p.app.registerShortcuts(p.app.settings); err != nil {
			p.status.Show(err.Error)
		}
		p.app.refreshCommand()
	}
}
func (p *settingsPanel) save() {
	if !p.hasChanges() {
		return
	}
	v, e := p.draftSettings()
	if e != nil {
		p.status.Show(e.Error)
		return
	}
	if e = validateSettings(v); e != nil {
		p.status.Show(e.Error)
		return
	}
	keys := maps.Clone(p.pendingKeys)
	newKey := strings.TrimSpace(p.key.Peek())
	if newKey != "" {
		if _, err := aiEndpoint(v.AIBaseURL); err != nil {
			p.status.Show(err.Error)
			return
		}
		keys[aiSecretKey(v.AIBaseURL)] = newKey
	}
	previous := p.app.settings
	if e = saveAIKeys(credentialStore(), keys, func() error { return p.apply(v) }); e != nil {
		p.status.Show(e.Error)
		return
	}
	p.updates.save()
	clear(p.pendingKeys)
	if p.app.ai != nil && (newKey != "" || previous.AIBaseURL != v.AIBaseURL || previous.AIModel != v.AIModel || previous.LocalTools != v.LocalTools) {
		p.app.ai.stop()
	}
	p.key.Set("")
	p.saved.Set(p.app.settings)

	p.status.Show(locales.SettingsSaved)
}
