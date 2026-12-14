package main

import (
	"fmt"
	"math"
	"mygo-demo/locales"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type permissionDetails struct{ title, reason, page string }

func permissionInfo(kind string) permissionDetails {
	switch kind {
	case "input":
		return permissionDetails{locales.Accessibility(), locales.CommandAccessReason(), "Privacy_Accessibility"}
	case "paste":
		return permissionDetails{locales.Accessibility(), locales.PasteAccessReason(), "Privacy_Accessibility"}
	case "files":
		return permissionDetails{locales.FullDiskPermission(), locales.FileAccessReason(), "Privacy_AllFiles"}
	default:
		return permissionDetails{locales.PrivacySecurity(), locales.ManagePermissions(), "Privacy"}
	}
}

type permissionPanel struct {
	window       *mygo.Window
	kind         *ui.Signal[string]
	status       *ui.Signal[string]
	appPath      string
	openSettings func(string) error
	followID     uint64
	check        func(string) string
}

func newPermissionPanel() *permissionPanel {
	exe, _ := os.Executable()
	p := &permissionPanel{kind: ui.NewSignal("input"), status: ui.NewSignal(""), appPath: permissionAppBundle(exe), openSettings: mygo.Shell.OpenExternal}
	p.check = permissionStatus

	return p
}

func permissionAppBundle(exe string) string {
	p := filepath.Clean(exe)
	for p != "." && p != string(filepath.Separator) {
		if strings.HasSuffix(strings.ToLower(p), ".app") {
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				return p
			}
		}
		parent := filepath.Dir(p)
		if parent == p {
			break
		}
		p = parent
	}
	return ""
}
func permissionStatus(kind string) string {
	if runtime.GOOS != "darwin" {
		return locales.NoMacList()
	}
	switch kind {
	case "input":
		if commandPermissionGranted() {
			return locales.CommandGranted()
		}
		return locales.CommandDenied()
	case "paste":
		if platformCanPaste() {
			return locales.PasteGranted()
		}
		return locales.PasteDenied()
	case "files":
		return locales.RetryChat()
	}
	return locales.PermissionOnUse()
}
func (p *permissionPanel) Refresh() { p.status.Set(p.check(p.kind.Peek())) }

// Show is called only after the user chooses a permission. Opening the exact
// system page is the first action; the helper never requests or grants access.
func (p *permissionPanel) Show(kind string) {
	p.kind.Set(kind)
	p.Refresh()
	if runtime.GOOS != "darwin" {
		return
	}
	p.open()
	if p.window == nil {
		p.window = mygo.NewWindow(mygo.WindowOptions{
			Title: locales.PermissionsTitle(), Width: permissionGuideWidth, Height: permissionGuideHeight,
			Hidden: true, Frameless: true, Transparent: true, CornerRadius: 12,
			Panel: true, DisableResize: true, Content: ui.View(p.view),
		})
		p.window.OnClosed(func() { p.followID++; p.window = nil })
		p.window.OnHide(func() { p.followID++ })
		p.window.OnFocus(p.Refresh)
	}
	p.position()
	// Keep System Settings active so the destination list remains obvious.
	p.window.ShowInactive()
	p.followID++
	p.follow(p.window, p.followID)
}
func (p *permissionPanel) hide() {
	p.followID++
	if p.window != nil {
		p.window.Hide()
	}
}
func (p *permissionPanel) Close() {
	p.followID++
	if p.window != nil {
		p.window.Destroy()
		p.window = nil
	}
}
func (p *permissionPanel) open() {
	if runtime.GOOS != "darwin" {
		p.status.Set(locales.MacGuideOnly())
		return
	}
	if err := p.openSettings("x-apple.systempreferences:com.apple.preference.security?" + permissionInfo(p.kind.Peek()).page); err != nil {
		p.status.Set(fmt.Sprintf(locales.OpenSettingsError(), err))
	}
}
func (p *permissionPanel) position() {
	if p.window == nil {
		return
	}
	system, found := platformPermissionWindow()
	var display mygo.Display
	if found {
		display = mygo.Screen.DisplayMatching(system)
	} else {
		display = mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	}
	bounds := permissionGuideBounds(system, display.WorkArea, found)
	if p.window.Bounds() != bounds {
		p.window.SetBounds(bounds)
	}
}
func (p *permissionPanel) follow(window *mygo.Window, id uint64) {
	// System Settings opens asynchronously. Keep following while the helper is
	// visible, including when the user moves its destination to another display.
	time.AfterFunc(500*time.Millisecond, func() {
		if window.IsDestroyed() {
			return
		}
		window.Update(func() {
			if p.followID != id || p.window != window || !window.IsVisible() {
				return
			}
			p.position()
			p.follow(window, id)
		})
	})
}

var permissionArrow = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 20V4m-6 6 6-6 6 6"/></svg>`))

func permissionDragArrow() {
	ui.Box().Label(locales.DragUp()).Style(s.Width(28), s.Height(30), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		y := r.Y + 5
		if !p.ReduceMotion() {
			phase := float64(p.Now().UnixMilli()%1400) / 1400 * 2 * math.Pi
			y -= float32((1 - math.Cos(phase)) * 2)
			p.RepaintAfter(time.Second / 30)
		}
		p.Icon(permissionArrow, ui.Rect{X: r.X + 3, Y: y, W: 22, H: 22}, designAccentInk)
	})
}
func (p *permissionPanel) view() {
	applyDesignTheme()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10), s.Gap(8), s.Radius(12), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Background)).Children(func() {
		if runtime.GOOS != "darwin" {
			ui.Text(locales.NoMacSetup()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		ui.Show(func() bool { return p.appPath != "" }, func() {
			ui.Row().Label(locales.DragApp()).Style(s.Height(60), s.NoShrink(true), s.Padding(12), s.Gap(12), s.Align(s.Center), s.Radius(8), s.Background(designAccentSoft), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.BorderColor(s.Palette.Accent))).DragDataFrom(func() transfer.Data {
				data, _ := transfer.FileData(p.appPath)
				return data
			}, transfer.DragOptions{Operations: transfer.Copy}).Children(func() {
				brandMark(32)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(func() string { return permissionInfo(p.kind.Get()).title + " · GearFlow.app" }).Style(s.FontSize(12), s.FontWeight(600), s.SingleLine(true))
					ui.Text(locales.DragHelp()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
				permissionDragArrow()
			})
		})
		ui.Show(func() bool { return p.appPath == "" }, func() {
			ui.Text(locales.OpenBundle()).Style(s.Height(60), s.FontSize(12), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
		})
		ui.Row().Style(s.Height(24), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(p.status).Style(s.FontSize(10), s.SingleLine(true), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
			iconButton("external", locales.OpenSystemSettings(), p.open).Style(s.Width(24), s.Height(24))
			iconButton("check", locales.Recheck(), p.Refresh).Style(s.Width(24), s.Height(24))
			iconButton("close", locales.CloseGuide(), p.hide).Style(s.Width(24), s.Height(24))
		})
	})
}
