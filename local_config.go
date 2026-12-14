package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"mygo-demo/locales"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// These tools intentionally address user preference keys, not arbitrary shell
// commands, system databases, application documents or credentials. The model
// can propose a write; only the application's confirmation UI calls Apply.
func localToolDefinitions() []AIToolDefinition {
	object := func(properties map[string]any, required ...string) map[string]any {
		// A nil variadic slice encodes as null, which invalidates the
		// entire tools array on providers that validate JSON Schema.
		schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	return []AIToolDefinition{
		{Name: "search_local_settings", Description: locales.FindTool(), Parameters: object(map[string]any{"query": str(locales.KeywordHelp()), "domain": str(locales.DomainHelp())})},
		{Name: "read_local_setting", Description: locales.ReadTool(), Parameters: object(map[string]any{"domain": str(locales.Domain()), "key": str(locales.Key())}, "domain", "key")},
		{Name: "write_local_setting", Description: locales.WriteTool(), Parameters: object(map[string]any{"domain": str(locales.Domain()), "key": str(locales.Key()), "value": map[string]any{"type": []string{"string", "number", "boolean"}, "description": locales.ValueHelp()}}, "domain", "key", "value")},
	}
}

// PermissionRequiredError lets the UI offer a user-operated permission guide
// only after a particular access was actually refused by macOS.
type PermissionRequiredError struct {
	Permission string
	Operation  string
}

func (e *PermissionRequiredError) Error() string {
	return locales.MacDenied() + e.Operation + locales.FullDiskRetry()
}

type localSettingsBackend struct {
	run       func(context.Context, ...string) ([]byte, error)
	supported bool
}

var localSettings = &localSettingsBackend{run: runDefaults, supported: runtime.GOOS == "darwin"}

type localSettingArgs struct {
	Query  string          `json:"query,omitempty"`
	Domain string          `json:"domain,omitempty"`
	Key    string          `json:"key,omitempty"`
	Value  json.RawMessage `json:"value,omitempty"`
}

type preferenceValue struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
}

type knownPreference struct{ domain, key, kind, description string }

var knownPreferences = []knownPreference{
	{"com.apple.dock", "autohide", "boolean", "程序坞 Dock 自动隐藏"},
	{"com.apple.dock", "tilesize", "integer", "程序坞 Dock 图标大小"},
	{"com.apple.dock", "magnification", "boolean", "程序坞 Dock 放大图标"},
	{"com.apple.dock", "orientation", "string", "程序坞 Dock 位置 left bottom right"},
	{"com.apple.finder", "AppleShowAllFiles", "boolean", "访达 Finder 显示隐藏文件"},
	{"com.apple.finder", "ShowPathbar", "boolean", "访达 Finder 显示路径栏"},
	{"com.apple.finder", "ShowStatusBar", "boolean", "访达 Finder 显示状态栏"},
	{"NSGlobalDomain", "AppleShowAllExtensions", "boolean", "文件名显示扩展名"},
	{"NSGlobalDomain", "NSAutomaticSpellingCorrectionEnabled", "boolean", "文本自动拼写纠正"},
	{"NSGlobalDomain", "NSAutomaticQuoteSubstitutionEnabled", "boolean", "文本智能引号"},
	{"NSGlobalDomain", "AppleInterfaceStyle", "string", "外观深色模式 Dark"},
	{"com.apple.screencapture", "type", "string", "截屏 截图图片格式 png jpg pdf"},
	{"com.apple.screencapture", "location", "string", "截屏 截图保存位置"},
	{"com.apple.screencapture", "disable-shadow", "boolean", "截屏 截图禁用窗口阴影"},
}

func inspectLocalTool(ctx context.Context, name, args string) (string, error) {
	return localSettings.inspect(ctx, name, args)
}

func prepareLocalChange(ctx context.Context, name, args string) (*LocalChange, error) {
	return localSettings.prepare(ctx, name, args)
}

func decodeLocalArgs(raw string) (localSettingArgs, error) {
	var a localSettingArgs
	if len(raw) > 16*1024 {
		return a, messageError(locales.ArgsTooLong)
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&a); err != nil {
		return a, messageError(locales.InvalidArgs)
	}
	var trailing any
	if d.Decode(&trailing) != io.EOF {
		return a, messageError(locales.SingleObject)
	}
	a.Domain = strings.TrimSpace(a.Domain)
	a.Query = strings.TrimSpace(a.Query)
	return a, nil
}

var preferenceDomainPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,199}$`)

func validatePreference(domain, key string, needKey bool) error {
	if !preferenceDomainPattern.MatchString(domain) || strings.Contains(domain, "..") || strings.HasSuffix(domain, ".plist") {
		return messageError(locales.BadDomain)
	}
	lower := strings.ToLower(domain)
	for _, part := range []string{"tcc", "security", "keychain", "loginwindow", "authorization", "privacy", "accessibility", "systempolicy", "firewall", "alf", "managedclient", "configurationprofiles", "mobileme", "accounts", "identityservices", "gearsys"} {
		if strings.Contains(lower, part) {
			return messageError(locales.ProtectedDomain)
		}
	}
	if needKey && (strings.TrimSpace(key) == "" || strings.HasPrefix(key, "-") || len(key) > 200 || strings.ContainsAny(key, "\x00\r\n")) {
		return messageError(locales.InvalidKey)
	}
	if key != "" && sensitivePreferenceName(key) {
		return messageError(locales.ProtectedKey)
	}
	return nil
}

func sensitivePreferenceName(key string) bool {
	x := strings.ToLower(key)
	x = strings.NewReplacer("_", "", "-", "", " ", "", ".", "").Replace(x)
	for _, part := range []string{"password", "passwd", "secret", "token", "apikey", "credential", "privatekey", "authentication", "authorization", "cookie", "session", "history", "recent", "bookmark", "account", "permission", "entitlement", "tcc", "keychain", "autologin", "requirepassword", "firewall", "security", "sensitive"} {
		if strings.Contains(x, part) {
			return true
		}
	}
	return false
}

func scalarReadable(v preferenceValue) bool {
	if v.Type != "string" && v.Type != "boolean" && v.Type != "integer" && v.Type != "real" {
		return false
	}
	if x, ok := v.Value.(string); ok {
		l := strings.ToLower(x)
		return len(x) <= 4096 && !strings.Contains(l, "-----begin ") && !strings.Contains(l, "bearer ") && !strings.HasPrefix(x, "sk-")
	}
	return true
}

func (b *localSettingsBackend) inspect(ctx context.Context, name, raw string) (string, error) {
	if !b.supported {
		return "", messageError(locales.ToolsMacOnly)
	}
	a, err := decodeLocalArgs(raw)
	if err != nil {
		return "", err
	}
	switch name {
	case "search_local_settings":
		return b.search(ctx, a)
	case "read_local_setting":
		if err := validatePreference(a.Domain, a.Key, true); err != nil {
			return "", err
		}
		values, err := b.readDomain(ctx, a.Domain)
		if err != nil {
			return "", err
		}
		v, exists := values[a.Key]
		if !exists {
			return marshalLocal(map[string]any{"domain": a.Domain, "key": a.Key, "exists": false, "note": locales.ImplicitValue()})
		}
		if !scalarReadable(v) {
			return "", messageError(locales.UnreadableValue)
		}
		return marshalLocal(map[string]any{"domain": a.Domain, "key": a.Key, "exists": true, "type": v.Type, "value": v.Value})
	default:
		return "", messageError(locales.UnknownReadTool)
	}
}

func (b *localSettingsBackend) search(ctx context.Context, a localSettingArgs) (string, error) {
	q := strings.ToLower(a.Query)
	if len(q) > 200 {
		return "", messageError(locales.KeywordTooLong)
	}
	var results []map[string]any
	if a.Domain != "" {
		if err := validatePreference(a.Domain, "", false); err != nil {
			return "", err
		}
		values, err := b.readDomain(ctx, a.Domain)
		if err != nil {
			return "", err
		}
		keys := make([]string, 0, len(values))
		for key := range values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if !sensitivePreferenceName(key) && strings.Contains(strings.ToLower(key), q) {
				results = append(results, map[string]any{"domain": a.Domain, "key": key, "type": values[key].Type, "readable": scalarReadable(values[key])})
			}
		}
	} else {
		for _, known := range knownPreferences {
			if strings.Contains(strings.ToLower(known.domain+" "+known.key+" "+known.description), q) {
				results = append(results, map[string]any{"domain": known.domain, "key": known.key, "type": known.kind, "description": known.description})
			}
		}
		out, err := b.run(ctx, "domains")
		if err != nil {
			return "", localCommandError(out, err, locales.FindPreference())
		}
		for _, domain := range strings.Split(string(out), ",") {
			domain = strings.TrimSpace(domain)
			if validatePreference(domain, "", false) == nil && strings.Contains(strings.ToLower(domain), q) {
				results = append(results, map[string]any{"domain": domain})
			}
		}
	}
	total := len(results)
	if len(results) > 80 {
		results = results[:80]
	}
	return marshalLocal(map[string]any{"results": results, "total": total, "truncated": total > len(results), "note": locales.KeysOnly()})
}

func (b *localSettingsBackend) readDomain(ctx context.Context, domain string) (map[string]preferenceValue, error) {
	out, err := b.run(ctx, "export", domain, "-")
	if err != nil {
		lower := strings.ToLower(string(out))
		if strings.Contains(lower, "domain ") && (strings.Contains(lower, "does not exist") || strings.Contains(lower, "not found")) {
			return map[string]preferenceValue{}, nil
		}
		return nil, localCommandError(out, err, locales.ReadPrefix()+domain)
	}
	return decodePreferenceXML(out)
}

// LocalChange is a concrete proposal whose saved snapshot binds consent to the
// exact old/new values. Repeated or stale confirmations never silently write.
type LocalChange struct {
	Domain  string
	Key     string
	Before  string
	After   string
	b       *localSettingsBackend
	before  preferenceValue
	existed bool
	next    preferenceValue
	mu      sync.Mutex
	applied bool
}

func (b *localSettingsBackend) prepare(ctx context.Context, name, raw string) (*LocalChange, error) {
	if !b.supported {
		return nil, messageError(locales.ToolsMacOnly)
	}
	if name != "write_local_setting" {
		return nil, messageError(locales.UnknownWriteTool)
	}
	a, err := decodeLocalArgs(raw)
	if err != nil {
		return nil, err
	}
	if err := validatePreference(a.Domain, a.Key, true); err != nil {
		return nil, err
	}
	values, err := b.readDomain(ctx, a.Domain)
	if err != nil {
		return nil, err
	}
	old, exists := values[a.Key]
	kind := old.Type
	if !exists {
		for _, known := range knownPreferences {
			if known.domain == a.Domain && known.key == a.Key {
				kind = known.kind
				break
			}
		}
		if kind == "" {
			return nil, messageError(locales.UnknownPreference)
		}
	} else if !scalarReadable(old) {
		return nil, messageError(locales.ScalarOnly)
	}
	next, err := decodePreferenceScalar(a.Value, kind)
	if err != nil {
		return nil, err
	}
	if !scalarReadable(next) {
		return nil, messageError(locales.UnsafeNewValue)
	}
	if err := validateKnownValue(a.Domain, a.Key, next); err != nil {
		return nil, err
	}
	before := locales.ImplicitDefault()
	if exists {
		before, _ = marshalLocal(old.Value)
	}
	after, _ := marshalLocal(next.Value)
	change := &LocalChange{Domain: a.Domain, Key: a.Key, Before: before, After: after, b: b, before: old, existed: exists, next: next}
	return change, nil
}

func (c *LocalChange) Summary() string {
	before := c.Before
	if !c.existed {
		before = locales.ImplicitDefault()
	}
	return fmt.Sprintf(locales.ChangeSummary(), c.Domain, c.Key, before, c.After, c.next.Type)
}

func (c *LocalChange) Apply(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.applied {
		return "", messageError(locales.AlreadyApplied)
	}
	values, err := c.b.readDomain(ctx, c.Domain)
	if err != nil {
		return "", err
	}
	current, exists := values[c.Key]
	oldJSON, _ := json.Marshal(c.before)
	currentJSON, _ := json.Marshal(current)
	if exists != c.existed || !bytes.Equal(oldJSON, currentJSON) {
		return "", messageError(locales.StaleChange)
	}
	flag := map[string]string{"boolean": "-bool", "integer": "-int", "real": "-float", "string": "-string"}[c.next.Type]
	if flag == "" {
		return "", messageError(locales.UnsupportedType)
	}
	out, err := c.b.run(ctx, "write", c.Domain, c.Key, flag, fmt.Sprint(c.next.Value))
	if err != nil {
		return "", localCommandError(out, err, locales.WritePrefix()+c.Domain+" / "+c.Key)
	}
	c.applied = true
	updated, err := c.b.readDomain(ctx, c.Domain)
	if err != nil {
		return "", formatError(locales.VerifyFailed, err)
	}
	wantJSON, _ := json.Marshal(c.next)
	gotJSON, _ := json.Marshal(updated[c.Key])
	if !bytes.Equal(wantJSON, gotJSON) {
		return "", messageError(locales.ReadbackMismatch)
	}
	return marshalLocal(map[string]any{"status": "written", "domain": c.Domain, "key": c.Key, "value": c.next.Value, "note": locales.Applied()})
}

func decodePreferenceScalar(raw json.RawMessage, kind string) (preferenceValue, error) {
	var value any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&value); err != nil {
		return preferenceValue{}, messageError(locales.InvalidValue)
	}
	bad := func() (preferenceValue, error) {
		return preferenceValue{}, formatError(locales.PreserveType, kind)
	}
	switch kind {
	case "string":
		if _, ok := value.(string); !ok {
			return bad()
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return bad()
		}
	case "integer":
		n, ok := value.(json.Number)
		if !ok {
			return bad()
		}
		v, err := n.Int64()
		if err != nil {
			return bad()
		}
		value = v
	case "real":
		n, ok := value.(json.Number)
		if !ok {
			return bad()
		}
		v, err := n.Float64()
		if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
			return bad()
		}
		value = v
	default:
		return bad()
	}
	return preferenceValue{Type: kind, Value: value}, nil
}

func validateKnownValue(domain, key string, value preferenceValue) error {
	if domain == "com.apple.dock" && key == "tilesize" {
		v, ok := value.Value.(int64)
		if !ok {
			return messageError(locales.DockSizeType)
		}
		if v < 16 || v > 128 {
			return messageError(locales.DockSizeLimit)
		}
	}
	if domain == "com.apple.dock" && key == "orientation" {
		v, ok := value.Value.(string)
		if !ok {
			return messageError(locales.DockPositionType)
		}
		if v != "left" && v != "right" && v != "bottom" {
			return messageError(locales.DockPositionLimit)
		}
	}
	return nil
}

func marshalLocal(value any) (string, error) { b, err := json.Marshal(value); return string(b), err }

func localCommandError(out []byte, err error, operation string) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	msg := strings.ToLower(string(out))
	if strings.Contains(msg, "operation not permitted") || strings.Contains(msg, "permission denied") || strings.Contains(msg, "not authorized") {
		return &PermissionRequiredError{Permission: "fullDiskAccess", Operation: operation}
	}
	return formatError(locales.PreferenceCommandFailed, operation)
}

type boundedCommandOutput struct{ bytes.Buffer }

func (b *boundedCommandOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 2*1024*1024 {
		return 0, messageError(locales.OutputTooLarge)
	}
	return b.Buffer.Write(p)
}

func runDefaults(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/defaults", args...)
	cmd.Env = append(cmd.Environ(), "LC_ALL=C", "LANG=C")
	var out boundedCommandOutput
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out.Bytes(), err
}

func decodePreferenceXML(data []byte) (map[string]preferenceValue, error) {
	if len(data) > 2*1024*1024 {
		return nil, messageError(locales.DomainTooLarge)
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		t, err := d.Token()
		if err != nil {
			return nil, messageError(locales.ParsePreferences)
		}
		if start, ok := t.(xml.StartElement); ok && start.Name.Local == "dict" {
			return parsePreferenceDictionary(d, start, 0)
		}
	}
}

func parsePreferenceDictionary(d *xml.Decoder, start xml.StartElement, depth int) (map[string]preferenceValue, error) {
	if depth > 20 {
		return nil, messageError(locales.DeepPreferences)
	}
	values := make(map[string]preferenceValue)
	key := ""
	haveKey := false
	for {
		t, err := d.Token()
		if err != nil {
			return nil, err
		}
		switch node := t.(type) {
		case xml.EndElement:
			if node.Name == start.Name {
				if haveKey {
					return nil, messageError(locales.MissingValue)
				}
				return values, nil
			}
		case xml.StartElement:
			if !haveKey {
				if node.Name.Local != "key" {
					return nil, messageError(locales.MissingDictionaryKey)
				}
				if err := d.DecodeElement(&key, &node); err != nil {
					return nil, err
				}
				haveKey = true
			} else {
				value, err := parsePreferenceValue(d, node, depth+1)
				if err != nil {
					return nil, err
				}
				values[key], haveKey = value, false
				if len(values) > 10000 {
					return nil, messageError(locales.KeyLimit)
				}
			}
		}
	}
}

func parsePreferenceValue(d *xml.Decoder, start xml.StartElement, depth int) (preferenceValue, error) {
	if depth > 20 {
		return preferenceValue{}, messageError(locales.DeepPreferences)
	}
	kind := start.Name.Local
	// Compound values are never returned to a model or rewritten by these
	// tools. Skipping them also avoids exposing nested private application data.
	if kind == "dict" || kind == "array" || kind == "data" || kind == "date" {
		return preferenceValue{Type: kind}, d.Skip()
	}
	var text string
	if err := d.DecodeElement(&text, &start); err != nil {
		return preferenceValue{}, err
	}
	v := preferenceValue{Type: kind, Value: text}
	switch kind {
	case "true", "false":
		v.Type, v.Value = "boolean", kind == "true"
	case "integer":
		n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		if err != nil {
			return v, messageError(locales.InvalidInteger)
		}
		v.Value = n
	case "real":
		n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return v, messageError(locales.InvalidDecimal)
		}
		v.Value = n
	case "string":
	default:
		return v, messageError(locales.UnsupportedValue)
	}
	return v, nil
}
