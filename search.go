package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-demo/locales"
)

const (
	width    = 680
	height   = 524
	iconSize = 28
)

type launcher struct {
	app                   *application
	target                nativeTarget
	usage                 *ui.Signal[usageMap]
	usageBlocked          bool
	providers             map[string]SearchProvider
	problem, bindingError *liveText
	menu                  *ui.Signal[bool]
	area                  mygo.Rectangle

	openAI, openSettings, enableShortcut func()
	shortcutText                         *ui.Signal[string]

	panel          *mygo.Window
	apps           *ui.Signal[[]mygo.InstalledApp]
	scanned        *ui.Signal[*appSearchIndex]
	localizedNames *ui.Signal[map[string]applicationNameInfo]
	query          *ui.Signal[string]
	loading        *ui.Signal[bool]
	notice         *liveText
	results        *ui.Memo[[]SearchResult]
	chosen         *ui.Signal[string]
	list           *ui.ListElement[SearchResult, string]
	input          ui.Element
	icons          map[string]*ui.Bitmap
	loadedAt       time.Time
	launch         func(mygo.InstalledApp) error
	hide           func()
	iconOf         func(mygo.InstalledApp) *ui.Bitmap
}

func newLauncher() *launcher {
	l := &launcher{openAI: func() {}, openSettings: func() {}, enableShortcut: func() {}, shortcutText: ui.NewSignal(searchShortcutLabel()), apps: ui.NewSignalFunc[[]mygo.InstalledApp](nil, nil), query: ui.NewSignal(""), loading: ui.NewSignal(false), notice: newLiveText(), chosen: ui.NewSignal(""), icons: map[string]*ui.Bitmap{}, launch: mygo.Shell.LaunchApp}
	l.problem = newLiveText()
	l.bindingError = newLiveText()
	l.menu = ui.NewSignal(false)
	l.scanned = ui.NewSignal[*appSearchIndex](nil)
	l.usage = ui.NewSignalFunc(usageMap{}, func(a, b usageMap) bool { return false })
	l.localizedNames = ui.NewSignalFunc[map[string]applicationNameInfo](nil, nil)
	l.hide = func() {
		releasePasteTarget(l.target)
		l.target = nativeTarget{}
		l.menu.Set(false)

		if l.panel != nil {
			l.panel.Hide()
			l.query.Set("")
		}
	}
	l.iconOf = l.icon
	return l
}

