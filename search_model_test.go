package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestFeishuChineseAndPinyinSearch(t *testing.T) {
	// The first fixture uses the metadata from this machine's installed app:
	// its bundle is Lark.app, while CFBundleName is Feishu and zh_CN is 飞书.
	for _, app := range []mygo.InstalledApp{
		{Name: "Feishu", ID: "com.electron.lark", Path: "/Applications/Lark.app"},
		{Name: "Messaging", ID: "com.electron.lark", Path: "/Applications/Messaging.app"},
		{Name: "Messaging", Path: "/Applications/Feishu.app"},
		{Name: "飞书", Path: `C:\Users\demo\AppData\Roaming\Microsoft\Windows\Start Menu\Programs\飞书.lnk`},
		{Name: "Messaging", Path: `C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Feishu.lnk`},
	} {
		t.Run(app.Name+"/"+app.Path, func(t *testing.T) {
			apps := []mygo.InstalledApp{{Name: "Calculator", Path: "/Applications/Calculator.app"}, app}
			for _, query := range []string{"飞书", "feishu", "FEISHU", "fei shu", "fs"} {
				got := filter(apps, query)
				if len(got) == 0 || got[0] != app {
					t.Errorf("query %q returned %v, want original app %+v first", query, got, app)
				}
			}
		})
	}
}

func TestChineseNamesAndAliasesSupportPinyin(t *testing.T) {
	for _, tc := range []struct {
		app     mygo.InstalledApp
		queries []string
	}{
		{mygo.InstalledApp{Name: "备忘录", Path: "/Applications/备忘录.app"}, []string{"备忘录", "beiwanglu", "bwl"}},
		{mygo.InstalledApp{Name: "Notes", ID: "com.apple.Notes", Path: "/System/Applications/Notes.app"}, []string{"备忘录", "beiwanglu", "bwl", "Notes"}},
		{mygo.InstalledApp{Name: "我的工具", Path: "/Applications/我的工具.app"}, []string{"我的工具", "wodegongju", "wdgj"}},
		{mygo.InstalledApp{Name: "项目助手 Pro", Path: "/Applications/项目助手 Pro.app"}, []string{"项目助手", "xiangmuzhushoupro", "xiang mu zhu shou pro", "xmzspro"}},
	} {
		t.Run(tc.app.Name, func(t *testing.T) {
			for _, query := range tc.queries {
				got := filter([]mygo.InstalledApp{tc.app}, query)
				if !slices.Equal(got, []mygo.InstalledApp{tc.app}) {
					t.Errorf("query %q returned %v, want unchanged app %+v", query, got, tc.app)
				}
			}
		})
	}
}

func TestApplicationSearchPrefersExactDisplayName(t *testing.T) {
	for _, tc := range []struct {
		query string
		apps  []mygo.InstalledApp
		want  mygo.InstalledApp
	}{
		{
			"飞书",
			[]mygo.InstalledApp{
				{Name: "飞书助手", Path: "/Applications/飞书助手.app"},
				{Name: "Feishu", ID: "com.electron.lark", Path: "/Applications/Lark.app"},
				{Name: "飞书", Path: "/Applications/飞书.app"},
			},
			mygo.InstalledApp{Name: "飞书", Path: "/Applications/飞书.app"},
		},
		{
			"feishu",
			[]mygo.InstalledApp{
				{Name: "Feishu Beta", Path: "/Applications/Feishu Beta.app"},
				{Name: "飞书", Path: "/Applications/飞书.app"},
				{Name: "Feishu", Path: "/Applications/Feishu.app"},
			},
			mygo.InstalledApp{Name: "Feishu", Path: "/Applications/Feishu.app"},
		},
	} {
		t.Run(tc.query, func(t *testing.T) {
			got := filter(tc.apps, tc.query)
			if len(got) == 0 || got[0] != tc.want {
				t.Fatalf("exact display name must rank first: got %v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPinyinSearchKeepsEmptyQueryAndNoMatchBehavior(t *testing.T) {
	apps := []mygo.InstalledApp{
		{Name: "Feishu", ID: "com.electron.lark", Path: "/Applications/Lark.app"},
		{Name: "备忘录", Path: "/Applications/备忘录.app"},
	}
	if got := filter(apps, "  "); !slices.Equal(got, apps) {
		t.Fatalf("empty query reordered or changed apps: %v", got)
	}
	for _, query := range []string{"not-installed-app-qz198734", "不存在的中文应用"} {
		if got := filter(apps, query); len(got) != 0 {
			t.Errorf("unrelated query %q returned %v", query, got)
		}
	}
}

func TestLauncherChineseAndPinyinLaunchOriginalApp(t *testing.T) {
	app := mygo.InstalledApp{Name: "Feishu", ID: "com.electron.lark", Path: "/Applications/Lark.app"}
	l := newLauncher()
	l.iconOf = func(mygo.InstalledApp) *ui.Bitmap { return nil }
	var launched []mygo.InstalledApp
	l.launch = func(app mygo.InstalledApp) error { launched = append(launched, app); return nil }
	l.hide = func() {}
	tt := ui.NewTester(l.view, width, height)
	defer tt.Close()
	l.apps.Set([]mygo.InstalledApp{app})
	for _, query := range []string{"飞书", "feishu"} {
		l.query.Set("")
		tt.Frame()
		if err := tt.Focus("搜索应用"); err != nil {
			t.Fatal(err)
		}
		tt.Type(query)
		if !tt.HasText("Feishu") || tt.HasText("没有找到应用") || l.chosen.Peek() != app.Path {
			t.Fatalf("query %q did not select original app: texts=%q, chosen=%q", query, tt.Texts(), l.chosen.Peek())
		}
		tt.Key(0, ui.KeyEnter)
	}
	if !slices.Equal(launched, []mygo.InstalledApp{app, app}) {
		t.Fatalf("search changed launch target: %v", launched)
	}
	// Reloading the installed-app list must discard the previous search index,
	// even when the current query has not changed.
	replacement := mygo.InstalledApp{Name: "我的工具", Path: "/Applications/我的工具.app"}
	l.apps.Set([]mygo.InstalledApp{replacement})
	tt.Frame()
	if len(l.results.Peek()) != 0 || !tt.HasText("没有找到应用") {
		t.Fatal("removed application remained searchable after the app list refreshed")
	}
	l.query.Set("wodegongju")
	tt.Frame()
	if l.chosen.Peek() != replacement.Path || !tt.HasText("我的工具") {
		t.Fatal("new application's pinyin was not indexed after the app list refreshed")
	}
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(launched, []mygo.InstalledApp{app, app, replacement}) {
		t.Fatalf("refreshed index used the wrong launch target: %v", launched)
	}
}
