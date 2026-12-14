package main

import (
	"encoding/binary"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/egoist/mygo"
)

var appNamesShell = syscall.NewLazyDLL("shell32.dll")
var appNamesOLE = syscall.NewLazyDLL("ole32.dll")
var appNamesProps = syscall.NewLazyDLL("propsys.dll")
var appNamesVersion = syscall.NewLazyDLL("version.dll")
var appNamesShlwapi = syscall.NewLazyDLL("shlwapi.dll")

type appNamePropertyKey struct {
	format winGUID
	id     uint32
}

// Called by the background application scan. This augments the shell's display
// name with names the application actually publishes; it never changes the
// InstalledApp, starts a target, or changes the user's display language.
func platformApplicationNames(app mygo.InstalledApp) []string {
	return platformApplicationNameInfo(app).names
}

func platformApplicationNameInfo(app mygo.InstalledApp) applicationNameInfo {
	result := make(chan applicationNameInfo, 1)
	go func() {
		runtime.LockOSThread()
		reusable := true
		defer func() {
			if reusable {
				runtime.UnlockOSThread()
			}
			// When restoration fails, exiting with the thread still locked makes
			// Go terminate it instead of letting other goroutines inherit its UI
			// language preferences.
		}()
		result <- windowsApplicationNames(app, &reusable)
	}()
	return <-result
}

func windowsApplicationNames(app mygo.InstalledApp, reusable *bool) applicationNameInfo {
	hr, _, _ := appNamesOLE.NewProc("CoInitializeEx").Call(0, 2)
	if int32(hr) >= 0 {
		defer appNamesOLE.NewProc("CoUninitialize").Call()
	} else if uint32(hr) != 0x80010106 { // Existing COM apartment is usable.
		return applicationNameInfo{}
	}
	var info applicationNameInfo
	chinesePriority := 100
	seen := make(map[string]bool)
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || utf8.RuneCountInString(name) > 256 || strings.HasPrefix(name, "@") || strings.ContainsAny(name, "\r\n\x00") {
			return
		}
		key := strings.ToLower(name)
		if !seen[key] && len(info.names) < 64 {
			seen[key] = true
			info.names = append(info.names, name)
		}
	}
	var resources []string
	executable := ""
	item := windowsAppShellItem(app.Path)
	if item != nil {
		defer winCOMCall(item, 2)
		// Shell display names are read in the current system language. Additional
		// languages are available only where the app publishes resource names or
		// executable version metadata; there is no automatic name translation.
		var display *uint16
		if int32(winCOMCall(item, 5, 0, uintptr(unsafe.Pointer(&display)))) >= 0 {
			add(windowsTakeAppName(display))
		}
		for _, property := range []string{
			"System.ItemNameDisplay", "System.FileDescription", "System.Software.ProductName",
			"System.AppUserModel.RelaunchDisplayNameResource",
		} {
			value := windowsAppProperty(item, property)
			if strings.HasPrefix(value, "@") {
				resources = append(resources, value)
			} else {
				add(value)
			}
		}
		executable = windowsAppProperty(item, "System.Link.TargetParsingPath")
		if executable == "" {
			var path *uint16
			if int32(winCOMCall(item, 5, 0x80058000, uintptr(unsafe.Pointer(&path)))) >= 0 {
				executable = windowsTakeAppName(path)
			}
		}
	}
	if !windowsLocalAppExecutable(executable) && windowsLocalAppExecutable(app.Path) {
		executable = app.Path
	}
	readResources := func() {
		for _, resource := range resources {
			add(windowsIndirectAppName(resource))
		}
		if windowsLocalAppExecutable(executable) {
			version := windowsVersionAppNameInfo(executable)
			for _, name := range version.names {
				add(name)
			}
			if info.englishName == "" {
				info.englishName = version.englishName
			}
			if version.chineseName != "" && version.chinesePriority < chinesePriority {
				info.chineseName = version.chineseName
				chinesePriority = version.chinesePriority
			}
		}
	}
	readResources()
	// MUI satellite resources may contain additional Chinese/English names.
	// PRI resources can instead use their package ResourceContext, so changing
	// the thread preference does not guarantee alternate UWP names are exposed.
	// No user/process/system preference is written.
	*reusable = windowsReadLocalizedAppResources(readResources, windowsAppThreadLanguages, windowsSetAppThreadLanguages)
	return info
}

