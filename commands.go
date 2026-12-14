package main

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"mygo-demo/locales"
)

type SearchResult struct {
	Key, Kind, ID, Title, Detail, Glyph string
	App                                 mygo.InstalledApp
	Pinned                              bool
}
type SearchProvider func(string) []SearchResult
type Action struct {
	Label string
	Run   func()
}
type appUsage struct {
	Count  int
	Last   int64
	Pinned bool
}
type usageMap map[string]appUsage

func readUsage(path string) (usageMap, error) {
	b, err := readBounded(path, 4<<20)
	m := make(usageMap)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil || json.Unmarshal(b, &m) != nil || m == nil {
		return make(usageMap), messageError(locales.StoreBlocked)
	}
	return m, nil
}

func (l *launcher) connect(a *application) {
	l.app = a
	m, err := readUsage(configPath("usage.json"))
	if err != nil {
		l.usageBlocked = true
		a.protect(configPath("usage.json"), locales.AppStats, func(path string) error { _, err := readUsage(path); return err })
	}
	l.usage.Set(m)
	l.providers = map[string]SearchProvider{
		"clip": func(q string) []SearchResult {
			var rows []SearchResult
			for _, e := range a.clips.entries.Get() {
				if matchesClip(e, q) {
					rows = append(rows, SearchResult{Key: "clip:" + e.ID, Kind: "clip", ID: e.ID, Title: e.displayTitle(), Detail: e.kindLabel() + " · " + e.sourceLabel(), Glyph: kindIcon(e.Kind), Pinned: e.Favorite})
				}
			}
			return rows
		},
		"chat": func(q string) []SearchResult {
			var rows []SearchResult
			for _, v := range a.ai.sessions.Get() {
				if ok, detail := chatMatch(v, q); ok {
					rows = append(rows, SearchResult{Key: "chat:" + v.ID, Kind: "chat", ID: v.ID, Title: displayedChatTitle(v), Detail: detail, Glyph: "chat", Pinned: v.Pinned})
				}
			}
			return rows
		},
	}
}
func chatMatch(v ChatSession, q string) (bool, string) {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || strings.Contains(strings.ToLower(displayedChatTitle(v)), q) {
		return true, locales.ChatHistory()
	}
	for _, m := range v.Messages {
		if m.Role != "assistant" && m.Role != "user" {
			continue
		}
		if strings.Contains(strings.ToLower(m.Content), q) {
			return true, shortText(m.Content, 100)
		}
	}
	return false, ""
}
func matchesClip(e clipEntry, q string) bool {
	if q == "" {
		return true
	}
	for _, part := range []string{e.Title, e.Source, e.Kind, e.kindLabel(), e.sourceLabel(), e.Text} {
		if strings.Contains(strings.ToLower(part), q) {
			return true
		}
	}
	return false
}
func (l *launcher) record(path string, pin bool) {
	if l.app == nil || l.usageBlocked {
		return
	}
	m := l.usage.Peek()
	u := m[path]
	if pin {
		u.Pinned = !u.Pinned
	} else {
		u.Count++
		u.Last = time.Now().Unix()
	}
	m[path] = u
	l.usage.Set(m)
	b, err := json.Marshal(m)
	if err != nil || persist(configPath("usage.json"), b) != nil {
		incident("usage_save")
		l.problem.Show(locales.SaveBlocked)
	}
}
func scopeOf(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	prefix, rest, _ := strings.Cut(raw, " ")
	switch strings.ToLower(prefix) {
	case "/clip", "/chat":
		return strings.ToLower(prefix[1:]), strings.TrimSpace(rest)
	}
	return "", raw
}
func (l *launcher) setScope(id string) {
	_, q := scopeOf(l.query.Peek())
	if strings.HasPrefix(q, "/") {
		q = ""
	}
	if id != "" {
		q = "/" + id + " " + q
	}
	l.query.Set(q)
	l.input.Focus()
}
func (l *launcher) find(index *appSearchIndex) []SearchResult {
	scope, q := scopeOf(l.query.Get())
	q = strings.ToLower(q)
	if provider := l.providers[scope]; provider != nil {
		return provider(q)
	}
	stats := l.usage.Get()
	var rows []SearchResult
	if !strings.HasPrefix(q, "/") {
		apps := index.filter(q)
		if q == "" {
			slices.SortStableFunc(apps, func(a, b mygo.InstalledApp) int {
				x, y := stats[a.Path], stats[b.Path]
				if x.Pinned != y.Pinned {
					if x.Pinned {
						return -1
					}
					return 1
				}
				// Keep a recently launched app ahead of equally pinned stale results.
				if x.Last != y.Last && (x.Last == 0 || y.Last == 0 || x.Last/86400 != y.Last/86400) {
					if x.Last > y.Last {
						return -1
					}
					return 1
				}
				if x.Count != y.Count {
					if x.Count > y.Count {
						return -1
					}
					return 1
				}
				if x.Last > y.Last {
					return -1
				}
				if x.Last < y.Last {
					return 1
				}
				return 0
			})
		}
		for _, a := range apps {
			title := l.displayName(a)
			detail := where(a)
			if title != a.Name {
				detail = a.Name + " · " + detail
			}
			rows = append(rows, SearchResult{Key: a.Path, Kind: "app", App: a, Title: title, Detail: detail, Pinned: stats[a.Path].Pinned})
		}
	}
	if l.app == nil {
		return rows
	}
	var cmds []SearchResult
	for _, c := range []struct{ id, name, glyph string }{
		{"clip", locales.ClipHistory(), "clipboard"}, {"chat", locales.ChatHistory(), "chat"}, {"settings", locales.Settings(), "settings"},
		{"ai", locales.TrayAI(), "sparkles"}, {"drawer", locales.OpenDrawer(), "clipboard"}, {"shortcuts", locales.GlobalShortcuts(), "keyboard"}, {"refresh", locales.RefreshApps(), "search"},
	} {
		if q == "" || strings.Contains("/"+c.id, q) || strings.Contains(strings.ToLower(c.name), q) {
			if q != "" && strings.EqualFold(q, c.name) && (len(rows) == 0 || !strings.EqualFold(rows[0].Title, q)) {
				rows = slices.Insert(rows, 0, SearchResult{Key: "cmd:" + c.id, ID: c.id, Kind: "command", Title: c.name, Detail: "/" + c.id, Glyph: c.glyph})
				continue
			}
			cmds = append(cmds, SearchResult{Key: "cmd:" + c.id, ID: c.id, Kind: "command", Title: c.name, Detail: "/" + c.id, Glyph: c.glyph})
		}
	}
	if q == "" {
		return slices.Insert(rows, min(4, len(rows)), cmds...)
	}
	return append(rows, cmds...)
}

