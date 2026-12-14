package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-demo/locales"
)

func chatTester(t *testing.T, cfg AIConfig, dark bool) (*aiPanel, *ui.Tester, func()) {
	t.Helper()
	t.Setenv("GEARSYS_CONFIG_DIR", t.TempDir())
	settings := defaultSettings()
	settings.AIBaseURL, settings.AIProvider, settings.AIModel, settings.LocalTools = cfg.BaseURL, "custom", cfg.Model, true
	a := &application{settings: settings}
	p := newAIPanel(a)
	a.ai = p
	queue := make(chan func(), 16)
	p.dispatch = func(fn func()) { queue <- fn }
	p.readKey = func(string) ([]byte, error) { return nil, nil }
	tt := ui.NewTesterWith(p.view, 940, 660, ui.TesterOptions{Dark: dark})
	t.Cleanup(func() { p.stop(); tt.Close() })
	wait := func() {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for p.busy.Peek() {
			select {
			case fn := <-queue:
				fn()
				tt.Frame()
			case <-deadline:
				t.Fatal("send timed out")
			}
		}
		tt.Frame()
	}
	return p, tt, wait
}

func TestChatRetryPreservesNextDraft(t *testing.T) {
	var attempts atomic.Int32
	cfg := serveChat(t, func(w http.ResponseWriter, r chatPayload) {
		n := attempts.Add(1)
		if n == 2 {
			http.Error(w, `{"error":{"param":"model","message":"sensitive server text"}}`, 400)
			return
		}
		if n == 3 && (len(r.Tools) > 0 || len(r.Messages) != 4) {
			t.Error("retry replayed local tools or duplicated a turn")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"你好！我可以帮你整理信息、翻译文本，也可以一起排查问题。"}}]}`)
	})
	p, tt, wait := chatTester(t, cfg, false)
	saveLocalePreview(t, tt, "ai-ready")
	if err := tt.Click(locales.IdeaSummary()); err != nil || p.draft.Peek() != locales.PromptSummary() || attempts.Load() != 0 {
		t.Fatalf("suggestion did not create a draft: %v", err)
	}
	for _, query := range []string{"你好", "请帮我总结一下今天的工作。"} {
		p.draft.Set(query)
		tt.Frame()
		if err := tt.Click(locales.Send()); err != nil {
			t.Fatal(err)
		}
		if !p.busy.Peek() || !tt.HasText(locales.StopGenerating()) {
			t.Fatalf("busy controls: %v", tt.Texts())
		}
		wait()
	}
	if attempts.Load() != 2 || !tt.HasText(locales.ReplyFailed()) || !strings.Contains(p.failure.Get(), "400") || strings.Contains(p.failure.Get(), "sensitive") {
		t.Fatalf("incorrect failure UI: %v", tt.Texts())
	}
	saveLocalePreview(t, tt, "ai-error")
	tt.Resize(820, 640)
	tt.SetLocale("en")
	if btn, ok := tt.AccessByRole(ui.RoleButton, "Retry"); !ok || btn.Offscreen {
		t.Fatalf("missing retry: %v", tt.Texts())
	}
	saveLocalePreview(t, tt, "ai-error-en")
	tt.SetLocale("zh-Hans")
	p.draft.Set("下一条草稿")
	tt.Frame()
	if err := tt.Click(locales.TryAgain()); err != nil {
		t.Fatal(err)
	}
	wait()
	v, _ := p.store.Get(p.current)
	if attempts.Load() != 3 || len(v.Messages) != 4 || p.draft.Peek() != "下一条草稿" || p.failure.Get() != "" || !tt.HasText(locales.Regenerate()) {
		t.Fatalf("lost draft or reply: %v", tt.Texts())
	}
	tt.Resize(940, 660)
	saveLocalePreview(t, tt, "ai-recovered")
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatal(u)
	}
}

func TestChatLearnsProviderMode(t *testing.T) {
	var attempts atomic.Int32
	cfg := serveChat(t, func(w http.ResponseWriter, r chatPayload) {
		attempts.Add(1)
		if len(r.Tools) > 0 {
			http.Error(w, `{"error":{"param":"tools"}}`, 400)
			return
		}
		answerChat(w)
	})
	p, tt, wait := chatTester(t, cfg, true)
	for _, q := range []string{"hi", "hello"} {
		p.draft.Set(q)
		tt.Frame()
		if err := tt.Click(locales.Send()); err != nil {
			t.Fatal(err)
		}
		wait()
	}
	if attempts.Load() != 3 || !tt.HasText(locales.ChatOnlyMode()) || len(p.messages.Peek()) != 4 {
		t.Fatalf("attempts=%d %v", attempts.Load(), tt.Texts())
	}
	saveLocalePreview(t, tt, "ai-compatible-dark")
}

func TestChatFirstSendAndResubmission(t *testing.T) {
	var attempts atomic.Int32
	cfg := serveChat(t, func(w http.ResponseWriter, b chatPayload) {
		if len(b.Messages) != 2 || len(b.Tools) != 3 {
			t.Errorf("messages=%d, tools=%d", len(b.Messages), len(b.Tools))
		}
		if attempts.Add(1) == 1 {
			http.Error(w, "invalid input", 400)
			return
		}
		answerChat(w)
	})
	p, tt, wait := chatTester(t, cfg, false)
	for i := range 2 {
		p.draft.Set("hi")
		tt.Frame()
		if err := tt.Focus(locales.AiMessage()); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Cmd, ui.KeyEnter)
		wait()
		if i == 0 && p.failure.Get() == "" {
			t.Fatal("expected first rejection")
		}
	}
	if attempts.Load() != 2 || len(p.messages.Peek()) != 2 || p.failure.Get() != "" {
		t.Fatalf("resubmit duplicated a turn or left a stale failure: %v", tt.Texts())
	}
}