// The caller must own a locked OS thread and must retire it if this returns
// false. Keep restoration in the same scope as the temporary language changes.
func windowsReadLocalizedAppResources(read func(), get func() ([]uint16, bool), set func([]uint16) bool) (restored bool) {
	previous, ok := get()
	if !ok {
		return true // Never change preferences without a restorable snapshot.
	}
	defer func() { restored = set(previous) }()
	for _, language := range []string{"zh-CN", "zh-TW", "en-US"} {
		languages := append(utf16.Encode([]rune(language)), 0, 0)
		if set(languages) {
			read()
		}
	}
	return true
}

func windowsAppShellItem(path string) *winCOMObject {
	if path == "" || len(path) > 32768 || strings.IndexByte(path, 0) >= 0 {
		return nil
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	iid := winGUID{0x7e9fb0d3, 0x919f, 0x4307, [8]byte{0xab, 0x2e, 0x9b, 0x18, 0x60, 0x31, 0x0c, 0x93}}
	var item *winCOMObject
	hr, _, _ := appNamesShell.NewProc("SHCreateItemFromParsingName").Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 {
		return nil
	}
	return item
}

func windowsAppProperty(item *winCOMObject, name string) string {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return ""
	}
	var key appNamePropertyKey
	hr, _, _ := appNamesProps.NewProc("PSGetPropertyKeyFromName").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&key)))
	if int32(hr) < 0 {
		return ""
	}
	var value *uint16
	if int32(winCOMCall(item, 17, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&value)))) < 0 {
		return ""
	}
	return windowsTakeAppName(value)
}

func windowsTakeAppName(p *uint16) string {
	if p == nil {
		return ""
	}
	defer appNamesOLE.NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(p)))
	var value []uint16
	for i := uintptr(0); i < 32768; i++ {
		r := *(*uint16)(unsafe.Add(unsafe.Pointer(p), i*2))
		if r == 0 {
			return string(utf16.Decode(value))
		}
		value = append(value, r)
	}
	return ""
}

func windowsIndirectAppName(resource string) string {
	p, err := syscall.UTF16PtrFromString(resource)
	if err != nil || len(resource) > 32768 {
		return ""
	}
	var out [1024]uint16
	hr, _, _ := appNamesShlwapi.NewProc("SHLoadIndirectString").Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), 0)
	if int32(hr) < 0 {
		return ""
	}
	return syscall.UTF16ToString(out[:])
}

func windowsLocalAppExecutable(path string) bool {
	volume := filepath.VolumeName(path)
	return len(volume) == 2 && volume[1] == ':' && filepath.IsAbs(path) && strings.EqualFold(filepath.Ext(path), ".exe")
}

func windowsAppThreadLanguages() ([]uint16, bool) {
	var count, size uint32
	get := kernel32.NewProc("GetThreadPreferredUILanguages")
	ok, _, _ := get.Call(8, uintptr(unsafe.Pointer(&count)), 0, uintptr(unsafe.Pointer(&size))) // MUI_LANGUAGE_NAME
	if ok == 0 || size > 4096 {
		return nil, false
	}
	if size == 0 {
		return nil, true
	}
	languages := make([]uint16, max(2, size))
	ok, _, _ = get.Call(8, uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&languages[0])), uintptr(unsafe.Pointer(&size)))
	return languages, ok != 0
}

func windowsSetAppThreadLanguages(languages []uint16) bool {
	var p *uint16
	if len(languages) > 0 && languages[0] != 0 {
		p = &languages[0]
	}
	// Both NULL and an empty double-NUL string clear the thread list. Use NULL
	// explicitly for an originally unset preference.
	var count uint32
	ok, _, _ := kernel32.NewProc("SetThreadPreferredUILanguages").Call(8, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&count)))
	runtime.KeepAlive(languages)
	return ok != 0
}

func windowsVersionAppNames(path string) []string {
	return windowsVersionAppNameInfo(path).names
}

