package main

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygo-demo/locales"
)

func TestUpdatePreferencesDraft(t *testing.T) {
	a, p, tt := settingsDraftFixture(t, defaultSettings())
	p.tab.Set("about")
	u := &p.updates
	assertSettingsSaveEnabled(t, tt, false)
	if !u.checks.Peek() || u.downloads.Peek() || !tt.HasText("检查更新") || !tt.HasText("尚未检查") {
		t.Fatal(tt.Texts())
	}
	u.checks.Set(false)
	u.sync(true, true) // User opted into downloads from the plugin window.
	u.lastCheck.Set("2026-12-14 10:30")
	assertSettingsSaveEnabled(t, tt, true)
	if u.checks.Peek() || !u.downloads.Peek() || !tt.HasText(u.lastCheck.Peek()) {
		t.Fatal("refresh overwrote draft or lost plugin changes")
	}
	p.tab.Set("shortcuts")
	p.updateKey.Set(p.clipKey.Peek())
	p.save()
	if a.settings.UpdateShortcut != "" || p.updateKey.Peek() != p.clipKey.Peek() || !u.changed() {
		t.Fatal("conflict lost draft or changed settings")
	}
	k, _ := ui.ParseKeyShortcut("Ctrl+Alt+U")
	p.updateKey.Set(k)
	p.apply = func(appSettings) error { return errors.New("conflict") }
	p.save()
	if a.settings.UpdateShortcut != "" || p.updateKey.Peek() != k || !u.changed() {
		t.Fatal("failed registration applied draft")
	}
	p.reload()
	assertSettingsSaveEnabled(t, tt, false)
	if !u.checks.Peek() || !u.downloads.Peek() {
		t.Fatal("cancel did not restore plugin preferences")
	}
	p.tab.Set("about")
	u.ready.Set(true)
	tt.SetLocale("en")
	if !tt.HasText("Check for Updates") || !tt.HasText(locales.In("en").UpdateReady()) || !tt.HasText("Download manually") {
		t.Fatal(tt.Texts())
	}
}

func TestUpdateRelaunchFlushesDraft(t *testing.T) {
	t.Setenv("GEARSYS_CONFIG_DIR", t.TempDir())
	a := &application{settings: defaultSettings()}
	a.preferences = newSettingsPanel(a)
	a.preferences.updates.ready.Set(true)
	a.ai = newAIPanel(a)
	a.ai.draft.Set("unsent")
	e := &mygo.QuitEvent{}
	a.beforeQuit(e)
	if !a.quitting || e.DefaultPrevented() {
		t.Fatal("clean relaunch blocked")
	}
	d, err := readDrafts(a.ai.draftPath)
	if err != nil || d.Text[""] != "unsent" {
		t.Fatalf("draft missing: %v", err)
	}
	a.ai.draftPath = filepath.Join(a.ai.draftPath, "invalid")
	if a.ai.flushDrafts() {
		t.Fatal("draft write failure went unnoticed")
	}
}

func TestRenamedWindowsCopy(t *testing.T) {
	if !isUpdateExecutable(filepath.Join("folder", "gearflow.EXE")) || isUpdateExecutable("GearFlow (1).exe") {
		t.Fatal("the executable must match the Windows archive")
	}
	a, p, tt := settingsDraftFixture(t, defaultSettings())
	a.renamed = true
	p.tab.Set("about")
	tt.Frame()
	if !tt.HasText(locales.In("zh-Hans").RenamedExecutable()) || tt.HasText("检查更新") || !tt.HasText("手动下载") {
		t.Fatal(tt.Texts())
	}
}
