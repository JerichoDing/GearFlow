package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

const (
	applicationNameFileLimit = 2 << 20
	applicationLocaleLimit   = 128
	applicationNameLimit     = 256
)

var applicationNamesFoundation struct {
	once  sync.Once
	ready bool
}

func loadApplicationNamesFoundation() bool {
	applicationNamesFoundation.once.Do(func() {
		_, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		applicationNamesFoundation.ready = err == nil
	})
	return applicationNamesFoundation.ready
}

// platformApplicationNames reads only public bundle metadata. It deliberately
// visits every localization instead of asking NSBundle for just the current
// system language: an English display name must remain searchable in Chinese.
// Call it while scanning applications in the background, never per keystroke.
func platformApplicationNames(app mygo.InstalledApp) []string {
	return platformApplicationNameInfo(app).names
}

func platformApplicationNameInfo(app mygo.InstalledApp) applicationNameInfo {
	if !strings.EqualFold(filepath.Ext(app.Path), ".app") || !loadApplicationNamesFoundation() {
		return applicationNameInfo{}
	}
	if info, err := os.Stat(app.Path); err != nil || !info.IsDir() {
		return applicationNameInfo{}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))

	var result applicationNameInfo
	bestChinese := 100
	bestEnglish := 100
	seen := make(map[string]bool)
	add := func(value objc.ID, displayRank int) {
		name := strings.TrimSpace(applicationNameString(value))
		key := strings.ToLower(name)
		if name == "" || strings.ContainsAny(name, "\x00\r\n") {
			return
		}
		if !seen[key] && len(result.names) < applicationNameLimit {
			seen[key] = true
			result.names = append(result.names, name)
		}
		if displayRank >= 0 && displayRank < bestChinese && macApplicationNameHasChinese(name) {
			result.chineseName = name
			bestChinese = displayRank
		}
	}
	nameKeys := []objc.ID{applicationNameNSString("CFBundleDisplayName"), applicationNameNSString("CFBundleName")}
	readNames := func(dictionary objc.ID, locale string) {
		if !applicationNamesIsDictionary(dictionary) {
			return
		}
		priority := macApplicationChineseLocalePriority(locale)
		for i, key := range nameKeys {
			rank := -1
			if priority >= 0 {
				rank = priority*2 + i
			}
			value := dictionary.Send(objc.RegisterName("objectForKey:"), key)
			add(value, rank)
			tag := strings.ToLower(strings.ReplaceAll(locale, "_", "-"))
			if (tag == "en" || tag == "english" || strings.HasPrefix(tag, "en-")) && i < bestEnglish {
				if name := strings.TrimSpace(applicationNameString(value)); name != "" && !strings.ContainsAny(name, "\x00\r\n") {
					result.englishName, bestEnglish = name, i
				}
			}
		}
	}
	for _, bundle := range applicationMetadataBundles(app.Path) {
		developmentLocale := ""
		for _, infoFile := range []string{"Contents/Info.plist", "Info.plist"} {
			dictionary := applicationNamesDictionary(filepath.Join(bundle, infoFile))
			if applicationNamesIsDictionary(dictionary) {
				locale := applicationNameString(dictionary.Send(objc.RegisterName("objectForKey:"), applicationNameNSString("CFBundleDevelopmentRegion")))
				if locale != "" {
					developmentLocale = locale
				}
				readNames(dictionary, locale)
			}
		}
		// Contents/Resources is the normal macOS layout; iOS bundles are flat.
		for _, resources := range []string{filepath.Join(bundle, "Contents", "Resources"), bundle} {
			readNames(applicationNamesDictionary(filepath.Join(resources, "InfoPlist.strings")), developmentLocale)
			table := applicationNamesDictionary(filepath.Join(resources, "InfoPlist.loctable"))
			if applicationNamesIsDictionary(table) {
				keys := table.Send(objc.RegisterName("allKeys")).Send(objc.RegisterName("sortedArrayUsingSelector:"), objc.RegisterName("compare:"))
				count := min(int(keys.Send(objc.RegisterName("count"))), applicationLocaleLimit)
				for i := 0; i < count; i++ {
					key := keys.Send(objc.RegisterName("objectAtIndex:"), uintptr(i))
					readNames(table.Send(objc.RegisterName("objectForKey:"), key), applicationNameString(key))
				}
			}
			entries, err := os.ReadDir(resources)
			if err != nil {
				continue
			}
			locales := 0
			for _, entry := range entries {
				if !entry.IsDir() || !strings.HasSuffix(entry.Name(), ".lproj") {
					continue
				}
				if locales >= applicationLocaleLimit {
					break
				}
				locales++
				readNames(applicationNamesDictionary(filepath.Join(resources, entry.Name(), "InfoPlist.strings")), strings.TrimSuffix(entry.Name(), ".lproj"))
			}
		}
	}
	return result
}