type windowsVersionNameInfo struct {
	names           []string
	englishName     string
	chineseName     string
	chinesePriority int
}

func windowsVersionAppNameInfo(path string) windowsVersionNameInfo {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return windowsVersionNameInfo{}
	}
	size, _, _ := appNamesVersion.NewProc("GetFileVersionInfoSizeW").Call(uintptr(unsafe.Pointer(p)), 0)
	if size == 0 || size > 2<<20 {
		return windowsVersionNameInfo{}
	}
	data := make([]byte, size)
	ok, _, _ := appNamesVersion.NewProc("GetFileVersionInfoW").Call(uintptr(unsafe.Pointer(p)), 0, size, uintptr(unsafe.Pointer(&data[0])))
	if ok == 0 {
		return windowsVersionNameInfo{}
	}
	base := uintptr(unsafe.Pointer(&data[0]))
	query := func(key string, wide bool) []byte {
		p, err := syscall.UTF16PtrFromString(key)
		if err != nil {
			return nil
		}
		var value uintptr
		var length uint32
		ok, _, _ := appNamesVersion.NewProc("VerQueryValueW").Call(base, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&length)))
		n := uint64(length)
		if wide {
			n *= 2
		}
		if ok == 0 || value < base || n > uint64(len(data)) || uint64(value-base)+n > uint64(len(data)) {
			return nil
		}
		return data[value-base : value-base+uintptr(n)]
	}
	return windowsNameInfoFromVersionQuery(query)
}

// Enumerate every language/code-page table, rather than just the current UI
// language. This is what makes an English-labelled desktop app's published
// Chinese ProductName searchable as well.
func windowsNamesFromVersionQuery(query func(string, bool) []byte) []string {
	return windowsNameInfoFromVersionQuery(query).names
}

func windowsNameInfoFromVersionQuery(query func(string, bool) []byte) windowsVersionNameInfo {
	translations := query(`\VarFileInfo\Translation`, false)
	info := windowsVersionNameInfo{chinesePriority: 100}
	for offset := 0; offset+4 <= len(translations) && offset < 4*64; offset += 4 {
		language := binary.LittleEndian.Uint16(translations[offset:])
		codePage := binary.LittleEndian.Uint16(translations[offset+2:])
		for keyPriority, key := range []string{"ProductName", "FileDescription"} {
			value := query(fmt.Sprintf(`\StringFileInfo\%04x%04x\%s`, language, codePage, key), true)
			if len(value) == 0 || len(value) > 2048 || len(value)%2 != 0 {
				continue
			}
			words := make([]uint16, len(value)/2)
			for i := range words {
				words[i] = binary.LittleEndian.Uint16(value[i*2:])
			}
			if end := slices.Index(words, uint16(0)); end >= 0 {
				words = words[:end]
			}
			if text := strings.TrimSpace(string(utf16.Decode(words))); text != "" {
				info.names = append(info.names, text)
				if language&0x03ff == 0x09 && (info.englishName == "" || keyPriority == 0) {
					info.englishName = text
				}
				// Han characters alone cannot identify a Chinese name: Japanese
				// resources can contain them too. Require the table's Chinese
				// primary LANGID, then prefer simplified localizations.
				if language&0x03ff != 0x04 || !windowsChineseApplicationName(text) {
					continue
				}
				priority := 4 + keyPriority
				switch language {
				case 0x0804, 0x1004, 0x7804: // zh-CN, zh-SG, zh-Hans
					priority = keyPriority
				case 0x0004: // Neutral Chinese
					priority = 2 + keyPriority
				}
				if priority < info.chinesePriority {
					info.chineseName = text
					info.chinesePriority = priority
				}
			}
		}
	}
	return info
}

func windowsChineseApplicationName(text string) bool {
	if utf8.RuneCountInString(text) > 256 || strings.HasPrefix(text, "@") || strings.ContainsAny(text, "\r\n\x00") {
		return false
	}
	hasHan := false
	for _, r := range text {
		if unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			return false
		}
		hasHan = hasHan || unicode.Is(unicode.Han, r)
	}
	return hasHan
}
