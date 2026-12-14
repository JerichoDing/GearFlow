package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestLocalizedApplicationNamesSupportChineseAndPinyin(t *testing.T) {
	// These names deliberately do not appear in the built-in alias table. A
	// newly installed app must be searchable from its own localized metadata.
	fixtures := []struct {
		app     mygo.InstalledApp
		names   []string
		queries []string
	}{
		{
			mygo.InstalledApp{Name: "CanvasRelay", ID: "org.example.canvasrelay", Path: "/Applications/CanvasRelay.app"},
			[]string{"星河画板", "星河畫板", "CanvasRelay", "星河画板"},
			[]string{"星河画板", "星河畫板", "xinghehuaban", "XINGHEHUABAN", "xing he hua ban", "xhhb", "CanvasRelay"},
		},
		{
			mygo.InstalledApp{Name: "NotebookRelay", ID: "org.example.notebookrelay", Path: "/Applications/NotebookRelay.app"},
			[]string{"白云记事"},
			[]string{"白云记事", "baiyunjishi", "byjs", "NotebookRelay"},
		},
		{
			mygo.InstalledApp{Name: "StudioRelay", ID: "org.example.studiorelay", Path: `shell:AppsFolder\org.example.studiorelay!App`},
			[]string{"远山计划 Pro 2"},
			[]string{"远山计划", "yuanshanjihuapro2", "yuan shan ji hua pro 2", "ysjhpro2", "StudioRelay"},
		},
		{
			mygo.InstalledApp{Name: "AudioRelay", ID: "org.example.audiorelay", Path: "/Applications/AudioRelay.app"},
			[]string{"音乐播放器"},
			[]string{"音乐播放器", "yinyuebofangqi", "yybfq", "AudioRelay"},
		},
		{
			mygo.InstalledApp{Name: "MountainRelay", ID: "org.example.mountainrelay", Path: "/Applications/MountainRelay.app"},
			[]string{"重庆助手"},
			[]string{"重庆助手", "chongqingzhushou", "cqzs", "MountainRelay"},
		},
	}
	var apps []mygo.InstalledApp
	names := make(map[string][]string)
	for _, fixture := range fixtures {
		apps = append(apps, fixture.app)
		names[fixture.app.Path] = fixture.names
	}
	index := newLocalizedAppSearchIndex(apps, names)
	for _, fixture := range fixtures {
		t.Run(fixture.app.Name, func(t *testing.T) {
			for _, query := range fixture.queries {
				got := index.filter(query)
				if query == fixture.app.Name {
					// Existing subsequence matching may return other apps after
					// the exact English name; its first result must be unchanged.
					if len(got) == 0 || got[0] != fixture.app {
						t.Errorf("query %q returned %v, want original installed app %+v first", query, got, fixture.app)
					}
					continue
				}
				if !slices.Equal(got, []mygo.InstalledApp{fixture.app}) {
					t.Errorf("query %q returned %v, want original installed app %+v", query, got, fixture.app)
				}
			}
		})
	}
	for _, query := range []string{"zzqxv98765", "不存在的独立程序", "xinghebaiyunjishi"} {
		if got := index.filter(query); len(got) != 0 {
			t.Errorf("unrelated query %q matched %v", query, got)
		}
	}
	if got := index.filter("  "); !slices.Equal(got, apps) {
		t.Fatalf("empty query changed app order or identity: %v", got)
	}
}

func TestLocalizedApplicationNamesRefreshWithoutStaleMatches(t *testing.T) {
	app := mygo.InstalledApp{Name: "RenamedRelay", ID: "org.example.renamedrelay", Path: "/Applications/RenamedRelay.app"}
	apps := []mygo.InstalledApp{app}
	names := map[string][]string{app.Path: {"海风工具"}}
	before := newLocalizedAppSearchIndex(apps, names)
	if got := before.filter("haifenggongju"); !slices.Equal(got, apps) {
		t.Fatalf("initial localized name missing: %v", got)
	}
	// An application update can change localization without changing its
	// bundle identifier, path or English display name.
	names[app.Path][0] = "星辰工坊"
	after := newLocalizedAppSearchIndex(apps, names)
	for _, query := range []string{"海风工具", "haifenggongju", "hfgj"} {
		if got := after.filter(query); len(got) != 0 {
			t.Errorf("stale localized name %q remained after rebuilding: %v", query, got)
		}
	}
	for _, query := range []string{"星辰工坊", "xingchengongfang", "xcgf", "RenamedRelay"} {
		if got := after.filter(query); !slices.Equal(got, apps) {
			t.Errorf("new localized name %q missing after rebuilding: %v", query, got)
		}
	}
	if got := before.filter("海风工具"); !slices.Equal(got, apps) {
		t.Fatal("metadata update unexpectedly mutated an existing index snapshot")
	}
	removed := newLocalizedAppSearchIndex(nil, names)
	if got := removed.filter("星辰工坊"); len(got) != 0 {
		t.Fatal("metadata resurrected an uninstalled application")
	}
	withoutMetadata := newLocalizedAppSearchIndex(apps, nil)
	if got := withoutMetadata.filter("RenamedRelay"); !slices.Equal(got, apps) {
		t.Fatal("missing localized resources made the original app unsearchable")
	}
	if got := withoutMetadata.filter("星辰工坊"); len(got) != 0 {
		t.Fatal("missing localized resources retained an unrelated cached translation")
	}
}

