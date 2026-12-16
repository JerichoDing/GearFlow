package main

import (
	"errors"
	"mygo-demo/locales"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func settingsDraftFixture(t *testing.T, saved appSettings) (*application, *settingsPanel, *ui.Tester) {
	t.Helper()
	a := &application{settings: saved, permissions: newPermissionPanel()}
	p := newSettingsPanel(a)
	tt := ui.NewTester(p.view, 840, 660)
	tt.SetLocale("zh-Hans")
	t.Cleanup(tt.Close)
	return a, p, tt
}

func assertSettingsSaveEnabled(t *testing.T, tt *ui.Tester, enabled bool) {
	t.Helper()
	tt.Frame()
	button, ok := tt.AccessByRole(ui.RoleButton, locales.In("zh-Hans").SaveSettings())
	if !ok {
		t.Fatal("save button is missing from the accessibility tree")
	}
	if button.Disabled == enabled {
		t.Fatalf("save enabled=%v, want %v", !button.Disabled, enabled)
	}
}

func TestSettingsSaveTracksAllPersistedDraftFields(t *testing.T) {
	saved := defaultSettings()
	saved.SearchShortcut = "Alt+Space"
	_, p, tt := settingsDraftFixture(t, saved)
	search, _ := ui.ParseKeyShortcut(saved.SearchShortcut)
	clip, _ := ui.ParseKeyShortcut(saved.ClipboardShortcut)
	newSearch, _ := ui.ParseKeyShortcut("Ctrl+Alt+K")
	newClip, _ := ui.ParseKeyShortcut("Ctrl+Alt+B")
	cases := []struct {
		name         string
		change, undo func()
	}{
		{"search shortcut", func() { p.searchKey.Set(newSearch) }, func() { p.searchKey.Set(search) }},
		{"clipboard shortcut", func() { p.clipKey.Set(newClip) }, func() { p.clipKey.Set(clip) }},
		{"capture", func() { p.capture.Set(!saved.ClipboardEnabled) }, func() { p.capture.Set(saved.ClipboardEnabled) }},
		{"paste", func() { p.paste.Set(!saved.AutoPaste) }, func() { p.paste.Set(saved.AutoPaste) }},
		{"local tools", func() { p.tools.Set(!saved.LocalTools) }, func() { p.tools.Set(saved.LocalTools) }},
		{"history limit", func() { p.limit.Set("40") }, func() { p.limit.Set(strconv.Itoa(saved.ClipboardLimit)) }},
		{"placement", func() { p.placement.Set("right") }, func() { p.placement.Set(saved.ClipboardPlacement) }},
		{"endpoint", func() { p.url.Set("https://other.example.com/v1") }, func() { p.url.Set(saved.AIBaseURL) }},
		{"model", func() { p.model.Set("different-model") }, func() { p.model.Set(saved.AIModel) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSettingsSaveEnabled(t, tt, false)
			tc.change()
			assertSettingsSaveEnabled(t, tt, true)
			tc.undo()
			assertSettingsSaveEnabled(t, tt, false)
		})
	}
	if runtime.GOOS == "darwin" {
		p.searchMode.Set("double-command")
		assertSettingsSaveEnabled(t, tt, true)
		p.searchMode.Set("custom")
		assertSettingsSaveEnabled(t, tt, false)
	}
}

func TestSettingsNavigationAndImmediateLanguageAreNotDraftChanges(t *testing.T) {
	_, p, tt := settingsDraftFixture(t, defaultSettings())
	for _, tab := range []string{"clipboard", "ai", "permissions", "search"} {
		p.tab.Set(tab)
		assertSettingsSaveEnabled(t, tt, false)
	}
	p.language.Set("en") // Language changes are applied immediately by App.SetLocale.
	assertSettingsSaveEnabled(t, tt, false)
	p.model.Set("unsaved-model")
	for _, tab := range []string{"ai", "permissions", "clipboard", "search"} {
		p.tab.Set(tab)
		assertSettingsSaveEnabled(t, tt, true)
	}
	p.model.Set("")
	assertSettingsSaveEnabled(t, tt, false)
}

func TestSettingsEquivalentDraftAndPendingSecret(t *testing.T) {
	saved := defaultSettings()
	saved.SearchShortcut = "Ctrl+Shift+k"
	saved.AIBaseURL = "https://api.example.com/v1/"
	saved.AIModel = "model-a"
	_, p, tt := settingsDraftFixture(t, saved)
	assertSettingsSaveEnabled(t, tt, false)
	p.url.Set("  https://api.example.com/v1///  ")
	p.model.Set("  model-a  ")
	p.limit.Set("080")
	key, _ := ui.ParseKeyShortcut("Ctrl+Shift+K")
	p.searchKey.Set(key)
	p.key.Set(" \n\t ")
	assertSettingsSaveEnabled(t, tt, false)
	draft, err := p.draftSettings()
	if err != nil || draft.AIBaseURL != "https://api.example.com/v1" || draft.AIModel != "model-a" || draft.ClipboardLimit != 80 {
		t.Fatalf("draft was not normalized: %+v, %v", draft, err)
	}
	p.key.Set("replacement-test-key")
	assertSettingsSaveEnabled(t, tt, true)
	p.key.Set("")
	assertSettingsSaveEnabled(t, tt, false)
}

func TestSettingsSaveSuccessResetsBaselineAndFailureKeepsDraft(t *testing.T) {
	a, p, tt := settingsDraftFixture(t, defaultSettings())
	calls := 0
	p.apply = func(appSettings) error {
		calls++
		return errors.New("test: shortcut unavailable")
	}
	assertSettingsSaveEnabled(t, tt, false)
	_ = tt.Click(locales.In("zh-Hans").SaveSettings())
	if calls != 0 {
		t.Fatal("disabled save button invoked the settings writer")
	}
	p.capture.Set(false)
	p.model.Set("candidate-model")
	assertSettingsSaveEnabled(t, tt, true)
	p.save()
	if calls != 1 || !a.settings.ClipboardEnabled || a.settings.AIModel != "" || p.model.Peek() != "candidate-model" {
		t.Fatal("failed save changed persisted state or discarded the draft")
	}
	assertSettingsSaveEnabled(t, tt, true)
	p.apply = func(v appSettings) error {
		calls++
		a.settings = v
		return nil
	}
	p.save()
	if calls != 2 || a.settings.ClipboardEnabled || a.settings.AIModel != "candidate-model" {
		t.Fatal("successful save did not apply the current draft")
	}
	assertSettingsSaveEnabled(t, tt, false)
	p.model.Set("another-model")
	assertSettingsSaveEnabled(t, tt, true)
	p.model.Set("candidate-model")
	assertSettingsSaveEnabled(t, tt, false)
	p.reload()
	assertSettingsSaveEnabled(t, tt, false)
}

func TestInvalidSettingsDraftRemainsEditableAfterSaveFailure(t *testing.T) {
	saved := defaultSettings()
	_, p, tt := settingsDraftFixture(t, saved)
	calls := 0
	p.apply = func(appSettings) error { calls++; return nil }
	p.limit.Set("not-a-number")
	assertSettingsSaveEnabled(t, tt, true)
	p.save()
	if calls != 0 || p.limit.Peek() != "not-a-number" || p.status.Get() == "" {
		t.Fatal("invalid draft was applied, discarded, or failed without an explanation")
	}
	assertSettingsSaveEnabled(t, tt, true)
	p.limit.Set(strconv.Itoa(saved.ClipboardLimit))
	assertSettingsSaveEnabled(t, tt, false)
}

func TestAIShortcutSaveChangeAndClear(t *testing.T) {
	saved := defaultSettings()
	saved.SearchShortcut = "Alt+Space"
	a, p, tt := settingsDraftFixture(t, saved)
	p.tab.Set("ai")
	p.apply = func(v appSettings) error { a.settings = v; return nil }
	msgs := locales.In("zh-Hans")
	assertSettingsSaveEnabled(t, tt, false)
	if _, ok := tt.AccessByRole(ui.RoleButton, msgs.AiShortcut()); !ok {
		t.Fatal("AI shortcut recorder missing")
	}
	first, _ := ui.ParseKeyShortcut("Ctrl+Alt+J")
	second, _ := ui.ParseKeyShortcut("Ctrl+Shift+U")
	for _, next := range []ui.KeyShortcut{first, second, {}} {
		before := a.settings.AIShortcut
		p.aiKey.Set(next)
		assertSettingsSaveEnabled(t, tt, true)
		checkAI := func(key string) {
			hint := ""
			if key == "" {
				hint = locales.TrayAIShortcut()
			}
			checkTrayShortcut(t, a.trayMenu().ItemByID("ai"), key, hint)
		}
		checkAI(before)
		if !tt.HasText(msgs.Unsaved()) {
			t.Fatal("tray or footer treated the edited shortcut as saved")
		}
		p.save()
		assertSettingsSaveEnabled(t, tt, false)
		p.reload()
		checkAI(next.Accelerator())
		if p.aiKey.Peek() != next {
			t.Fatalf("saving %v left draft %v", next, p.aiKey.Peek())
		}
	}
}

func TestDoubleCommandIsAShortcutOptionWithoutEnableSwitch(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("double Command is a macOS shortcut option")
	}
	saved := defaultSettings()
	saved.SearchShortcut = "Alt+Space"
	_, p, tt := settingsDraftFixture(t, saved)
	msgs := locales.In("zh-Hans")
	tt.SetSystemMenus(true)
	choose := func(label string) {
		t.Helper()
		if err := tt.Click(msgs.SearchShortcutOptions()); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(tt.Menu(), msgs.DoubleCommand()) || !slices.Contains(tt.Menu(), msgs.CustomShortcut()) {
			t.Fatalf("shortcut choices missing from %v", tt.Menu())
		}
		if err := tt.ChooseMenuItem(label); err != nil {
			t.Fatal(err)
		}
	}
	assertSettingsSaveEnabled(t, tt, false)
	choose(msgs.DoubleCommand())
	assertSettingsSaveEnabled(t, tt, true)
	draft, err := p.draftSettings()
	if err != nil || draft.SearchShortcut != "double-command" {
		t.Fatalf("double Command choice did not select the shortcut: %+v, %v", draft, err)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, msgs.SearchShortcut()); ok {
		t.Fatal("custom shortcut recorder remained visible for the double Command preset")
	}
	for _, node := range tt.AccessAll() {
		if (node.Role == ui.RoleSwitch || node.Role == ui.RoleCheckBox) && (strings.Contains(strings.ToLower(node.Name), "command") || strings.Contains(node.Name, "⌘")) {
			t.Fatalf("double Command still has a separate enable switch: %s", node.Name)
		}
	}
	choose(msgs.CustomShortcut())
	assertSettingsSaveEnabled(t, tt, false)
	if _, ok := tt.AccessByRole(ui.RoleButton, msgs.SearchShortcut()); !ok {
		t.Fatal("custom shortcut choice did not restore the recorder")
	}
}

