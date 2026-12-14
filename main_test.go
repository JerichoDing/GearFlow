package main

import (
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Existing interaction fixtures exercise the Chinese UI. Tests of live
// switching set the window locale explicitly.
func TestMain(m *testing.M) {
	if os.Getenv("MYGO_LOCALE") == "" {
		os.Setenv("MYGO_LOCALE", "zh-Hans")
	}
	os.Exit(m.Run())
}

var testTabIDs = map[string]string{"应用搜索": "search", "剪切板": "clipboard", "AI 服务": "ai", "权限": "permissions"}

var testApps = []string{"Calendar", "Visual Studio Code", "Activity Monitor", "Code Editor", "Xcode", "Calculator"}

func installed() []mygo.InstalledApp {
	var apps []mygo.InstalledApp
	for _, name := range testApps {
		apps = append(apps, mygo.InstalledApp{Name: name, Path: "/" + name})
	}
	return apps
}

func TestFilter(t *testing.T) {
	apps := installed()
	for query, want := range map[string][]string{
		"":     testApps,
		"cal":  {"Calendar", "Calculator"},
		"code": {"Code Editor", "Visual Studio Code", "Xcode"},
		"vsc":  {"Visual Studio Code"},
		"ACT":  {"Activity Monitor", "Calculator"},
		"zzz":  nil,
	} {
		var got []string
		for _, a := range filter(apps, query) {
			got = append(got, a.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", query, got, want)
		}
	}
}

// Typing filters the apps, the arrows choose among them from the search
// field, and Enter opens the one chosen and hides the panel; Escape
// clears the query, then hides.
func TestPanel(t *testing.T) {
	l := newLauncher()
	var launched []string
	hidden := 0
	l.launch = func(a mygo.InstalledApp) error { launched = append(launched, a.Name); return nil }
	l.hide = func() { hidden++ }
	l.iconOf = func(mygo.InstalledApp) *ui.Bitmap { return nil }
	tt := ui.NewTester(l.view, width, height)
	defer tt.Close()
	if !tt.Focused("搜索应用") {
		t.Fatal("search field should take focus immediately")
	}
	if !tt.HasText("没有找到应用") {
		t.Fatalf("texts %q", tt.Texts())
	}
	l.apps.Set(installed())
	tt.Frame()
	if !tt.HasText("Calendar") || tt.HasText("没有找到应用") {
		t.Fatalf("texts %q", tt.Texts())
	}
	if err := tt.Focus("搜索应用"); err != nil {
		t.Fatal(err)
	}
	tt.Type("code")
	tt.Key(0, ui.KeyDown)
	if l.chosen.Peek() != "/Visual Studio Code" {
		t.Errorf("Down chose %q", l.chosen.Peek())
	}
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(launched, []string{"Visual Studio Code"}) || hidden != 1 {
		t.Errorf("Enter launched %v, hid %d", launched, hidden)
	}
	tt.Key(0, ui.KeyEscape)
	if l.query.Peek() != "" || hidden != 1 {
		t.Errorf("Escape left %q, hid %d", l.query.Peek(), hidden)
	}
	tt.Key(0, ui.KeyEscape)
	if hidden != 2 {
		t.Errorf("Escape with no query hid %d times", hidden)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

func TestChineseApplicationAliases(t *testing.T) {
	apps := []mygo.InstalledApp{{Name: "Photos", ID: "com.apple.Photos", Path: "/System/Applications/Photos.app"}, {Name: "Calendar", ID: "com.apple.iCal", Path: "/System/Applications/Calendar.app"}, {Name: "TextEdit", ID: "com.apple.TextEdit", Path: "/System/Applications/TextEdit.app"}}
	for query, want := range map[string]string{"照片": "Photos", "photo": "Photos", "日历": "Calendar", "文本编辑": "TextEdit"} {
		got := filter(apps, query)
		if len(got) == 0 || got[0].Name != want {
			t.Errorf("%q: %v", query, got)
		}
	}
}
