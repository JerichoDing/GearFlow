package main

import (
	"fmt"
	"github.com/egoist/mygo/i18n"
	"log"
	"mygo-demo/locales"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	width    = 680
	height   = 464
	iconSize = 34
)

type launcher struct {
	openAI, openSettings, enableShortcut func()
	shortcutText                         *ui.Signal[string]

	panel          *mygo.Window
	apps           *ui.Signal[[]mygo.InstalledApp]
	localizedNames *ui.Signal[map[string]applicationNameInfo]
	query          *ui.Signal[string]
	loading        *ui.Signal[bool]
	notice         *liveText
	results        *ui.Memo[[]mygo.InstalledApp]
	chosen         *ui.Signal[string]
	list           *ui.ListElement[mygo.InstalledApp, string]
	input          ui.Element
	icons          map[string]*ui.Bitmap
	loadedAt       time.Time
	launch         func(mygo.InstalledApp) error
	hide           func()
	iconOf         func(mygo.InstalledApp) *ui.Bitmap
}

func newLauncher() *launcher {
	l := &launcher{openAI: func() {}, openSettings: func() {}, enableShortcut: func() {}, shortcutText: ui.NewSignal(searchShortcutLabel()), apps: ui.NewSignalFunc[[]mygo.InstalledApp](nil, nil), query: ui.NewSignal(""), loading: ui.NewSignal(false), notice: newLiveText(), chosen: ui.NewSignal(""), icons: map[string]*ui.Bitmap{}, launch: mygo.Shell.LaunchApp}
	l.localizedNames = ui.NewSignalFunc[map[string]applicationNameInfo](nil, nil)
	l.hide = func() {
		if l.panel != nil {
			l.panel.Hide()
		}
	}
	l.iconOf = l.icon
	return l
}