// Only explicitly Chinese localizations can supply the preferred display name.
// A Han-only Japanese name (for example 写真) is otherwise indistinguishable by
// its characters, so never infer its language from the collected search terms.
func macApplicationChineseLocalePriority(locale string) int {
	locale = strings.ToLower(strings.ReplaceAll(locale, "_", "-"))
	switch locale {
	case "simplified chinese", "simplified-chinese":
		return 0
	case "chinese":
		return 1
	case "traditional chinese", "traditional-chinese":
		return 2
	}
	parts := strings.Split(locale, "-")
	if parts[0] != "zh" {
		return -1
	}
	for _, part := range parts[1:] {
		if part == "hans" {
			return 0
		}
		if part == "hant" {
			return 2
		}
	}
	for _, part := range parts[1:] {
		switch part {
		case "cn", "sg":
			return 0
		case "tw", "hk", "mo":
			return 2
		}
	}
	return 1
}

func macApplicationNameHasChinese(name string) bool {
	hasHan := false
	for _, r := range name {
		if unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			return false
		}
		hasHan = hasHan || unicode.Is(unicode.Han, r)
	}
	return hasHan
}

// App Store iOS applications have an outer launchable .app and a WrappedBundle
// link pointing at Wrapper/<name>.app. Read that single designated bundle; do
// not recursively index its extensions, frameworks or helper applications.
func applicationMetadataBundles(app string) []string {
	bundles := []string{app}
	outer, err := filepath.EvalSymlinks(app)
	if err != nil {
		return bundles
	}
	outer, err = filepath.Abs(outer)
	if err != nil {
		return bundles
	}
	contained := func(path string) string {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return ""
		}
		real, err = filepath.Abs(real)
		if err != nil {
			return ""
		}
		rel, err := filepath.Rel(outer, real)
		if err != nil || (rel != "WrappedBundle" && (filepath.Dir(rel) != "Wrapper" || !strings.EqualFold(filepath.Ext(rel), ".app"))) {
			return ""
		}
		if info, err := os.Stat(real); err != nil || !info.IsDir() {
			return ""
		}
		return real
	}
	if wrapped := contained(filepath.Join(app, "WrappedBundle")); wrapped != "" {
		return append(bundles, wrapped)
	}
	// Some wrappers omit the convenience symlink. Accept exactly one direct
	// application, never guess between multiple possible launch targets.
	entries, err := os.ReadDir(filepath.Join(app, "Wrapper"))
	if err != nil {
		return bundles
	}
	var only string
	for _, entry := range entries {
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".app") {
			continue
		}
		if candidate := contained(filepath.Join(app, "Wrapper", entry.Name())); candidate != "" {
			if only != "" {
				return bundles
			}
			only = candidate
		}
	}
	if only != "" {
		bundles = append(bundles, only)
	}
	return bundles
}

func applicationNameNSString(text string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), text+"\x00")
}

func applicationNamesIsDictionary(value objc.ID) bool {
	return value != 0 && value.Send(objc.RegisterName("isKindOfClass:"), objc.GetClass("NSDictionary")) != 0
}

func applicationNamesDictionary(path string) objc.ID {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > applicationNameFileLimit {
		return 0
	}
	// Foundation handles binary/XML plists as well as UTF-8/UTF-16 OpenStep
	// InfoPlist.strings, including escaped Unicode and comments.
	value := objc.ID(objc.GetClass("NSDictionary")).Send(objc.RegisterName("dictionaryWithContentsOfFile:"), applicationNameNSString(path))
	if !applicationNamesIsDictionary(value) {
		return 0
	}
	return value
}

func applicationNameString(value objc.ID) string {
	if value == 0 || value.Send(objc.RegisterName("isKindOfClass:"), objc.GetClass("NSString")) == 0 {
		return ""
	}
	length := int(value.Send(objc.RegisterName("lengthOfBytesUsingEncoding:"), uintptr(4)))
	if length <= 0 || length > 1024 {
		return ""
	}
	bytes := value.Send(objc.RegisterName("UTF8String"))
	if bytes == 0 {
		return ""
	}
	return string(unsafe.Slice((*byte)(unsafe.Pointer(uintptr(bytes))), length))
}
