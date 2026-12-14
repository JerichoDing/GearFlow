package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func testPreferenceXML(content string) []byte {
	return []byte(`<?xml version="1.0"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict>` + content + `</dict></plist>`)
}

func TestLocalConfigDiscoveryAndRedaction(t *testing.T) {
	b := &localSettingsBackend{supported: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "domains" {
			return []byte("com.apple.dock, com.apple.TCC, com.example.editor"), nil
		}
		return testPreferenceXML(`<key>FontSize</key><integer>14</integer><key>APIKey</key><string>sk-private</string><key>RecentDocuments</key><array><string>private path</string></array><key>Theme</key><string>Dark</string><key>Preferences</key><dict><key>secret</key><string>private</string></dict>`), nil
	}}
	result, err := b.inspect(context.Background(), "search_local_settings", `{"query":"自动隐藏"}`)
	if err != nil || !strings.Contains(result, "autohide") {
		t.Fatalf("known setting not discovered: %s, %v", result, err)
	}
	result, err = b.inspect(context.Background(), "search_local_settings", `{"domain":"com.example.editor"}`)
	if err != nil || !strings.Contains(result, "FontSize") || strings.Contains(result, "APIKey") || strings.Contains(result, "RecentDocuments") || strings.Contains(result, "private") {
		t.Fatalf("key enumeration exposed sensitive data: %s, %v", result, err)
	}
	result, err = b.inspect(context.Background(), "read_local_setting", `{"domain":"com.example.editor","key":"FontSize"}`)
	if err != nil || !strings.Contains(result, `"value":14`) || !strings.Contains(result, `"type":"integer"`) {
		t.Fatalf("read scalar: %s, %v", result, err)
	}
	if _, err := b.inspect(context.Background(), "read_local_setting", `{"domain":"com.example.editor","key":"Preferences"}`); err == nil {
		t.Fatal("read compound configuration")
	}
	if _, err := b.inspect(context.Background(), "read_local_setting", `{"domain":"com.example.editor","key":"APIKey"}`); err == nil {
		t.Fatal("read API credential")
	}
}

