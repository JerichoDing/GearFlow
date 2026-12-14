package main

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/egoist/mygo"
)

func writeApplicationMetadata(t *testing.T, app, path string, contents []byte) {
	t.Helper()
	path = filepath.Join(app, path)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, contents, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMacApplicationNamesReadEveryLocalization(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Arcadian.app")
	writeApplicationMetadata(t, app, "Contents/Info.plist", []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleName</key><string>Arcadian</string><key>CFBundleDisplayName</key><string>Arcadian Desk</string><key>NSCameraUsageDescription</key><string>Do not index this description</string></dict></plist>`))
	writeApplicationMetadata(t, app, "Contents/Resources/zh-Hans.lproj/InfoPlist.strings", []byte(`/* The display name is deliberately absent from all built-in aliases. */
"CFBundleDisplayName" = "辰光助手";
"CFBundleName" = "辰光";
"NSCameraUsageDescription" = "不属于应用名称";`))
	wide := []byte{0xff, 0xfe}
	for _, r := range utf16.Encode([]rune(`"CFBundleDisplayName" = "晨光工具"; "CFBundleName" = "Arcadian";`)) {
		wide = binary.LittleEndian.AppendUint16(wide, r)
	}
	writeApplicationMetadata(t, app, "Contents/Resources/zh-Hant.lproj/InfoPlist.strings", wide)
	writeApplicationMetadata(t, app, "Contents/Resources/en.lproj/InfoPlist.strings", []byte(`"CFBundleDisplayName" = "Desk Helper";`))
	writeApplicationMetadata(t, app, "Contents/Resources/fr.lproj/InfoPlist.strings", []byte(`"CFBundleDisplayName" = "Assistant";`))
	info := platformApplicationNameInfo(mygo.InstalledApp{Name: "Arcadian", Path: app})
	names := info.names
	if info.chineseName != "辰光助手" {
		t.Fatalf("preferred name = %q, want simplified display name", info.chineseName)
	}
	for _, want := range []string{"Arcadian", "Arcadian Desk", "辰光助手", "辰光", "晨光工具", "Desk Helper", "Assistant"} {
		if !slices.Contains(names, want) {
			t.Errorf("missing %q in %q", want, names)
		}
	}
	if slices.Contains(names, "不属于应用名称") || slices.Contains(names, "Do not index this description") {
		t.Fatalf("indexed non-name metadata: %q", names)
	}
	count := 0
	for _, name := range names {
		if name == "Arcadian" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected deduplicated name, count=%d", count)
	}
}

func TestMacApplicationNamesReadBinaryLocalizationTable(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Atlas.app")
	// Same format as current macOS system apps' InfoPlist.loctable files.
	data, err := base64.StdEncoding.DecodeString("YnBsaXN0MDDUAQIDBAUICw9bTG9jYWxpemFibGVSZW5VemhfQ05VemhfVFfRBgdfEBhOU0NhbWVyYVVzYWdlRGVzY3JpcHRpb25fEA9ub3QtYW4tYXBwLW5hbWXRCQpcQ0ZCdW5kbGVOYW1lWkF0bGFzIERlc2vSDAkNDl8QE0NGQnVuZGxlRGlzcGxheU5hbWVkZh9W/lKpYktiZh9W/tEMEGRmH1cWUqliSwgRHSAmLC9KXF9sd3ySm6CjAAAAAAAAAQEAAAAAAAAAEQAAAAAAAAAAAAAAAAAAAKw=")
	if err != nil {
		t.Fatal(err)
	}
	writeApplicationMetadata(t, app, "Contents/Resources/InfoPlist.loctable", data)
	info := platformApplicationNameInfo(mygo.InstalledApp{Name: "Atlas", Path: app})
	names := info.names
	if info.chineseName != "星图助手" {
		t.Fatalf("preferred name = %q, want simplified loctable display name", info.chineseName)
	}
	for _, want := range []string{"Atlas Desk", "星图助手", "星图", "星圖助手"} {
		if !slices.Contains(names, want) {
			t.Errorf("missing %q in %q", want, names)
		}
	}
	if slices.Contains(names, "not-an-app-name") {
		t.Fatal("indexed non-name metadata")
	}
}

func TestMacApplicationChineseDisplayNameUsesLocale(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Unlisted.app")
	writeApplicationMetadata(t, app, "Contents/Info.plist", []byte(`{CFBundleDisplayName = "Base 日本漢字";}`))
	writeApplicationMetadata(t, app, "Contents/Resources/ja.lproj/InfoPlist.strings", []byte(`"CFBundleDisplayName" = "写真";`))
	writeApplicationMetadata(t, app, "Contents/Resources/zh-Hant.lproj/InfoPlist.strings", []byte(`"CFBundleDisplayName" = "繁體畫板";`))
	writeApplicationMetadata(t, app, "Contents/Resources/Chinese.lproj/InfoPlist.strings", []byte(`"CFBundleDisplayName" = "通用中文画板";`))
	writeApplicationMetadata(t, app, "Contents/Resources/zh_CN.lproj/InfoPlist.strings", []byte(`"CFBundleDisplayName" = "简体画板"; "CFBundleName" = "内部工具";`))
	info := platformApplicationNameInfo(mygo.InstalledApp{Name: "Unlisted", Path: app})
	if info.chineseName != "简体画板" {
		t.Fatalf("preferred name = %q, want simplified localized display name", info.chineseName)
	}
	for _, name := range []string{"Base 日本漢字", "写真", "繁體畫板", "通用中文画板", "简体画板", "内部工具"} {
		if !slices.Contains(info.names, name) {
			t.Errorf("display preference removed search term %q: %q", name, info.names)
		}
	}
}

func TestMacApplicationChineseDisplayNameDoesNotInferJapanese(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Camera.app")
	writeApplicationMetadata(t, app, "Contents/Info.plist", []byte(`{CFBundleName = Camera;}`))
	writeApplicationMetadata(t, app, "Contents/Resources/ja.lproj/InfoPlist.strings", []byte(`"CFBundleDisplayName" = "写真";`))
	writeApplicationMetadata(t, app, "Contents/Resources/zh-Hans.lproj/InfoPlist.strings", []byte(`"CFBundleDisplayName" = "Camera";`))
	info := platformApplicationNameInfo(mygo.InstalledApp{Name: "Camera", Path: app})
	if info.chineseName != "" {
		t.Fatalf("incorrectly inferred a Chinese display name: %q", info.chineseName)
	}
	if !slices.Contains(info.names, "写真") {
		t.Fatal("Japanese localization should remain searchable")
	}
}

func TestMacApplicationChineseDisplayNameFromDevelopmentRegion(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Native.app")
	writeApplicationMetadata(t, app, "Contents/Info.plist", []byte(`{CFBundleDevelopmentRegion = "zh-CN"; CFBundleDisplayName = "原生画板"; CFBundleName = "Native";}`))
	info := platformApplicationNameInfo(mygo.InstalledApp{Name: "Native", Path: app})
	if info.chineseName != "原生画板" {
		t.Fatalf("preferred name = %q, want explicitly Chinese base display name", info.chineseName)
	}
}

func TestMacApplicationChineseLocalePriority(t *testing.T) {
	for locale, want := range map[string]int{
		"zh-Hans": 0, "zh_Hans_CN": 0, "zh-CN": 0, "zh-SG": 0, "Simplified Chinese": 0,
		"zh": 1, "Chinese": 1,
		"zh-Hant": 2, "zh_Hant_TW": 2, "zh-TW": 2, "zh-HK": 2, "zh-MO": 2, "Traditional Chinese": 2,
		"": -1, "ja": -1, "en": -1, "zhang": -1,
	} {
		if got := macApplicationChineseLocalePriority(locale); got != want {
			t.Errorf("locale %q priority = %d, want %d", locale, got, want)
		}
	}
}

func TestMacApplicationNamesIgnoreInvalidMetadata(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Broken.app")
	writeApplicationMetadata(t, app, "Contents/Info.plist", []byte(`not a property list`))
	writeApplicationMetadata(t, app, "Contents/Resources/xx.lproj/InfoPlist.strings", []byte(`"CFBundleName" = ("an", "array");`))
	writeApplicationMetadata(t, app, "Contents/Resources/oversized.lproj/InfoPlist.strings", []byte(strings.Repeat("x", applicationNameFileLimit+1)))
	writeApplicationMetadata(t, app, "Contents/Resources/zh.lproj/InfoPlist.strings", []byte(`"CFBundleDisplayName" = "可用工具";`))
	names := platformApplicationNames(mygo.InstalledApp{Path: app})
	if !slices.Equal(names, []string{"可用工具"}) {
		t.Fatalf("invalid metadata affected valid localization: %q", names)
	}
	if got := platformApplicationNames(mygo.InstalledApp{Path: filepath.Join(app, "Missing.app")}); len(got) != 0 {
		t.Fatalf("missing bundle names: %q", got)
	}
}

func TestMacApplicationNamesReadWrappedIOSBundle(t *testing.T) {
	for _, withLink := range []bool{true, false} {
		t.Run(map[bool]string{true: "WrappedBundle", false: "unique Wrapper child"}[withLink], func(t *testing.T) {
			app := filepath.Join(t.TempDir(), "Outer.app")
			inner := filepath.Join(app, "Wrapper", "Inner.app")
			writeApplicationMetadata(t, app, "Contents/Info.plist", []byte(`{CFBundleName = Outer;}`))
			writeApplicationMetadata(t, inner, "Info.plist", []byte(`{CFBundleName = Inner;}`))
			writeApplicationMetadata(t, inner, "zh-Hans.lproj/InfoPlist.strings", []byte(`"CFBundleDisplayName" = "云端画板";`))
			writeApplicationMetadata(t, inner, "Frameworks/Helper.app/Info.plist", []byte(`{CFBundleDisplayName = "不属于主应用的工具";}`))
			if withLink {
				if err := os.Symlink("Wrapper/Inner.app", filepath.Join(app, "WrappedBundle")); err != nil {
					t.Fatal(err)
				}
			}
			info := platformApplicationNameInfo(mygo.InstalledApp{Name: "Outer", Path: app})
			names := info.names
			if info.chineseName != "云端画板" {
				t.Fatalf("preferred wrapped display name = %q", info.chineseName)
			}
			for _, want := range []string{"Outer", "Inner", "云端画板"} {
				if !slices.Contains(names, want) {
					t.Errorf("missing %q in %q", want, names)
				}
			}
			if slices.Contains(names, "不属于主应用的工具") {
				t.Fatal("indexed a nested helper app")
			}
		})
	}
}

func TestMacApplicationNamesRejectEscapingOrAmbiguousWrapper(t *testing.T) {
	outer := filepath.Join(t.TempDir(), "Outer.app")
	outside := filepath.Join(t.TempDir(), "Outside.app")
	writeApplicationMetadata(t, outer, "Contents/Info.plist", []byte(`{CFBundleName = Outer;}`))
	writeApplicationMetadata(t, outside, "Info.plist", []byte(`{CFBundleDisplayName = "不属于此应用";}`))
	if err := os.Symlink(outside, filepath.Join(outer, "WrappedBundle")); err != nil {
		t.Fatal(err)
	}
	if got := platformApplicationNames(mygo.InstalledApp{Path: outer}); !slices.Equal(got, []string{"Outer"}) {
		t.Fatalf("followed escaping wrapper: %q", got)
	}
	for _, name := range []string{"First.app", "Second.app"} {
		writeApplicationMetadata(t, filepath.Join(outer, "Wrapper", name), "Info.plist", []byte(`{CFBundleDisplayName = "不应猜测目标";}`))
	}
	if got := platformApplicationNames(mygo.InstalledApp{Path: outer}); !slices.Equal(got, []string{"Outer"}) {
		t.Fatalf("guessed between wrapped apps: %q", got)
	}
}

func TestMacInstalledApplicationNames(t *testing.T) {
	if os.Getenv("GEARSYS_VERIFY_LOCAL_APPLICATION_NAMES") == "" {
		t.Skip("opt-in verification of installed bundle names")
	}
	for path, queries := range map[string][]string{
		"/Applications/Lark.app":           {"飞书", "feishu", "fs"},
		"/Applications/WeChat.app":         {"微信", "weixin", "wx"},
		"/Applications/MailMaster.app":     {"网易邮箱大师", "wangyiyouxiangdashi", "wyyxds"},
		"/Applications/TencentMeeting.app": {"腾讯会议", "tengxunhuiyi", "txhy"},
		"/System/Applications/Photos.app":  {"照片", "zhaopian", "zp"},
		"/System/Applications/Notes.app":   {"备忘录", "beiwanglu", "bwl"},
		"/System/Applications/Music.app":   {"音乐", "yinyue", "yy"},
		"/Applications/Xiaomi Home.app":    {"米家", "mijia", "mj"},
		"/Applications/小红书.app":            {"小红书", "xiaohongshu", "xhs"},
	} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			if _, err := os.Stat(path); err != nil {
				t.Skip("not installed")
			}
			app := mygo.InstalledApp{Name: appPathName(path), Path: path}
			info := platformApplicationNameInfo(app)
			if info.chineseName != queries[0] {
				t.Fatalf("preferred installed display name = %q, want %q", info.chineseName, queries[0])
			}
			names := applicationNames([]mygo.InstalledApp{app})
			if !slices.Contains(names[path], queries[0]) {
				t.Fatalf("missing %q in metadata names %q", queries[0], names[path])
			}
			index := newLocalizedAppSearchIndex([]mygo.InstalledApp{app}, names)
			for _, query := range queries {
				if got := index.filter(query); !slices.Equal(got, []mygo.InstalledApp{app}) {
					t.Errorf("installed app query %q returned %v", query, got)
				}
			}
			t.Logf("%s → %s (%d metadata names)", filepath.Base(path), strings.Join(queries, " / "), len(names[path]))
		})
	}
}
