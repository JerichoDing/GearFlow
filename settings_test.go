package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	v := defaultSettings()
	v.ClipboardLimit = 20
	v.AutoPaste = false
	v.ClipboardPlacement = "right"
	v.AIShortcut = "Ctrl+Alt+J"
	if e := writeSettings(path, v); e != nil {
		t.Fatal(e)
	}
	got, e := readSettings(path)
	if e != nil || !sameSettings(got, v) {
		t.Fatalf("%+v %v", got, e)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal(info.Mode())
	}
	bad := v
	bad.ClipboardLimit = 0
	if writeSettings(path, bad) == nil {
		t.Fatal("invalid settings saved")
	}
	got, _ = readSettings(path)
	if !sameSettings(got, v) {
		t.Fatal("invalid save changed settings")
	}
}

func TestClipboardPlacementMigratesAndValidates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	v := defaultSettings()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var legacy map[string]any
	if err := json.Unmarshal(data, &legacy); err != nil {
		t.Fatal(err)
	}
	delete(legacy, "clipboardPlacement")
	data, _ = json.Marshal(legacy)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readSettings(path)
	if err != nil || !sameSettings(got, v) || got.ClipboardPlacement != "bottom" {
		t.Fatalf("legacy settings did not retain preferences with bottom layout: %+v, %v", got, err)
	}
	v.ClipboardPlacement = "left"
	if err := writeSettings(path, v); err == nil {
		t.Fatal("unsupported drawer placement accepted")
	}
	a := &application{settings: got}
	p := newSettingsPanel(a)
	tt := ui.NewTester(p.view, 780, 580)
	defer tt.Close()
	p.tab.Set("clipboard")
	tt.Frame()
	if err := tt.Click("右侧竖排"); err != nil {
		t.Fatal(err)
	}
	if p.placement.Peek() != "right" || a.settings.ClipboardPlacement != "bottom" {
		t.Fatal("layout selection must change the draft until saved")
	}
	a.settings.ClipboardPlacement = "right"
	p.reload()
	if p.placement.Peek() != "right" {
		t.Fatal("saved layout was lost on reload")
	}
}

func TestAIShortcutValidatesAgainstExistingBindings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"searchShortcut":"Ctrl+Alt+J","clipboardShortcut":"Ctrl+Alt+V","clipboardLimit":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := readSettings(path)
	if err != nil || v.SearchShortcut != "Ctrl+Alt+J" || v.ClipboardShortcut != "Ctrl+Alt+V" || v.AIShortcut != "" || v.ClipboardLimit != 42 {
		t.Fatalf("legacy settings changed: %+v, %v", v, err)
	}
	for _, key := range []string{"Alt+Ctrl+j", "Ctrl+Alt+V", "double-command", "J", "Ctrl+NotAKey"} {
		v.AIShortcut = key
		if err := validateSettings(v); err == nil {
			t.Errorf("accepted unavailable or invalid AI shortcut %q", key)
		}
	}
}

func TestSettingsRejectUnsafeAIEndpoints(t *testing.T) {
	for _, endpoint := range []string{
		"http://api.example.com/v1",
		"https://user:secret@api.example.com/v1",
		"https://api.example.com/v1?api_key=secret",
		"https://api.example.com/v1#secret",
		"file:///etc/config",
	} {
		v := defaultSettings()
		v.AIBaseURL = endpoint
		if err := validateSettings(v); err == nil {
			t.Errorf("accepted unsafe endpoint %q", endpoint)
		}
	}
	for _, endpoint := range []string{"https://api.example.com/v1", "http://localhost:11434/v1", "http://127.0.0.1:8080/v1", ""} {
		v := defaultSettings()
		v.AIBaseURL = endpoint
		if err := validateSettings(v); err != nil {
			t.Errorf("rejected endpoint %q: %v", endpoint, err)
		}
	}
}

