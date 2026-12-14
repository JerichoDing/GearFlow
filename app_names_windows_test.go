package main

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestWindowsAppDisplayNamePrefersPublishedSimplifiedChinese(t *testing.T) {
	translations := []uint16{0x0411, 0x0404, 0x0409, 0x0804}
	values := map[string][]byte{}
	for _, language := range translations {
		values[`\VarFileInfo\Translation`] = binary.LittleEndian.AppendUint16(values[`\VarFileInfo\Translation`], language)
		values[`\VarFileInfo\Translation`] = binary.LittleEndian.AppendUint16(values[`\VarFileInfo\Translation`], 1200)
	}
	put := func(language uint16, key, text string) {
		var encoded []byte
		for _, word := range append(utf16.Encode([]rune(text)), 0) {
			encoded = binary.LittleEndian.AppendUint16(encoded, word)
		}
		values[fmt.Sprintf(`\StringFileInfo\%04x04b0\%s`, language, key)] = encoded
	}
	put(0x0411, "ProductName", "写真")
	put(0x0404, "ProductName", "星河畫板")
	put(0x0409, "ProductName", "Canvas Relay")
	put(0x0804, "ProductName", "星河画板")
	put(0x0804, "FileDescription", "星河画板应用程序")
	query := func(key string, wide bool) []byte { return values[key] }
	info := windowsNameInfoFromVersionQuery(query)
	if info.chineseName != "星河画板" {
		t.Fatalf("display name=%q, want simplified Chinese product name", info.chineseName)
	}
	if !slices.Equal(info.names, []string{"写真", "星河畫板", "Canvas Relay", "星河画板", "星河画板应用程序"}) {
		t.Fatalf("display preference dropped searchable names: %q", info.names)
	}
	// A Chinese file description is a valid fallback when the product brand
	// itself deliberately stays English, including in its Chinese resources.
	put(0x0804, "ProductName", "Canvas Relay")
	info = windowsNameInfoFromVersionQuery(query)
	if info.chineseName != "星河画板应用程序" {
		t.Fatalf("display name=%q, want simplified Chinese description", info.chineseName)
	}
	delete(values, `\StringFileInfo\080404b0\FileDescription`)
	info = windowsNameInfoFromVersionQuery(query)
	if info.chineseName != "星河畫板" {
		t.Fatalf("display name=%q, want available traditional Chinese name", info.chineseName)
	}
	delete(values, `\StringFileInfo\040404b0\ProductName`)
	info = windowsNameInfoFromVersionQuery(query)
	if info.chineseName != "" || !slices.Contains(info.names, "写真") {
		t.Fatalf("Japanese metadata became a Chinese display name or was lost: %+v", info)
	}
}

func TestWindowsAppDisplayNameRejectsInvalidChineseMetadata(t *testing.T) {
	for _, text := range []string{"Canvas Relay", "写真アプリ", "工具\n描述", "@中文资源", strings.Repeat("中", 257)} {
		if windowsChineseApplicationName(text) {
			t.Errorf("accepted invalid Chinese display name %q", text)
		}
	}
	for _, text := range []string{"腾讯会议", "中文工具 Pro 2", "星河畫板"} {
		if !windowsChineseApplicationName(text) {
			t.Errorf("rejected Chinese display name %q", text)
		}
	}
}

func TestWindowsAppVersionNamesIncludeEveryPublishedLanguage(t *testing.T) {
	values := map[string][]byte{
		`\VarFileInfo\Translation`: {0x09, 0x04, 0xb0, 0x04, 0x04, 0x08, 0xb0, 0x04},
	}
	wide := func(text string) []byte {
		words := append(utf16.Encode([]rune(text)), 0)
		out := make([]byte, len(words)*2)
		for i, word := range words {
			binary.LittleEndian.PutUint16(out[i*2:], word)
		}
		return out
	}
	values[`\StringFileInfo\040904b0\ProductName`] = wide("Novel Desk")
	values[`\StringFileInfo\080404b0\ProductName`] = wide("随手文档")
	values[`\StringFileInfo\080404b0\FileDescription`] = wide("文档助手")
	got := windowsNamesFromVersionQuery(func(key string, isWide bool) []byte {
		if isWide != strings.HasPrefix(key, `\StringFileInfo\`) {
			t.Fatalf("wrong resource length units for %s", key)
		}
		return values[key]
	})
	if !slices.Equal(got, []string{"Novel Desk", "随手文档", "文档助手"}) {
		t.Fatalf("published languages lost: %q", got)
	}
}

func TestWindowsAppVersionNamesTolerateMalformedMetadata(t *testing.T) {
	for _, translations := range [][]byte{nil, {0x09}, {0x09, 0x04, 0xb0, 0x04}} {
		got := windowsNamesFromVersionQuery(func(key string, wide bool) []byte {
			if !wide {
				return translations
			}
			return []byte{0x41} // Invalid, odd-length UTF-16 metadata.
		})
		if len(got) != 0 {
			t.Fatalf("malformed metadata yielded names: %q", got)
		}
	}
}

func TestWindowsAppNamesOnlyInspectLocalExecutableResources(t *testing.T) {
	for _, path := range []string{`C:\Apps\工具.EXE`, `D:\Tool.exe`} {
		if !windowsLocalAppExecutable(path) {
			t.Errorf("rejected local executable %q", path)
		}
	}
	for _, path := range []string{`\\server\share\app.exe`, `https://host/app.exe`, `shell:AppsFolder\Example`, `relative.exe`, `C:\Apps\Tool.lnk`} {
		if windowsLocalAppExecutable(path) {
			t.Errorf("unexpected resource target %q", path)
		}
	}
}

func TestWindowsLocalizedAppResourcesRestoreOriginalThreadLanguages(t *testing.T) {
	for _, previous := range [][]uint16{nil, {0, 0}, append(utf16.Encode([]rune("ja-JP")), 0, 0)} {
		var calls [][]uint16
		reads := 0
		restored := windowsReadLocalizedAppResources(func() { reads++ }, func() ([]uint16, bool) {
			return previous, true
		}, func(languages []uint16) bool {
			calls = append(calls, slices.Clone(languages))
			return true
		})
		if !restored || reads != 3 || len(calls) != 4 || !slices.Equal(calls[len(calls)-1], previous) {
			t.Fatalf("original languages %v were not restored: restored=%v reads=%d calls=%v", previous, restored, reads, calls)
		}
	}
}

func TestWindowsLocalizedAppResourcesRejectUnsafeThreadReuse(t *testing.T) {
	previous := append(utf16.Encode([]rune("ja-JP")), 0, 0)
	restored := windowsReadLocalizedAppResources(func() {}, func() ([]uint16, bool) {
		return previous, true
	}, func(languages []uint16) bool {
		return !slices.Equal(languages, previous) // Simulate a failed restore.
	})
	if restored {
		t.Fatal("a thread with changed language preferences must not be reused")
	}
}

func TestWindowsLocalizedAppResourcesLeaveUnrestorableStateAlone(t *testing.T) {
	restored := windowsReadLocalizedAppResources(func() {
		t.Fatal("must not probe languages when the original state is unknown")
	}, func() ([]uint16, bool) {
		return nil, false
	}, func([]uint16) bool {
		t.Fatal("must not change languages when the original state is unknown")
		return false
	})
	if !restored {
		t.Fatal("an unchanged thread can be reused")
	}
}
