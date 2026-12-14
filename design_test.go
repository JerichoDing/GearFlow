package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestIconActionsRemainAccessible(t *testing.T) {
	l := newLauncher()
	opened := 0
	l.openSettings = func() { opened++ }
	tt := ui.NewTester(l.view, width, height)
	defer tt.Close()
	button, ok := tt.AccessByRole(ui.RoleButton, "设置")
	if !ok || !button.Focusable || button.Description == "" {
		t.Fatal("settings icon must have a button role, keyboard focus and tooltip")
	}
	if err := tt.Focus("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if opened != 1 {
		t.Fatal("settings icon did not activate from keyboard")
	}
}

func TestAIIconToolbarAndSelection(t *testing.T) {
	t.Setenv("GEARSYS_CONFIG_DIR", t.TempDir())
	a := &application{settings: defaultSettings()}
	p := newAIPanel(a)
	tt := ui.NewTester(p.view, 940, 660)
	defer tt.Close()
	if err := tt.Click("新建会话"); err != nil {
		t.Fatal(err)
	}
	id := p.current
	if id == "" || p.selected.Peek() != id {
		t.Fatal("new conversation was not selected")
	}
	p.title.Set("图标交互测试")
	tt.Frame()
	if err := tt.Click("保存会话标题"); err != nil {
		t.Fatal(err)
	}
	if session, _ := p.store.Get(id); session.Title != "图标交互测试" {
		t.Fatal("rename icon did not save title")
	}
	if selected, ok := tt.AccessByRole(ui.RoleButton, "图标交互测试"); !ok || !selected.Checked {
		t.Fatal("conversation selection is not accessible")
	}
	if err := tt.Click("删除会话"); err != nil {
		t.Fatal(err)
	}
	if _, ok := p.store.Get(id); !ok {
		t.Fatal("delete icon skipped confirmation")
	}
	if err := tt.Click("取消删除"); err != nil {
		t.Fatal(err)
	}
	if p.deleteArmed.Peek() {
		t.Fatal("cancel did not dismiss delete confirmation")
	}
	if err := tt.Click("删除会话"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("确认删除"); err != nil {
		t.Fatal(err)
	}
	if _, ok := p.store.Get(id); ok {
		t.Fatal("confirmed conversation was not deleted")
	}
}

func TestSettingsSidebarSelection(t *testing.T) {
	p := newSettingsPanel(&application{settings: defaultSettings(), permissions: newPermissionPanel()})
	tt := ui.NewTester(p.view, 740, 580)
	defer tt.Close()
	for _, tab := range []string{"剪切板", "AI 服务", "权限", "应用搜索"} {
		if err := tt.Click(tab); err != nil {
			t.Fatal(err)
		}
		if p.tab.Peek() != testTabIDs[tab] {
			t.Fatalf("sidebar did not switch to %s", tab)
		}
		item, ok := tt.AccessByRole(ui.RoleButton, tab)
		if !ok || !item.Checked {
			t.Fatalf("%s selection missing from accessibility tree", tab)
		}
		for _, name := range []string{"取消", "保存设置"} {
			button, ok := tt.AccessByRole(ui.RoleButton, name)
			if !ok || button.Offscreen {
				t.Fatalf("%s not visible at minimum window size", name)
			}
		}
	}
}

// Export the same content in both desktop appearances for visual review.
func TestDesignPreviews(t *testing.T) {
	dir := os.Getenv("GEARSYS_PREVIEW_DIR")
	if dir == "" {
		t.Skip("set GEARSYS_PREVIEW_DIR to export UI previews")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Setenv("GEARSYS_CONFIG_DIR", filepath.Join(dataDir, mode))
		a := &application{settings: defaultSettings(), permissions: newPermissionPanel()}
		p := newSettingsPanel(a)
		tt := ui.NewTesterWith(p.view, 840, 660, ui.TesterOptions{Dark: dark})
		for _, tab := range []string{"应用搜索", "剪切板", "AI 服务", "权限"} {
			p.tab.Set(testTabIDs[tab])
			savePreview(t, tt, filepath.Join(dir, "settings-"+tab+"-"+mode+".png"))
		}
		tt.Close()
		ai := newAIPanel(a)
		at := ui.NewTesterWith(ai.view, 940, 660, ui.TesterOptions{Dark: dark})
		ai.newSession()
		savePreview(t, at, filepath.Join(dir, "ai-empty-"+mode+".png"))
		ai.title.Set("让日常工作更高效")
		ai.rename()
		ai.messages.Set([]ChatMessage{{Role: "user", Content: "怎么快速打开照片应用？"}, {Role: "assistant", Content: "唤起应用搜索，输入「照片」或 Photos，再按 Enter 即可打开。\n\n你也可以在搜索框按 Tab，回到这里继续对话。"}})
		savePreview(t, at, filepath.Join(dir, "ai-chat-"+mode+".png"))
		ai.pending.Set("偏好域：com.apple.dock\n键名：autohide\n原值：false\n新值：true\n类型：boolean")
		at.Resize(820, 640)
		savePreview(t, at, filepath.Join(dir, "ai-confirm-"+mode+".png"))
		at.Close()
	}
}
