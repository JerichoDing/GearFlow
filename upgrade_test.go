package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"mygo-demo/locales"
)

func centerFixture(t *testing.T) (*application, *ui.Tester) {
	t.Helper()
	t.Setenv("GEARSYS_CONFIG_DIR", t.TempDir())
	store, _ := openHistory("")
	t.Cleanup(store.close)
	e, _ := entryFromData(transfer.TextData("private match"), "Notes", time.Now())
	store.add(e)
	a := &application{settings: defaultSettings(), search: newLauncher(), clips: newClipboardPanel(store)}
	a.ai = newAIPanel(a)
	a.ai.newSession()
	if err := a.ai.store.Upsert(ChatSession{ID: a.ai.current, Title: "Project A", Messages: []ChatMessage{{Role: "user", Content: "private match"}}}); err != nil {
		t.Fatal(err)
	}
	a.ai.refresh()
	l := a.search
	l.iconOf = func(mygo.InstalledApp) *ui.Bitmap { return nil }
	l.apps.Set(installed())
	l.connect(a)
	tt := ui.NewTester(l.view, width, height)
	t.Cleanup(tt.Close)
	return a, tt
}

func TestCommandCenterScopesAndActions(t *testing.T) {
	a, tt := centerFixture(t)
	l := a.search
	saveLocalePreview(t, tt, "center")
	for _, step := range []struct{ q, kind string }{{"private", ""}, {"/clip private", "clip"}, {"/chat private", "chat"}, {"/settings", "command"}, {"code", "app"}} {
		l.query.Set(step.q)
		tt.Frame()
		r, ok := l.selected()
		if ok != (step.kind != "") || r.Kind != step.kind {
			t.Fatalf("%s selected %+v", step.q, r)
		}
		if step.kind == "clip" {
			tt.Key(ui.Cmd, ui.KeyK)
			if !tt.HasText(locales.SummarizeText()) {
				t.Fatalf("menu %v", tt.Texts())
			}
			saveLocalePreview(t, tt, "clip-actions")
			tt.Key(0, ui.KeyEscape)
		}
	}
	l.launch = func(mygo.InstalledApp) error { return errors.New("failure") }
	hidden := false
	l.hide = func() { hidden = true }
	tt.Key(0, ui.KeyEnter)
	if hidden || !tt.HasText(locales.OpenFailed()) {
		t.Fatalf("launch error %q", tt.Texts())
	}
	l.query.Set("")
	tt.Frame()
	l.record("/Xcode", true)
	tt.Frame()
	if rows := l.results.Peek(); rows[0].Key != "/Xcode" || !rows[0].Pinned {
		t.Fatalf("pin %+v", rows[0])
	}
	l.query.Set("code")
	tt.Frame()
	if l.chosen.Peek() != "/Code Editor" {
		t.Fatal("pin displaced higher-quality match")
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatal(u)
	}
}

func TestRecoveryAndClipboardLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	store, _ := openHistory(path)
	e, _ := entryFromData(transfer.TextData("keep"), "Notes", time.Now().AddDate(0, 0, -3))
	e.Favorite = true
	store.add(e)
	other, _ := entryFromData(transfer.TextData("discard"), "Notes", e.CreatedAt)
	store.add(other)
	store.expiry = 1
	if !store.expire(time.Now()) || len(store.entries) != 1 || store.entries[0].ID != e.ID {
		t.Fatal("expiry removed favorite")
	}
	p := newClipboardPanel(store)
	p.remove(e.ID)
	p.undo()
	if len(store.entries) != 1 || !store.entries[0].Favorite {
		t.Fatal("undo")
	}
	store.close()
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	broken, err := openHistory(path)
	if err == nil {
		t.Fatal("accepted damaged data")
	}
	broken.add(other)
	broken.close()
	if b, _ := os.ReadFile(path); string(b) != "broken" {
		t.Fatal("overwrote damaged data")
	}
	file := damagedFile{path: path, valid: func(p string) error { _, err := readHistory(p); return err }}
	if err := file.restore(false); err != nil {
		t.Fatal(err)
	}
	if err := file.restore(true); err == nil {
		t.Fatal("second action could overwrite a repaired snapshot")
	}
	entries, err := readHistory(path)
	if err != nil || len(entries) != 1 || entries[0].Text != "keep" {
		t.Fatalf("restore %v %v", entries, err)
	}
	if !excludedSource(nativeTarget{Name: "Notes"}, "Safari， notes ") || excludedSource(nativeTarget{Name: "Notes 2"}, "notes") {
		t.Fatal("exclude exact app names")
	}
}

