package main

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestPermissionAppBundle(t *testing.T) {
	bundle := filepath.Join(t.TempDir(), "GearFlow.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "GearFlow")
	if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	if got := permissionAppBundle(exe); got != bundle {
		t.Fatalf("got %q", got)
	}
	if got := permissionAppBundle(filepath.Join(t.TempDir(), "gearsys")); got != "" {
		t.Fatalf("development executable must not be dragged as app: %q", got)
	}
}
func TestPermissionPromptOnDemandAndDragBundle(t *testing.T) {
	p := newPermissionPanel()
	bundle := filepath.Join(t.TempDir(), "GearFlow.app")
	if err := os.Mkdir(bundle, 0700); err != nil {
		t.Fatal(err)
	}
	p.appPath = bundle
	opened := ""
	p.check = func(string) string { return "尚未授权" }
	p.openSettings = func(url string) error { opened = url; return nil }
	p.Refresh()
	tt := ui.NewTester(p.view, permissionGuideWidth, permissionGuideHeight)
	defer tt.Close()
	if opened != "" {
		t.Fatal("creating or refreshing permission view must not open system settings")
	}
	if runtime.GOOS != "darwin" {
		if _, ok := tt.Find("拖动 GearFlow 到权限列表"); ok {
			t.Fatal("macOS permission drag must not appear on another platform")
		}
		return
	}
	bounds, ok := tt.Find("拖动 GearFlow 到权限列表")
	if !ok {
		t.Fatal("no app drag source")
	}
	pos := bounds.Center()
	tt.Press(pos, 0)
	tt.MoveTo(ui.Point{X: pos.X + 20, Y: pos.Y})
	drag := tt.DataDrag()
	if drag == nil {
		t.Fatal("app card did not start system data drag")
	}
	paths, err := drag.Data.Files()
	if err != nil || len(paths) != 1 || paths[0] != bundle {
		t.Fatalf("drag should contain app bundle: %v %v", paths, err)
	}
	if drag.Options.Operations != transfer.Copy {
		t.Fatal("permission drag must not move/delete app")
	}
	tt.FinishDataDrag(transfer.Result{Canceled: true})

	if err := tt.Click("打开系统设置"); err != nil {
		t.Fatal(err)
	}
	if opened != "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility" {
		t.Fatalf("wrong permission page %q", opened)
	}
	beforeHide := p.followID
	if err := tt.Click("关闭权限引导"); err != nil {
		t.Fatal(err)
	}
	if p.followID == beforeHide {
		t.Fatal("closing the helper must stop following the system window")
	}

}

func TestPermissionPagesAndOpenFailure(t *testing.T) {
	p := newPermissionPanel()
	opened := ""
	p.openSettings = func(url string) error { opened = url; return nil }
	for _, tt := range []struct{ kind, page string }{
		{"input", "Privacy_Accessibility"}, {"paste", "Privacy_Accessibility"},
		{"files", "Privacy_AllFiles"}, {"unknown", "Privacy"},
	} {
		p.kind.Set(tt.kind)
		p.open()
		if runtime.GOOS == "darwin" {
			want := "x-apple.systempreferences:com.apple.preference.security?" + tt.page
			if opened != want {
				t.Fatalf("%s opened %q, want %q", tt.kind, opened, want)
			}
		} else if opened != "" {
			t.Fatal("unsupported platform must not open macOS system settings")
		}
	}
	if runtime.GOOS == "darwin" {
		p.openSettings = func(string) error { return errors.New("test unavailable") }
		p.open()
		if !strings.Contains(p.status.Peek(), "无法打开系统设置") {
			t.Fatal("failure to open destination must be visible")
		}
	}
}

func TestPermissionGuideFollowsSystemWindowWithinWorkArea(t *testing.T) {
	for _, tt := range []struct {
		name   string
		system mygo.Rectangle
		work   mygo.Rectangle
		found  bool
		want   mygo.Rectangle
	}{
		{"below", mygo.Rectangle{X: 300, Y: 50, Width: 700, Height: 650}, mygo.Rectangle{Width: 1440, Height: 1000}, true, mygo.Rectangle{X: 440, Y: 710, Width: 420, Height: 112}},
		{"actual compact fit", mygo.Rectangle{X: 369, Y: 171, Width: 715, Height: 625}, mygo.Rectangle{Y: 24, Width: 1440, Height: 894}, true, mygo.Rectangle{X: 516, Y: 806, Width: 420, Height: 112}},
		{"bottom fallback", mygo.Rectangle{X: 300, Y: 100, Width: 700, Height: 700}, mygo.Rectangle{Y: 24, Width: 1440, Height: 816}, true, mygo.Rectangle{X: 440, Y: 728, Width: 420, Height: 112}},
		{"short display", mygo.Rectangle{X: 300, Y: 50, Width: 700, Height: 650}, mygo.Rectangle{Y: 24, Width: 1440, Height: 816}, true, mygo.Rectangle{X: 440, Y: 710, Width: 420, Height: 112}},
		{"left display", mygo.Rectangle{X: -1440, Y: 24, Width: 700, Height: 600}, mygo.Rectangle{X: -1440, Y: 24, Width: 1440, Height: 900}, true, mygo.Rectangle{X: -1300, Y: 634, Width: 420, Height: 112}},
		{"partially offscreen", mygo.Rectangle{X: 1300, Y: 40, Width: 700, Height: 600}, mygo.Rectangle{Width: 1440, Height: 900}, true, mygo.Rectangle{X: 1012, Y: 650, Width: 420, Height: 112}},
		{"system launching", mygo.Rectangle{}, mygo.Rectangle{X: 1440, Y: 24, Width: 1920, Height: 1000}, false, mygo.Rectangle{X: 2190, Y: 904, Width: 420, Height: 112}},
		{"small work area", mygo.Rectangle{}, mygo.Rectangle{Width: 320, Height: 160}, false, mygo.Rectangle{X: 8, Y: 40, Width: 304, Height: 112}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := permissionGuideBounds(tt.system, tt.work, tt.found)
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
			if got.X < tt.work.X || got.Y < tt.work.Y || got.X+got.Width > tt.work.X+tt.work.Width || got.Y+got.Height > tt.work.Y+tt.work.Height {
				t.Fatalf("helper escaped display: %+v within %+v", got, tt.work)
			}
		})
	}
}

func TestPermissionPreviews(t *testing.T) {
	dir := os.Getenv("GEARSYS_PREVIEW_DIR")
	if dir == "" {
		t.Skip("set GEARSYS_PREVIEW_DIR to export permission previews")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		p := newPermissionPanel()
		p.appPath = "/Applications/GearFlow.app"
		p.check = func(string) string { return "尚未授权 · 请将 GearFlow 加入列表并开启开关" }
		p.Refresh()
		tt := ui.NewTesterWith(p.view, permissionGuideWidth, permissionGuideHeight, ui.TesterOptions{Dark: dark})
		name := "permission-light.png"
		if dark {
			name = "permission-dark.png"
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		f.Close()
		tt.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