func (l *launcher) view() {
	materialRoot()
	index := ui.NewMemo(func() *appSearchIndex {
		if ready := l.scanned.Get(); ready != nil {
			return ready
		}
		return newLocalizedAppSearchIndex(l.apps.Get(), applicationSearchNames(l.localizedNames.Get()))
	})
	l.results = ui.NewMemoFunc(func() []SearchResult { return l.find(index.Get()) }, slices.Equal)
	type resultState struct {
		query string
		rows  []SearchResult
	}
	ui.WatchFunc(func() resultState { return resultState{l.query.Get(), l.results.Get()} }, func(now, old resultState) {
		if now.query != old.query {
			l.problem.Set("")
			l.menu.Set(false)
		}
		i := slices.IndexFunc(now.rows, func(r SearchResult) bool { return r.Key == l.chosen.Peek() })
		if now.query != old.query || i < 0 {
			i = 0
		}
		if len(now.rows) > 0 {
			l.chosen.Set(now.rows[i].Key)
		} else {
			l.chosen.Set("")
		}
		if l.list != nil && len(now.rows) > 0 {
			l.list.ScrollTo(i, s.Start)
		}
		l.resize(len(now.rows))
	}, func(a, b resultState) bool { return a.query == b.query && slices.Equal(a.rows, b.rows) })
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { l.menu.Set(!l.menu.Peek()) })
	ui.Shortcut(0, ui.KeyEscape, func() {
		if l.menu.Peek() {
			l.menu.Set(false)
			return
		}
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
				icon("search", 21).Style(s.TextColor(designAccentInk))
				l.input = ui.TextInputBase(l.query).Placeholder(locales.CommandPrompt()).OnSubmit(l.open).Label(locales.SearchApps()).AutoFocus().Style(s.Grow(1), s.MinWidth(0), s.FontSize(18), s.Height(32), s.PlaceholderColor(s.Palette.TextMuted)).FocusRing(false)
				l.input.OnKey(func(e ui.KeyEvent) bool {
					if e.Key == ui.KeyTab && e.Mods == 0 {
						l.openAI()
						return true
					}
					return false
				})
				ui.ButtonBase().Label(locales.ScopeLabel).Tooltip(locales.HistoryHint).Style(s.Padding(6, 8), s.Gap(6), s.Radius(6), s.Background(designMuted)).PopoverMenuButton(func(m *ui.Menu) {
					scope, _ := scopeOf(l.query.Peek())
					for _, item := range []struct{ id, label string }{{"", locales.ScopeApps()}, {"clip", locales.ClipHistory()}, {"chat", locales.ChatHistory()}} {
						m.Item(item.label).Radio(scope == item.id).OnClick(func() { l.setScope(item.id) })
					}
				}).Children(func() { ui.Text(l.scopeLabel).Style(mutedText()); icon("chevron-down", 12) })
			})
		})
		for _, msg := range []*liveText{l.problem, l.bindingError} {
			ui.Show(func() bool { return msg.Get() != "" }, func() {
				ui.Row().Style(s.Padding(4, 20), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(msg.Get).Style(mutedText(), s.TextColor(s.Palette.Danger), s.Grow(1))
					iconButton("settings", locales.Settings(), func() {
						l.openSettings()
						if l.app != nil {
							if msg == l.bindingError {
								l.app.preferences.tab.Set("shortcuts")
							} else {
								l.app.preferences.tab.Set("permissions")
							}
						}
					})
				})
			})
		}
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
					if l.loading.Get() {
						return locales.LoadingApps()
					}
					return locales.Center()
				}
				return locales.SearchResults()
			}).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Show(func() bool { return l.shortcutText.Get() != "" }, func() {
				ui.Text(l.shortcutText).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MarginRight(8))
			})
			ui.Text(func() string { return fmt.Sprintf("%d", len(l.results.Get())) }).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Background(designMuted), s.Padding(2, 6), s.Radius(4))
		})
		ui.Box().Style(s.Grow(1), s.Height(0)).Children(func() {
			l.list = ui.List(l.results, func(r SearchResult) string { return r.Key }, l.row).Select(l.chosen).RowLabel(func(r SearchResult) string { return r.Title }).RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent))).OnActivate(l.execute).Style(s.Grow(1), s.Padding(0, 12, 8, 12), s.Background(s.Transparent))
			ui.Show(func() bool { return len(l.results.Get()) == 0 }, func() {
				ui.Column().Style(s.Position(s.Absolute), s.Top(48), s.Left(24), s.Right(24), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Box().Style(s.Padding(14), s.Radius(14), s.Background(designMuted)).Children(func() { icon("search", 24).Style(s.TextColor(s.Palette.TextMuted)) })
					ui.Text(func() string {
						if l.loading.Get() {
							return locales.LoadingApps()
						}
						if l.app != nil {
							return locales.NoMatches()
						}
						return locales.NoApps()
					}).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
					ui.Text(func() string {
						scope, _ := scopeOf(l.query.Get())
						if scope == "clip" {
							return locales.FilterClipboard()
						}
						if scope == "chat" {
							return locales.ChatSearch()
						}
						return locales.HistoryHint()
					}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
		ui.Divider()
		ui.Row().Style(s.Padding(8, 14), s.Gap(6), s.Align(s.Center), s.NoShrink(true), s.Background(designMuted)).Children(func() {
			iconButton("settings", locales.Settings(), func() { l.openSettings() })
			actionButton("sparkles", "GearFlow AI", false, func() { l.openAI() }).Tooltip(locales.ChatShortcut()).Style(s.Height(30), s.FontSize(11), s.Background(s.Transparent), s.BorderColor(s.Transparent))
			keyCap("Tab")
			ui.Box().Style(s.Grow(1))
			ui.ButtonBase().Label(locales.Actions).Style(s.Height(32), s.Padding(0, 8), s.Gap(8), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover))).PopoverMenuButton(l.actions, ui.PopoverMenuButtonOptions{Open: l.menu, Placement: ui.Placement{Side: ui.SideTop, Align: s.End}}).Children(func() {
				ui.Text(locales.Actions).Style(mutedText())
				keyCap(shortcutDisplay("CmdOrCtrl+K"))
			})
			keyCap("↵")
			ui.Text(func() string {
				if strings.HasPrefix(l.chosen.Get(), "clip:") {
					return locales.Paste()
				}
				return locales.Open()
			}).Style(mutedText())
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

func (l *launcher) scopeLabel() string {
	scope, _ := scopeOf(l.query.Get())
	switch scope {
	case "chat":
		return locales.ChatHistory()
	case "clip":
		return locales.ClipHistory()
	}
	return locales.ScopeApps()
}
func matchSpans(title, q string) []ui.Span {
	if q != "" {
		lower := strings.ToLower(title)
		if i := strings.Index(lower, q); i >= 0 {
			r := []rune(title)
			start := utf8.RuneCountInString(lower[:i])
			end := start + utf8.RuneCountInString(q)
			return []ui.Span{{Text: string(r[:start])}, {Text: string(r[start:end]), Style: s.Of(s.TextColor(designAccentInk), s.FontWeight(700), s.Underline(true))}, {Text: string(r[end:])}}
		}
	}
	return []ui.Span{{Text: title}}
}
func (l *launcher) row(item SearchResult, r ui.ListRow) {
	title := func() string {
		if item.Kind == "app" {
			return l.displayName(item.App)
		}
		return item.Title
	}
	r.Element().Label(title)
	ui.Row().Style(s.Height(46), s.Padding(4, 12), s.Gap(12), s.Align(s.Center), s.Radius(8), s.Width(s.Fill), s.Dynamic(func() s.Attr {
		if r.Selected() {
			return s.Of(s.Background(designAccentSoft), s.TextColor(designAccentInk))
		}
		return s.Of(s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)))
	})).Children(func() {
		if item.Kind == "app" {
			if b := l.iconOf(item.App); b != nil {
				ui.Image(b).Style(s.Width(iconSize), s.Height(iconSize))
			} else {
				ui.Avatar(item.Title, nil).Style(s.Width(iconSize), s.Height(iconSize), s.Background(designMuted), s.TextColor(designAccentInk))
			}
		} else {
			icon(item.Glyph, 20).Style(s.Margin(0, 4), s.TextColor(designAccentInk))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Spans(func() []ui.Span { _, q := scopeOf(l.query.Get()); return matchSpans(title(), strings.ToLower(q)) }).Style(s.FontSize(14), s.FontWeight(500), s.SingleLine(true))
			ui.Spans(func() []ui.Span { _, q := scopeOf(l.query.Get()); return matchSpans(item.Detail, strings.ToLower(q)) }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		if item.Pinned {
			icon("star", 14).Style(s.TextColor(designAccentInk))
		}
		ui.Show(r.Selected, func() { icon("arrow-right", 16) })
	})
}
func (l *launcher) resize(count int) {
	if l.panel == nil || l.area.Width == 0 {
		return
	}
	a := l.area
	w, h := min(width, a.Width), min(156+46*max(4, min(8, count)), a.Height)
	bounds := mygo.Rectangle{X: a.X + (a.Width-w)/2, Y: a.Y + max(0, (a.Height-height)/3), Width: w, Height: h}
	if l.panel.Bounds() != bounds {
		l.panel.SetBounds(bounds)
	}
}
func (l *launcher) icon(app mygo.InstalledApp) *ui.Bitmap {
	if b, ok := l.icons[app.Path]; ok {
		return b
	}
	var bitmap *ui.Bitmap
	if data, err := mygo.Shell.FileIcon(app.Path, iconSize*2); err == nil {
		bitmap, _ = ui.DecodeBitmap(data)
	}
	if len(l.icons) >= 256 {
		clear(l.icons)
	}
	l.icons[app.Path] = bitmap
	return bitmap
}
func (l *launcher) move(by int) {
	rows := l.results.Peek()
	if len(rows) == 0 {
		return
	}
	i := slices.IndexFunc(rows, func(a SearchResult) bool { return a.Key == l.chosen.Peek() })
	i = max(0, min(i+by, len(rows)-1))
	l.chosen.Set(rows[i].Key)
	l.list.ScrollTo(i, s.Start)
}
func (l *launcher) selected() (SearchResult, bool) {
	for _, r := range l.results.Peek() {
		if r.Key == l.chosen.Peek() {
			return r, true
		}
	}
	return SearchResult{}, false
}
func (l *launcher) open() {
	if r, ok := l.selected(); ok {
		l.execute(r)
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
		var index *appSearchIndex
		if err == nil {
			names = applicationNameDetails(apps)
			index = newLocalizedAppSearchIndex(apps, applicationSearchNames(names))
		}
		l.panel.Update(func() {
			l.loading.Set(false)
			if err != nil {
				incident("app_scan")
				l.problem.Show(locales.ScanFailed)
				return
			}
			l.scanned.Set(index)
			l.localizedNames.Set(names)
			l.loadedAt = time.Now()
		})
	}()
}
func (l *launcher) show() {
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	l.area = d.WorkArea
	l.resize(8)
	l.query.Set("")
	if l.results != nil {
		if rows := l.results.Peek(); len(rows) > 0 {
			l.chosen.Set(rows[0].Key)
			l.list.ScrollTo(0, s.Start)
		}
	}
	l.load()
	l.panel.Show()
	if l.results != nil {
		l.resize(len(l.results.Peek()))
	}
	l.input.Focus()
}