func TestDraftsSurviveSessionSwitchAndRestart(t *testing.T) {
	t.Setenv("GEARSYS_CONFIG_DIR", t.TempDir())
	a := &application{settings: defaultSettings()}
	p := newAIPanel(a)
	p.newSession()
	one := p.current
	p.draft.Set("one")
	p.newSession()
	two := p.current
	p.draft.Set("two")
	p.pin(one)
	p.selectSession(one)
	if p.draft.Peek() != "one" {
		t.Fatal("lost first draft")
	}
	next := newAIPanel(a)
	if next.current != one || next.draft.Peek() != "one" || !next.store.List()[0].Pinned {
		t.Fatal("restart failed")
	}
	next.selectSession(two)
	if next.draft.Peek() != "two" {
		t.Fatal("lost second draft")
	}
	next.deleteArmed.Set(true)
	next.deleteSession()
	if _, ok := newAIPanel(a).drafts[two]; ok {
		t.Fatal("deleted chat still has draft")
	}
}

func TestStreamAndRejectedStreamFallback(t *testing.T) {
	body := "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"!\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n"
	var updates int
	answer, err := readStream(strings.NewReader(body), func(string) { updates++ })
	if err != nil || answer.Content != "你好!" || updates == 0 {
		t.Fatal(answer, err)
	}
	if _, err := readStream(strings.NewReader(strings.Split(body, "\n")[0]), nil); err == nil {
		t.Fatal("accepted interrupted response")
	}
	tool := `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"read","arguments":"{"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]
`
	reply, err := readStream(strings.NewReader(tool), nil)
	if err != nil || len(reply.ToolCalls) != 1 || reply.ToolCalls[0].Arguments != "{}" {
		t.Fatal(reply, err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			http.Error(w, "stream unsupported", 400)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer srv.Close()
	reply, err = requestReply(context.Background(), AIConfig{BaseURL: srv.URL, Model: "test"}, []ChatMessage{{Role: "user", Content: "hello"}}, nil, func(string) {})
	if err != nil || reply.Content != "ok" {
		t.Fatal(reply, err)
	}
}

func TestCenterInteractionLatency(t *testing.T) {
	if os.Getenv("GEARFLOW_STRESS") == "" {
		t.Skip("set GEARFLOW_STRESS to exercise 1,000 input cycles")
	}
	a, tt := centerFixture(t)
	rows := make([]mygo.InstalledApp, 1000)
	for i := range rows {
		rows[i] = mygo.InstalledApp{Path: fmt.Sprintf("/Apps/%d.app", i), Name: fmt.Sprintf("测试应用 Demo %d", i)}
	}
	a.search.apps.Set(rows)
	tt.Frame()
	drawer := ui.NewTester(a.clips.view, 1100, clipboardHeight)
	defer drawer.Close()
	drawer.SetFocused(false)
	var durations []time.Duration
	queries := []string{"demo 32", "csyy", "/chat private", "/clip private", "测试"}
	for i := range 1000 {
		start := time.Now()
		a.search.query.Set(queries[i%len(queries)])
		tt.Frame()
		durations = append(durations, time.Since(start))
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEscape)
		tt.Key(0, ui.KeyEscape)
		tt.SetFocused(false)
		drawer.SetFocused(true)
		drawer.Key(ui.Cmd, ui.KeyK)
		if !drawer.HasText(locales.PreviewEntry()) {
			t.Fatalf("missing clipboard actions during cycle %d", i)
		}
		drawer.Key(0, ui.KeyEscape)
		drawer.SetFocused(false)
		tt.SetFocused(true)
		if a.search.query.Peek() != "" {
			t.Fatal("stuck query")
		}
	}
	slices.Sort(durations)
	t.Logf("1,000 apps, 1,000 query-to-frame cycles, p95=%v", durations[949])
	if durations[949] > 50*time.Millisecond {
		t.Error("query latency exceeded target")
	}
}

func TestPlainPasteFallbackAndStaleActions(t *testing.T) {
	store, _ := openHistory("")
	defer store.close()
	original, err := entryFromData(transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.Text, []byte("sample")), transfer.Bytes(transfer.HTML, []byte("<b>sample</b>")),
	)), "Notes", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	store.add(original)
	p := newClipboardPanel(store)
	p.canPaste.Set(true)
	p.paused.Set(true)
	var pending func()
	var notified, writes int
	p.write = func(d transfer.Data) error {
		writes++
		if !slices.Equal(d.Formats(), []transfer.Format{transfer.Text}) {
			t.Fatal("retained formatting")
		}
		return nil
	}
	p.postPaste = func(f func()) { pending = f }
	p.paste = func(target nativeTarget) error { return errNoEditableTarget }
	p.notify = func() { notified++ }
	p.target = nativeTarget{PID: 123, Editable: true}
	if !p.deliver(original, false, true, &p.target, p.hide) || pending == nil {
		t.Fatal("expected scheduled paste")
	}
	pending()
	if notified != 1 || len(store.entries) != 1 || store.entries[0].ID != original.ID {
		t.Fatal("invalid fallback or paused capture")
	}
	p.remove(original.ID)
	if p.deliver(original, true, false, &p.target, p.hide) || writes != 1 {
		t.Fatal("copied deleted item")
	}
}
