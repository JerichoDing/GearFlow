package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygo-demo/locales"
)

func TestLiveLanguageSwitch(t *testing.T) {
	t.Setenv("GEARSYS_CONFIG_DIR", t.TempDir())
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		opts := ui.TesterOptions{Dark: dark}
		a := &application{settings: defaultSettings(), permissions: newPermissionPanel()}
		settings := newSettingsPanel(a)
		settings.tab.Set("ai")
		settings.model.Set("unsaved-model")
		settings.status.Show(locales.Unsaved)
		tt := ui.NewTesterWith(settings.view, 740, 580, opts)
		tt.SetLocale("en")
		if !tt.HasText("AI-powered Desktop Productivity Tool") || !tt.HasText("Unsaved") {
			t.Fatalf("settings language: %q", tt.Texts())
		}
		if err := tt.Click("Language"); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(tt.Menu(), []string{"Follow system", "简体中文", "English"}) {
			t.Fatalf("language menu %v", tt.Menu())
		}
		tt.CloseMenu()
		saveLocalePreview(t, tt, "settings-en-"+mode)
		tt.SetLocale("zh-Hans")
		if settings.tab.Peek() != "ai" || settings.model.Peek() != "unsaved-model" || !tt.HasText("未保存") {
			t.Fatal("lost settings draft or stale notice")
		}
		saveLocalePreview(t, tt, "settings-zh-"+mode)
		tt.Close()

		l := newLauncher()
		l.iconOf = func(mygo.InstalledApp) *ui.Bitmap { return nil }
		l.apps.Set([]mygo.InstalledApp{{Name: "Tool A", Path: "/A"}, {Name: "Tool B", Path: "/B"}})
		l.localizedNames.Set(map[string]applicationNameInfo{"/B": {chineseName: "工具乙", englishName: "Tool B"}})
		search := ui.NewTesterWith(l.view, width, height, opts)
		l.query.Set("Tool")
		search.Frame()
		l.chosen.Set("/B")
		search.SetLocale("en")
		if l.chosen.Peek() != "/B" || l.query.Peek() != "Tool" || !search.HasText("Tool B") {
			t.Fatalf("selection=%q query=%q texts=%q", l.chosen.Peek(), l.query.Peek(), search.Texts())
		}
		saveLocalePreview(t, search, "search-en-"+mode)
		search.SetLocale("zh-Hans")
		if !search.HasText("工具乙") || l.chosen.Peek() != "/B" {
			t.Fatal("search display did not switch back")
		}
		saveLocalePreview(t, search, "search-zh-"+mode)
		search.Close()

		store, _ := openHistory("")
		store.entries = sampleEntries(t)
		cp := newClipboardPanel(store)
		clip := ui.NewTesterWith(cp.view, 1100, clipboardHeight, opts)
		selected := cp.chosen.Peek()
		clip.SetLocale("en")
		if !clip.HasText("All items") || !clip.HasText("Text") || cp.chosen.Peek() != selected {
			t.Fatalf("clipboard language or selection: %v", clip.Texts())
		}
		saveLocalePreview(t, clip, "clipboard-en-"+mode)
		clip.SetLocale("zh-Hans")
		if !clip.HasText("文本") || cp.chosen.Peek() != selected {
			t.Fatal("clipboard state lost")
		}
		saveLocalePreview(t, clip, "clipboard-zh-"+mode)
		clip.Close()
		store.close()

		ai := newAIPanel(a)
		ai.draft.Set("draft 保留")
		ai.status.Show(locales.Requesting)
		chat := ui.NewTesterWith(ai.view, 820, 640, opts)
		chat.SetLocale("en")
		if !chat.HasText("Everything at your fingertips.") || !chat.HasText("Waiting for a reply…") {
			t.Fatalf("English conversation: %v", chat.Texts())
		}
		saveLocalePreview(t, chat, "ai-en-"+mode)
		chat.SetLocale("zh-Hans")
		if ai.draft.Peek() != "draft 保留" || !chat.HasText("让效率触手可及。") || !chat.HasText("正在请求…") {
			t.Fatal("conversation draft or labels lost")
		}
		saveLocalePreview(t, chat, "ai-zh-"+mode)
		chat.Close()
	}
}

func saveLocalePreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if dir := os.Getenv("GEARSYS_PREVIEW_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		savePreview(t, tt, filepath.Join(dir, name+".png"))
	}
}

func checkTrayShortcut(t *testing.T, item *mygo.MenuItem, key, fallback string) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		want := shortcutDisplay(key)
		if key == "" {
			want = fallback
		}
		if item.Accelerator != "" || item.Badge != want || item.BadgeAlign != mygo.BadgeAlignLeft {
			t.Fatalf("menu item %q: badge %q, alignment %q, accelerator %q; want one left-aligned hint %q", item.ID, item.Badge, item.BadgeAlign, item.Accelerator, want)
		}
	} else if key == "double-command" {
		if item.Badge != shortcutDisplay(key) || item.Accelerator != "" {
			t.Fatal(item)
		}
	} else if item.Accelerator != key || item.Badge != fallback {
		t.Fatalf("menu item %q: accelerator %q, badge %q", item.ID, item.Accelerator, item.Badge)
	}
}

func TestTrayMenuUsesSavedShortcutsAndCurrentLanguage(t *testing.T) {
	a := &application{settings: defaultSettings()}
	a.settings.SearchShortcut = "double-command"
	window := ui.NewTester(func() {}, 100, 100)
	defer window.Close()
	window.SetLocale("zh-Hans")
	items := a.trayMenu().Items()
	if items[0].Label != "应用搜索" || items[1].Label != "剪切板历史" || items[2].Label != "AI 会话" || items[3].Label != "设置…" || items[4].Label != "检查更新" {
		t.Fatal("Chinese tray labels")
	}
	checkTrayShortcut(t, items[0], "double-command", "")
	checkTrayShortcut(t, items[1], a.settings.ClipboardShortcut, "")
	checkTrayShortcut(t, items[2], "", "搜索中按 Tab")
	a.settings.SearchShortcut = "Alt+Space"
	a.settings.ClipboardShortcut = "Ctrl+Shift+C"
	a.settings.AIShortcut = "Ctrl+Alt+J"
	a.settings.SettingsShortcut = "Ctrl+Alt+S"
	a.settings.UpdateShortcut = "Ctrl+Alt+U"
	a.settings.QuitShortcut = "Ctrl+Alt+Q"
	window.SetLocale("en")
	items = a.trayMenu().Items()
	if items[0].Label != "Search" || items[1].Label != "Clipboard" || items[2].Label != "AI" || items[3].Label != "Settings…" || items[4].Label != "Check for Updates" || items[6].Label != "Quit" {
		t.Fatal("English tray labels")
	}
	for _, feature := range a.settings.featureShortcuts() {
		checkTrayShortcut(t, a.trayMenu().ItemByID(feature.id), *feature.binding, "")
	}
	a.settings.AIShortcut = ""
	checkTrayShortcut(t, a.trayMenu().ItemByID("ai"), "", "Tab in Search")
}

func TestAIReplyLanguage(t *testing.T) {
	for locale, language := range map[string]string{"en": "English", "zh-Hans": "Simplified Chinese"} {
		prompt := aiSystemPrompt(locale)
		if !strings.Contains(prompt, "Reply in "+language) || !strings.Contains(prompt, "unless the user requests another language") {
			t.Fatal(prompt)
		}
	}
}