func TestLocalizedApplicationSearchPrefersExactDisplayName(t *testing.T) {
	localized := mygo.InstalledApp{Name: "CanvasRelay", ID: "org.example.canvasrelay", Path: "/Applications/CanvasRelay.app"}
	prefix := mygo.InstalledApp{Name: "星河画板助手", ID: "org.example.canvashelper", Path: "/Applications/CanvasHelper.app"}
	exact := mygo.InstalledApp{Name: "星河画板", ID: "org.example.canvasdirect", Path: "/Applications/CanvasDirect.app"}
	apps := []mygo.InstalledApp{prefix, localized, exact}
	index := newLocalizedAppSearchIndex(apps, map[string][]string{localized.Path: {"星河画板"}})
	got := index.filter("星河画板")
	if !slices.Equal(got, []mygo.InstalledApp{exact, localized, prefix}) {
		t.Fatalf("display-name exact match should precede localized exact and prefix matches: %v", got)
	}
}

func TestLauncherLocalizedNamesLaunchOriginalApplicationAndRefresh(t *testing.T) {
	app := mygo.InstalledApp{Name: "AuroraDesk", ID: "org.example.auroradesk", Path: "/Applications/AuroraDesk.app"}
	l := newLauncher()
	l.iconOf = func(mygo.InstalledApp) *ui.Bitmap { return nil }
	var launched []mygo.InstalledApp
	l.launch = func(target mygo.InstalledApp) error { launched = append(launched, target); return nil }
	l.hide = func() {}
	tt := ui.NewTester(l.view, width, height)
	defer tt.Close()
	l.apps.Set([]mygo.InstalledApp{app})
	l.localizedNames.Set(map[string]applicationNameInfo{app.Path: {names: []string{"云海工作台"}, chineseName: "云海工作台"}})
	for _, query := range []string{"云海工作台", "AuroraDesk", "yunhaigongzuotai", "yhgzt"} {
		l.query.Set("")
		tt.Frame()
		if err := tt.Focus("搜索应用"); err != nil {
			t.Fatal(err)
		}
		tt.Type(query)
		if !tt.HasText("云海工作台") || !tt.HasText(app.Name+" · "+where(app)) || tt.HasText("没有找到应用") || l.chosen.Peek() != app.Path {
			t.Fatalf("query %q did not select original app: texts=%q, chosen=%q", query, tt.Texts(), l.chosen.Peek())
		}
		tt.Key(0, ui.KeyEnter)
	}
	if !slices.Equal(launched, []mygo.InstalledApp{app, app, app, app}) {
		t.Fatalf("localized search changed the launch target: %v", launched)
	}
	// Only localization changed: the apps signal, path and current query stay
	// the same. The view must still rebuild its index and discard the old name.
	l.localizedNames.Set(map[string]applicationNameInfo{app.Path: {names: []string{"青山记事本"}, chineseName: "青山记事本"}})
	tt.Frame()
	if len(l.results.Peek()) != 0 || !tt.HasText("没有找到应用") {
		t.Fatal("old name remained searchable after localization-only refresh")
	}
	l.query.Set("qingshanjishiben")
	tt.Frame()
	if l.chosen.Peek() != app.Path || !tt.HasText("青山记事本") {
		t.Fatal("new localized name was not indexed without an app-list change")
	}
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(launched, []mygo.InstalledApp{app, app, app, app, app}) {
		t.Fatalf("updated localization changed the launch target: %v", launched)
	}
	// The selected app and result objects are unchanged during metadata-only
	// refreshes. Existing rows must still update their visible and AX names.
	l.query.Set("AuroraDesk")
	tt.Frame()
	l.localizedNames.Set(map[string]applicationNameInfo{app.Path: {names: []string{"星河工作台"}, chineseName: "星河工作台"}})
	tt.Frame()
	if !tt.HasText("星河工作台") || tt.HasText("青山记事本") {
		t.Fatalf("display name did not refresh for unchanged results: %q", tt.Texts())
	}
	l.localizedNames.Set(nil)
	tt.Frame()
	if !tt.HasText(app.Name) || tt.HasText("星河工作台") {
		t.Fatalf("missing localization did not restore original name: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside reactive bindings: %v", u)
	}
}