func TestLocalConfigWriteRequiresConfirmationAndPreservesType(t *testing.T) {
	current := int64(40)
	var writes [][]string
	b := &localSettingsBackend{supported: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "write" {
			writes = append(writes, append([]string(nil), args...))
			current = 52
			return nil, nil
		}
		return testPreferenceXML(fmt.Sprintf(`<key>tilesize</key><integer>%d</integer>`, current)), nil
	}}
	c, err := b.prepare(context.Background(), "write_local_setting", `{"domain":"com.apple.dock","key":"tilesize","value":52}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(writes) != 0 || current != 40 {
		t.Fatal("preparing a change wrote a setting")
	}
	if !strings.Contains(c.Summary(), "40") || !strings.Contains(c.Summary(), "52") {
		t.Fatal("preview must identify old and new values")
	}
	result, err := c.Apply(context.Background())
	if err != nil || !strings.Contains(result, `"status":"written"`) {
		t.Fatalf("apply: %s, %v", result, err)
	}
	want := []string{"write", "com.apple.dock", "tilesize", "-int", "52"}
	if len(writes) != 1 || !reflect.DeepEqual(writes[0], want) {
		t.Fatalf("wrong typed write: %v", writes)
	}
	if _, err := c.Apply(context.Background()); err == nil || len(writes) != 1 {
		t.Fatal("repeated confirmation executed again")
	}
}

func TestLocalConfigStaleConfirmationDoesNotWrite(t *testing.T) {
	current := "<false/>"
	writes := 0
	b := &localSettingsBackend{supported: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "write" {
			writes++
			return nil, nil
		}
		return testPreferenceXML(`<key>autohide</key>` + current), nil
	}}
	c, err := b.prepare(context.Background(), "write_local_setting", `{"domain":"com.apple.dock","key":"autohide","value":true}`)
	if err != nil {
		t.Fatal(err)
	}
	current = "<true/>"
	if _, err = c.Apply(context.Background()); err == nil || writes != 0 {
		t.Fatalf("stale proposal applied: %d, %v", writes, err)
	}
}

func TestLocalConfigRejectsUnsafeTargetsAndTypeChanges(t *testing.T) {
	calls := 0
	b := &localSettingsBackend{supported: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		return testPreferenceXML(`<key>autohide</key><false/><key>FontSize</key><integer>12</integer>`), nil
	}}
	for _, raw := range []string{
		`{"domain":"/tmp/escape","key":"safe","value":true}`,
		`{"domain":"com.apple.TCC","key":"safe","value":true}`,
		`{"domain":"com.apple.loginwindow","key":"safe","value":true}`,
		`{"domain":"com.example.editor","key":"api_key","value":"a"}`,
		`{"domain":"com.example.editor","key":"-globalDomain","value":"a"}`,
		`{"domain":"com.jericho.GearSys","key":"anything","value":"a"}`,
	} {
		if _, err := b.prepare(context.Background(), "write_local_setting", raw); err == nil {
			t.Errorf("accepted unsafe target: %s", raw)
		}
	}
	if calls != 0 {
		t.Fatal("invalid target reached command runner")
	}
	for _, raw := range []string{
		`{"domain":"com.apple.dock","key":"autohide","value":"true"}`,
		`{"domain":"com.example.editor","key":"FontSize","value":1.5}`,
		`{"domain":"com.example.editor","key":"UnknownSetting","value":true}`,
		`{"domain":"com.apple.dock","key":"orientation","value":"top"}`,
		`{"domain":"com.apple.dock","key":"tilesize","value":9999}`,
	} {
		if _, err := b.prepare(context.Background(), "write_local_setting", raw); err == nil {
			t.Errorf("accepted invalid value: %s", raw)
		}
	}
}

func TestLocalConfigPermissionAndCancellation(t *testing.T) {
	b := &localSettingsBackend{supported: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		return []byte("Operation not permitted; secret contents should not enter the error"), errors.New("exit 1")
	}}
	_, err := b.inspect(context.Background(), "read_local_setting", `{"domain":"com.example.editor","key":"theme"}`)
	var permission *PermissionRequiredError
	if !errors.As(err, &permission) || permission.Permission != "fullDiskAccess" {
		t.Fatalf("missing permission classification: %v", err)
	}
	if strings.Contains(err.Error(), "secret contents") {
		t.Fatal("raw command output leaked")
	}
	b.run = func(ctx context.Context, _ ...string) ([]byte, error) { return nil, ctx.Err() }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := b.inspect(ctx, "search_local_settings", `{}`); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestLocalConfigRejectsFalseSuccessfulWrite(t *testing.T) {
	b := &localSettingsBackend{supported: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "write" {
			return nil, nil
		}
		return testPreferenceXML(`<key>autohide</key><false/>`), nil
	}}
	c, err := b.prepare(context.Background(), "write_local_setting", `{"domain":"com.apple.dock","key":"autohide","value":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Apply(context.Background()); err == nil {
		t.Fatal("claimed success without verifying stored preference")
	}
}

func TestPreferenceXMLSkipsPrivateCompounds(t *testing.T) {
	values, err := decodePreferenceXML(testPreferenceXML(`<key>Bool</key><true/><key>Number</key><real>1.25</real><key>Nested</key><dict><key>token</key><string>private</string></dict><key>Last</key><string>A &amp; B</string>`))
	if err != nil {
		t.Fatal(err)
	}
	if values["Bool"].Value != true || values["Number"].Value != 1.25 || values["Last"].Value != "A & B" {
		t.Fatalf("scalar parse: %v", values)
	}
	if values["Nested"].Value != nil || values["Nested"].Type != "dict" {
		t.Fatal("nested private values retained")
	}
}