func (l *launcher) view() {
	materialRoot()
	index := ui.NewMemo(func() *appSearchIndex {
		return newLocalizedAppSearchIndex(l.apps.Get(), applicationSearchNames(l.localizedNames.Get()))
	})
	l.results = ui.NewMemoFunc(func() []mygo.InstalledApp { return index.Get().filter(l.query.Get()) }, slices.Equal)
	if rows := l.results.Peek(); len(rows) > 0 && l.chosen.Peek() == "" {
		l.chosen.Set(rows[0].Path)
	}
	ui.WatchFunc(l.results.Get, func(rows, _ []mygo.InstalledApp) {
		if len(rows) > 0 {
			l.chosen.Set(rows[0].Path)
		} else {
			l.chosen.Set("")
		}
		if l.list != nil {
			l.list.ScrollTo(0, s.Start)
		}
	}, slices.Equal)
	ui.Shortcut(0, ui.KeyEscape, func() {
		if l.query.Peek() != "" {
			l.query.Set("")
		} else {
			l.hide()
		}
	})
	ui.Shortcut(0, ui.KeyDown, func() { l.move(1) })
	ui.Shortcut(0, ui.KeyUp, func() { l.move(-1) })
	ui.Shortcut(0, ui.KeyEnter, l.open)
	ui.Shortcut(0, ui.KeyTab, func() { l.openAI() })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Box().Style(s.Padding(16, 16, 10, 16), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Height(54), s.Padding(0, 16), s.Gap(12), s.Align(s.Center), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FocusWithin(s.BorderColor(s.Palette.Accent))).Children(func() {
				brandMark(28)
				l.input = ui.TextInputBase(l.query).Placeholder(locales.SearchPlaceholder()).OnSubmit(l.open).Label(locales.SearchApps()).AutoFocus().Style(s.Grow(1), s.MinWidth(0), s.FontSize(18), s.Height(32), s.PlaceholderColor(s.Palette.TextMuted)).FocusRing(false)
				l.input.OnKey(func(e ui.KeyEvent) bool {
					if e.Key == ui.KeyTab && e.Mods == 0 {
						l.openAI()
						return true
					}
					return false
				})
				ui.Show(func() bool { return l.shortcutText.Get() != "" }, func() {
					ui.Text(l.shortcutText).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Background(designMuted), s.Padding(4, 7), s.Radius(5), s.NoShrink(true))
				})
			})
		})
		ui.Show(func() bool { return l.notice.Get() != "" }, func() {
			ui.Row().Style(s.Padding(4, 20, 8, 20), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				icon("info", 14).Style(s.TextColor(s.Palette.TextMuted))
				ui.Text(l.notice.Get).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				iconButton("shield", locales.ConfigureSearchPermission(), func() { l.enableShortcut() }).Style(s.Width(28), s.Height(28))
			})
		})
		ui.Row().Style(s.Padding(4, 22, 8, 22), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(func() string {
				if l.query.Get() == "" {
					return "GearFlow Search"
				}
				return locales.SearchResults()
			}).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Text(func() string { return fmt.Sprintf("%d", len(l.results.Get())) }).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Background(designMuted), s.Padding(2, 6), s.Radius(4))
		})
		ui.Box().Style(s.Grow(1), s.Height(0)).Children(func() {
			l.list = ui.List(l.results, func(a mygo.InstalledApp) string { return a.Path }, l.row).Select(l.chosen).RowLabel(l.displayName).RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent))).OnActivate(func(mygo.InstalledApp) { l.open() }).Style(s.Grow(1), s.Padding(0, 12, 8, 12), s.Background(s.Transparent))
			ui.Show(func() bool { return len(l.results.Get()) == 0 }, func() {
				ui.Column().Style(s.Position(s.Absolute), s.Top(48), s.Left(24), s.Right(24), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Box().Style(s.Padding(14), s.Radius(14), s.Background(designMuted)).Children(func() { icon("search", 24).Style(s.TextColor(s.Palette.TextMuted)) })
					ui.Text(func() string {
						if l.loading.Get() {
							return locales.LoadingApps()
						}
						return locales.NoApps()
					}).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
					ui.Text(locales.SearchSuggestion()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
		ui.Divider()
		ui.Row().Style(s.Padding(8, 14), s.Gap(6), s.Align(s.Center), s.NoShrink(true), s.Background(designMuted)).Children(func() {
			iconButton("settings", locales.Settings(), func() { l.openSettings() })
			actionButton("sparkles", "GearFlow AI", false, func() { l.openAI() }).Tooltip(locales.ChatShortcut()).Style(s.Height(30), s.FontSize(11), s.Background(s.Transparent), s.BorderColor(s.Transparent))
			keyCap("Tab")
			ui.Box().Style(s.Grow(1))
			keyCap("↑ ↓")
			hint(locales.Select())
			keyCap("↵")
			hint(locales.Open())
			keyCap("esc")
			hint(locales.Close())
		})
	})
}

func (l *launcher) displayName(app mygo.InstalledApp) string {
	info := l.localizedNames.Get()[app.Path]
	if strings.HasPrefix(i18n.Locale(), "zh") {
		return preferredApplicationName(app, info)
	}
	if info.englishName != "" {
		return info.englishName
	}
	return app.Name
}

func (l *launcher) row(app mygo.InstalledApp, r ui.ListRow) {
	// RowLabel also serves keyboard navigation, while the bound element label
	// updates accessibility when only localization changes for an existing row.
	r.Element().Label(func() string { return l.displayName(app) })
	ui.Row().Style(s.Height(56), s.Padding(8, 10), s.Gap(12), s.Align(s.Center), s.Radius(8), s.Width(s.Fill), s.Dynamic(func() s.Attr {
		if r.Selected() {
			return s.Of(s.Background(designAccentSoft), s.TextColor(designAccentInk))
		}
		return s.Of(s.Background(s.Transparent), s.TextColor(s.Palette.Text), s.Hover(s.Background(s.Palette.SurfaceHover)))
	})).Children(func() {
		if b := l.iconOf(app); b != nil {
			ui.Image(b).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
		} else {
			ui.Avatar(app.Name, nil).Style(s.Background(designAccentSoft), s.TextColor(designAccentInk), s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(func() string { return l.displayName(app) }).Style(s.FontSize(14), s.FontWeight(500), s.SingleLine(true))
			ui.Text(func() string {
				if l.displayName(app) != app.Name {
					return app.Name + " · " + where(app)
				}
				return where(app)
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Show(r.Selected, func() { icon("arrow-right", 16).Style(s.TextColor(designAccentInk)) })
	})
}

func (l *launcher) icon(app mygo.InstalledApp) *ui.Bitmap {
	if b, ok := l.icons[app.Path]; ok {
		return b
	}
	var bitmap *ui.Bitmap
	if data, err := mygo.Shell.FileIcon(app.Path, iconSize*2); err == nil {
		bitmap, _ = ui.DecodeBitmap(data)
	}
	l.icons[app.Path] = bitmap
	return bitmap
}
func (l *launcher) move(by int) {
	rows := l.results.Peek()
	if len(rows) == 0 {
		return
	}
	i := slices.IndexFunc(rows, func(a mygo.InstalledApp) bool { return a.Path == l.chosen.Peek() })
	i = max(0, min(i+by, len(rows)-1))
	l.chosen.Set(rows[i].Path)
	l.list.ScrollTo(i, s.Start)
}
func (l *launcher) open() {
	rows := l.results.Peek()
	i := slices.IndexFunc(rows, func(a mygo.InstalledApp) bool { return a.Path == l.chosen.Peek() })
	if i < 0 {
		return
	}
	l.hide()
	if err := l.launch(rows[i]); err != nil {
		log.Printf("launch app: %v", err)
	}
}
func (l *launcher) load() {
	if l.loading.Peek() || time.Since(l.loadedAt) < 30*time.Second {
		return
	}
	l.loading.Set(true)
	go func() {
		apps, err := mygo.Shell.InstalledApps()
		var names map[string]applicationNameInfo
		if err == nil {
			names = applicationNameDetails(apps)
		}
		l.panel.Update(func() {
			l.loading.Set(false)
			if err != nil {
				log.Printf("list apps: %v", err)
				return
			}
			l.localizedNames.Set(names)
			l.apps.Set(apps)
			l.loadedAt = time.Now()
		})
	}()
}
func (l *launcher) show() {
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	l.panel.SetPosition(d.WorkArea.X+(d.WorkArea.Width-width)/2, d.WorkArea.Y+(d.WorkArea.Height-height)/3)
	l.query.Set("")
	l.load()
	l.panel.Show()
	l.input.Focus()
}