func (l *launcher) execute(r SearchResult) {
	l.problem.Set("")
	switch r.Kind {
	case "app":
		if err := l.launch(r.App); err != nil {
			incident("launch")
			l.problem.Show(locales.OpenFailed)
			return
		}
		l.hide()
		l.record(r.App.Path, false)
	case "command":
		switch r.ID {
		case "clip", "chat":
			l.setScope(r.ID)
		case "ai":
			l.openAI()
		case "settings":
			l.openSettings()
		case "shortcuts":
			l.openSettings()
			l.app.preferences.tab.Set("shortcuts")
		case "drawer":
			l.app.toggleClipboard()
		case "refresh":
			l.loadedAt = time.Time{}
			l.query.Set("")
			l.load()
		}
	case "clip":
		l.useClip(r.ID, false, false)
	case "chat":
		if _, ok := l.app.ai.store.Get(r.ID); !ok {
			l.problem.Show(locales.EntryMissingNow)
			return
		}
		if l.app.ai.current != r.ID {
			l.app.ai.selectSession(r.ID)
		}
		l.openAI()
	}
}

func (l *launcher) useClip(id string, copyOnly, plain bool) {
	p := l.app.clips
	e, ok := p.entry(id)
	if !ok {
		l.problem.Show(locales.EntryMissingNow)
		return
	}
	if !p.deliver(e, copyOnly, plain, &l.target, l.hide) {
		l.problem.Show(locales.CopyFailed)
		return
	}
	if copyOnly {
		l.hide()
	}
}
func (l *launcher) actions(m *ui.Menu) {
	r, ok := l.selected()
	scope, q := scopeOf(l.query.Peek())
	if scope == "" && q != "" && !strings.HasPrefix(q, "/") && l.app != nil {
		draftActions(m, q, l.app.addDraft)
	}
	if !ok {
		return
	}
	label := locales.Open()
	if r.Kind == "clip" {
		label = locales.Paste()
	}
	actions := []Action{{label, func() { l.execute(r) }}}
	pin := locales.PinItem()
	if r.Pinned {
		pin = locales.UnpinItem()
	}
	switch r.Kind {
	case "app":
		actions = append(actions, Action{pin, func() { l.record(r.Key, true) }}, Action{locales.CopyPath(), func() {
			if mygo.Clipboard.Write(transfer.TextData(r.Key)) != nil {
				l.problem.Show(locales.CopyFailed)
				return
			}
			l.hide()
		}})
	case "clip":
		if e, found := l.app.clips.entry(r.ID); found {
			actions = append(actions, Action{locales.Copy(), func() { l.useClip(r.ID, true, false) }})
			if e.Text != "" {
				actions = append(actions, Action{locales.PastePlain(), func() { l.useClip(r.ID, false, true) }})
				draftActions(m, e.Text, l.app.addDraft)
			}
			favorite := locales.Favorites()
			if e.Favorite {
				favorite = locales.Unfavorite()
			}
			actions = append(actions, Action{favorite, func() { l.app.clips.toggleFavorite(r.ID) }})
		}
	case "chat":
		actions = append(actions, Action{pin, func() { l.app.ai.pin(r.ID) }})
	}
	for _, a := range actions {
		m.Item(a.Label).OnClick(a.Run)
	}
}
func draftActions(m *ui.Menu, text string, add func(string)) {
	for _, label := range []string{locales.UseDraft(), locales.TranslateText(), locales.SummarizeText(), locales.PolishText(), locales.ExplainCode()} {
		m.Item(label).OnClick(func() {
			prompt := text
			if label != locales.UseDraft() {
				prompt = label + "\n\n" + text
			}
			add(prompt)
		})
	}
}
