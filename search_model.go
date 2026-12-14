package main

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
)

func where(app mygo.InstalledApp) string {
	switch runtime.GOOS {
	case "darwin":
		dir := filepath.Dir(app.Path)
		if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(dir, home) {
			return "~" + dir[len(home):]
		}
		for _, system := range []string{"/System/Applications", "/System/Library/CoreServices/Applications", "/System/Library/CoreServices"} {
			if rest, ok := strings.CutPrefix(dir, system); ok {
				return "System" + rest
			}
		}
		return strings.TrimPrefix(dir, "/")
	case "windows":
		if i := strings.LastIndex(app.ID, `\`); i >= 0 {
			return app.ID[i+1:]
		}
		return "App"
	}
	return strings.TrimSuffix(app.ID, ".desktop")
}

type appSearchTerm struct {
	text     string
	priority int
}

type indexedApp struct {
	app       mygo.InstalledApp
	terms     []appSearchTerm
	phonetics []pinyinPattern
}

type appSearchIndex struct{ apps []indexedApp }

// Build once per application scan, not on every keystroke. Keep the original
// InstalledApp intact so display names, icons and launch targets never change.
func newAppSearchIndex(apps []mygo.InstalledApp) *appSearchIndex {
	return newLocalizedAppSearchIndex(apps, nil)
}

func newLocalizedAppSearchIndex(apps []mygo.InstalledApp, names map[string][]string) *appSearchIndex {
	index := &appSearchIndex{}
	for _, app := range apps {
		entry := indexedApp{app: app}
		seen := make(map[string]bool)
		add := func(text string, priority int) {
			text = strings.ToLower(strings.TrimSpace(text))
			if text == "" || seen[text] {
				return
			}
			seen[text] = true
			entry.terms = append(entry.terms, appSearchTerm{text: text, priority: priority})
			if full, initials, ok := newPinyinPatterns(text); ok {
				entry.phonetics = append(entry.phonetics, full, initials)
			}
		}
		add(app.Name, 0)
		for _, name := range names[app.Path] {
			add(name, 1)
		}
		for _, alias := range chineseAliases(app) {
			add(alias, 1)
		}
		add(app.ID, 2)
		add(appPathName(app.Path), 2)
		index.apps = append(index.apps, entry)
	}
	return index
}

// Exact names lead prefixes, word starts, substrings and abbreviations.
// At the same match quality, a display name leads aliases and pinyin.
func (index *appSearchIndex) filter(query string) []mygo.InstalledApp {
	q := strings.ToLower(strings.TrimSpace(query))
	phoneticQuery := compactPinyin(q)
	type ranked struct {
		app  mygo.InstalledApp
		rank int
	}
	var found []ranked
	for _, entry := range index.apps {
		best := -1
		for _, term := range entry.terms {
			if r := rank(term.text, q); r >= 0 {
				r = r*4 + term.priority
				if best < 0 || r < best {
					best = r
				}
			}
		}
		if phoneticQuery != "" && (best < 0 || best > 3) {
			for _, pattern := range entry.phonetics {
				if r := pattern.rank(phoneticQuery); r >= 0 {
					r = r*4 + 3
					if best < 0 || r < best {
						best = r
					}
				}
			}
		}
		if q == "" {
			best = 0
		}
		if best >= 0 {
			found = append(found, ranked{entry.app, best})
		}
	}
	slices.SortStableFunc(found, func(a, b ranked) int { return cmp.Compare(a.rank, b.rank) })
	var results []mygo.InstalledApp
	for _, f := range found {
		results = append(results, f.app)
	}
	return results
}

func filter(apps []mygo.InstalledApp, query string) []mygo.InstalledApp {
	return newAppSearchIndex(apps).filter(query)
}

func appPathName(path string) string {
	name := filepath.Base(strings.ReplaceAll(path, `\`, "/"))
	switch strings.ToLower(filepath.Ext(name)) {
	case ".app", ".lnk", ".exe", ".desktop":
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	return name
}

var appAliases = map[string][]string{
	"com.electron.lark": {"飞书", "Feishu", "Lark"},
	"feishu":            {"飞书", "Lark"}, "lark": {"飞书", "Feishu"}, "飞书": {"Feishu", "Lark"},
	"com.apple.photos": {"照片", "Photo"}, "photos": {"照片", "Photo"}, "photo": {"照片", "Photos"},
	"com.apple.safari": {"浏览器", "Safari"}, "safari": {"浏览器"},
	"com.apple.mail": {"邮件", "Mail"}, "mail": {"邮件"},
	"com.apple.calendar": {"日历", "Calendar"}, "calendar": {"日历"},
	"com.apple.notes": {"备忘录", "Notes"}, "notes": {"备忘录"},
	"com.apple.music": {"音乐", "Music"}, "music": {"音乐"},
	"com.apple.finder": {"访达", "Finder"}, "finder": {"访达"},
	"com.apple.preview": {"预览", "Preview"}, "preview": {"预览"},
	"com.apple.calculator": {"计算器", "Calculator"}, "calculator": {"计算器"},
	"com.apple.systempreferences": {"系统设置", "System Settings"}, "system settings": {"系统设置", "System Preferences"},
	"com.apple.messages": {"信息", "Messages"}, "messages": {"信息"},
	"com.apple.facetime": {"视频通话", "FaceTime"}, "facetime": {"视频通话"},
	"com.apple.terminal": {"终端", "Terminal"}, "terminal": {"终端"},
	"com.apple.textedit": {"文本编辑", "TextEdit"}, "textedit": {"文本编辑"},
	"com.apple.reminders": {"提醒事项", "Reminders"}, "reminders": {"提醒事项"},
	"com.apple.addressbook": {"通讯录", "Contacts"}, "contacts": {"通讯录"},
	"com.apple.activitymonitor": {"活动监视器", "Activity Monitor"}, "activity monitor": {"活动监视器"},
	"com.apple.diskutility": {"磁盘工具", "Disk Utility"}, "disk utility": {"磁盘工具"},
	"wireless diagnostics": {"无线诊断"},
	"wps office":           {"金山办公", "WPS"},
	"xiaomi home":          {"米家", "小米家"},
	"xiaohongshu":          {"小红书", "RED"},
	"netease mail master":  {"网易邮箱大师"},
	"xunlei":               {"迅雷", "Thunder"},
}

func chineseAliases(app mygo.InstalledApp) []string {
	keys := []string{strings.ToLower(app.Name), strings.ToLower(app.ID), strings.ToLower(appPathName(app.Path))}
	var result []string
	seen := map[string]bool{}
	for _, key := range keys {
		for _, alias := range appAliases[key] {
			if !seen[alias] {
				seen[alias] = true
				result = append(result, alias)
			}
		}
	}
	return result
}

func rank(name, q string) int {
	switch {
	case q == "" || name == q:
		return 0
	case strings.HasPrefix(name, q):
		return 1
	case strings.Contains(name, " "+q) || strings.Contains(name, "-"+q):
		return 2
	case strings.Contains(name, q):
		return 3
	}
	rest := name
	for _, r := range q {
		i := strings.IndexRune(rest, r)
		if i < 0 {
			return -1
		}
		rest = rest[i+len(string(r)):]
	}
	return 4
}