func TestAllShortcutsCanBeEditedAndClearedIndependently(t *testing.T) {
	saved := defaultSettings()
	saved.SearchShortcut = "Alt+Space"
	a, p, tt := settingsDraftFixture(t, saved)
	p.tab.Set("shortcuts")
	p.apply = func(v appSettings) error { a.settings = v; return nil }
	msgs := locales.In("zh-Hans")
	keySignals := []*ui.Signal[ui.KeyShortcut]{p.searchKey, p.clipKey, p.aiKey, p.settingsKey, p.updateKey, p.quitKey}
	labels := []string{msgs.SearchShortcut(), msgs.ClipboardShortcut(), msgs.AiShortcut(), msgs.SettingsShortcut(), msgs.UpdateShortcut(), msgs.QuitShortcut()}
	keys := []string{"Ctrl+Alt+A", "Ctrl+Alt+B", "Ctrl+Alt+C", "Ctrl+Alt+D", "Ctrl+Alt+E", "Ctrl+Alt+F"}
	if len(saved.featureShortcuts()) != len(labels) {
		t.Fatal("a feature lacks a recorder test")
	}
	tt.Frame()
	for i, label := range labels {
		if _, ok := tt.AccessByRole(ui.RoleButton, label); !ok {
			t.Fatalf("missing recorder %q", label)
		}
		key, _ := ui.ParseKeyShortcut(keys[i])
		keys[i] = key.Accelerator()
		keySignals[i].Set(key)
	}
	p.save()
	for i, f := range a.settings.featureShortcuts() {
		if *f.binding != keys[i] {
			t.Fatalf("%s saved %q", f.id, *f.binding)
		}
	}
	p.aiKey.Set(p.settingsKey.Peek())
	p.save()
	if a.settings.AIShortcut != keys[2] || a.settings.SettingsShortcut != keys[3] {
		t.Fatal("shortcut conflict changed active bindings")
	}
	for _, signal := range keySignals {
		signal.Set(ui.KeyShortcut{})
	}
	p.save()
	for _, f := range a.settings.featureShortcuts() {
		if *f.binding != "" {
			t.Fatalf("%s failed to clear", f.id)
		}
	}
}