func TestAISecretIsolatedByServiceAddress(t *testing.T) {
	key := aiSecretKey("https://api.example.com/v1")
	for _, equivalent := range []string{" https://api.example.com/v1 ", "https://api.example.com/v1/"} {
		if aiSecretKey(equivalent) != key {
			t.Errorf("whitespace/slash change lost same service key: %q", equivalent)
		}
	}
	for _, different := range []string{"https://other.example.com/v1", "https://api.example.com/other/v1", "https://api.example.com:8443/v1", "http://localhost:11434/v1"} {
		if aiSecretKey(different) == key {
			t.Errorf("credential identity shared with %q", different)
		}
	}
}
func TestSettingsAndAIViews(t *testing.T) {
	a := &application{settings: defaultSettings(), permissions: newPermissionPanel()}
	p := newSettingsPanel(a)
	tt := ui.NewTester(p.view, 780, 580)
	defer tt.Close()
	for _, tab := range []string{"应用搜索", "剪切板", "AI 服务", "权限"} {
		p.tab.Set(testTabIDs[tab])
		tt.Frame()
		if !tt.HasText(tab) {
			t.Fatalf("missing section %s", tab)
		}
	}
	store, e := OpenChatStore("")
	if e != nil {
		t.Fatal(e)
	}
	ai := &aiPanel{app: a, store: store, sessions: ui.NewSignalFunc([]ChatSession(nil), func(a, b []ChatSession) bool { return false }), messages: ui.NewSignalFunc([]ChatMessage(nil), func(a, b []ChatMessage) bool { return false }), draft: ui.NewSignal(""), filter: ui.NewSignal(""), title: ui.NewSignal("新会话"), status: newLiveText(), busy: ui.NewSignal(false), deleteArmed: ui.NewSignal(false), pending: newLiveText()}
	at := ui.NewTester(ai.view, 940, 660)
	defer at.Close()
	if !at.HasText("有什么可以帮你？") {
		t.Fatal("missing AI start")
	}
	ai.messages.Set([]ChatMessage{{Role: "user", Content: "你好"}, {Role: "assistant", Content: "你好"}, {Role: "user", Content: "你好"}})
	at.Frame()
	if dir := os.Getenv("GEARSYS_PREVIEW_DIR"); dir != "" {
		os.MkdirAll(dir, 0755)
		for _, tab := range []string{"应用搜索", "剪切板", "AI 服务", "权限"} {
			p.tab.Set(testTabIDs[tab])
			tt.Frame()
			savePreview(t, tt, filepath.Join(dir, "settings-"+tab+".png"))
		}
		savePreview(t, at, filepath.Join(dir, "ai-chat.png"))
		ai.pending.Set("修改 com.apple.dock\nautohide\n原值：false\n新值：true\n类型：boolean\n仅修改此用户的这一项偏好；部分应用需重新打开后生效。")
		at.Frame()
		savePreview(t, at, filepath.Join(dir, "ai-confirm.png"))
	}
}
func TestSearchTabOpensAI(t *testing.T) {
	l := newLauncher()
	count := 0
	l.openAI = func() { count++ }
	tt := ui.NewTester(l.view, width, height)
	defer tt.Close()
	tt.Key(0, ui.KeyTab)
	if count != 1 {
		t.Fatalf("Tab dispatched %d times", count)
	}
}

func TestSettingsFooterShowsActiveShortcut(t *testing.T) {
	a := &application{settings: defaultSettings(), permissions: newPermissionPanel()}
	a.settings.SearchShortcut = "Alt+Space"
	p := newSettingsPanel(a)
	tt := ui.NewTester(p.view, 740, 580)
	defer tt.Close()
	assertFooter := func(want string, unsaved bool) {
		t.Helper()
		tt.Frame()
		if !tt.HasText(want) || tt.HasText("未保存") != unsaved {
			t.Fatalf("footer shortcut=%q unsaved=%v; texts=%q", want, unsaved, tt.Texts())
		}
		if _, ok := tt.Find("当前唤起快捷键"); !ok {
			t.Fatal("active shortcut has no accessible label")
		}
	}
	assertFooter(shortcutDisplay("Alt+Space"), false)
	newSearch, _ := ui.ParseKeyShortcut("Ctrl+Shift+K")
	p.searchKey.Set(newSearch)
	assertFooter(shortcutDisplay("Alt+Space"), true)
	// Save succeeds before the active status is updated. A draft alone must
	// never claim that a newly recorded shortcut is already active.
	a.settings.SearchShortcut = newSearch.Accelerator()
	p.reload()
	assertFooter(shortcutDisplay("Ctrl+Shift+K"), false)
	p.tab.Set("clipboard")
	assertFooter(shortcutDisplay(clipboardAccelerator), false)
	newClipboard, _ := ui.ParseKeyShortcut("Ctrl+Shift+B")
	p.clipKey.Set(newClipboard)
	assertFooter(shortcutDisplay(clipboardAccelerator), true)
	a.settings.ClipboardShortcut = newClipboard.Accelerator()
	p.reload()
	assertFooter(shortcutDisplay("Ctrl+Shift+B"), false)
	p.status.Set("快捷键已被其他程序占用")
	tt.Frame()
	if !tt.HasText("快捷键已被其他程序占用") {
		t.Fatal("shortcut status hid the settings error")
	}
	p.tab.Set("ai")
	tt.Frame()
	if !tt.HasText("Tab") || !tt.HasText(shortcutDisplay("CmdOrCtrl+Enter")) {
		t.Fatal("AI footer is missing entry/send shortcuts")
	}
	p.tab.Set("permissions")
	tt.Frame()
	if !tt.HasText("权限按需开启") {
		t.Fatal("permissions footer did not change with selected feature")
	}
}
