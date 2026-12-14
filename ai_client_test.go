package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAICompatibleRequestAndToolRoundTrip(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-only-key" {
			t.Errorf("unexpected request: %s %s, auth present=%t", r.Method, r.URL.Path, r.Header.Get("Authorization") != "")
		}
		var request struct {
			Model    string          `json:"model"`
			Messages []aiWireMessage `json:"messages"`
			Tools    []aiWireTool    `json:"tools"`
			Stream   bool            `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if request.Model != "test-model" || request.Stream || len(request.Tools) != 1 || request.Tools[0].Function.Name != "read_local_setting" {
			t.Errorf("request model/tools: %#v", request)
		}
		if len(request.Messages) != 3 || request.Messages[1].ToolCalls[0].ID != "call-before" || request.Messages[2].ToolCallID != "call-before" {
			t.Errorf("tool history not preserved: %#v", request.Messages)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call-next","type":"function","function":{"name":"read_local_setting","arguments":"{\"key\":\"theme\"}"}}]},"finish_reason":"tool_calls"}]}`)
	}))
	defer server.Close()
	messages := []ChatMessage{
		{Role: "user", Content: "查询外观"},
		{Role: "assistant", ToolCalls: []AIToolCall{{ID: "call-before", Name: "search_local_settings", Arguments: `{"query":"外观"}`}}},
		{Role: "tool", ToolCallID: "call-before", Content: `{"key":"theme"}`},
	}
	defs := []AIToolDefinition{{Name: "read_local_setting", Description: "读取设置", Parameters: map[string]any{"type": "object"}}}
	got, err := requestAI(context.Background(), AIConfig{BaseURL: server.URL + "/v1/", Model: "test-model", APIKey: "test-only-key"}, messages, defs)
	if err != nil {
		t.Fatal(err)
	}
	if got.Role != "assistant" || len(got.ToolCalls) != 1 || got.ToolCalls[0].Name != "read_local_setting" || got.ToolCalls[0].Arguments != `{"key":"theme"}` {
		t.Fatalf("unexpected model reply: %#v", got)
	}
}

func TestAINormalAndInvalidResponses(t *testing.T) {
	for _, test := range []struct {
		name, body string
		wantError  bool
	}{
		{"text", `{"choices":[{"message":{"role":"assistant","content":"你好"},"finish_reason":"stop"}]}`, false},
		{"malformed", `{no`, true},
		{"empty choices", `{"choices":[]}`, true},
		{"empty message", `{"choices":[{"message":{"role":"assistant","content":null}}]}`, true},
		{"wrong role", `{"choices":[{"message":{"role":"system","content":"x"}}]}`, true},
		{"bad arguments", `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"x","type":"function","function":{"name":"f","arguments":"invalid"}}]}}]}`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, test.body) }))
			defer server.Close()
			got, err := requestAI(context.Background(), AIConfig{BaseURL: server.URL, Model: "test"}, []ChatMessage{{Role: "user", Content: "你好"}}, nil)
			if (err != nil) != test.wantError {
				t.Fatalf("reply=%#v, error=%v", got, err)
			}
			if !test.wantError && got.Content != "你好" {
				t.Fatalf("content=%q", got.Content)
			}
		})
	}
}

func TestAIErrorDoesNotLeakProviderBodyOrKey(t *testing.T) {
	const secret = "test-secret-reflected-by-provider"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"`+secret+`"}}`)
	}))
	defer server.Close()
	_, err := requestAI(context.Background(), AIConfig{BaseURL: server.URL, Model: "test", APIKey: secret}, []ChatMessage{{Role: "user", Content: "hello"}}, nil)
	if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "密钥") {
		t.Fatalf("unsafe or unhelpful error: %v", err)
	}
}

func TestAICancelAndResponseLimit(t *testing.T) {
	t.Run("cancel", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			select {
			case <-r.Context().Done():
			case <-release:
			}
		}))
		defer func() { close(release); server.Close() }()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, err := requestAI(ctx, AIConfig{BaseURL: server.URL, Model: "test"}, []ChatMessage{{Role: "user", Content: "hello"}}, nil)
			result <- err
		}()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("request never reached server")
		}
		cancel()
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel error: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("canceled request did not finish")
		}
	})
	t.Run("size", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, strings.Repeat("x", maxAIResponseBytes+1)) }))
		defer server.Close()
		_, err := requestAI(context.Background(), AIConfig{BaseURL: server.URL, Model: "test"}, []ChatMessage{{Role: "user", Content: "hello"}}, nil)
		if err == nil || !strings.Contains(err.Error(), "大小限制") {
			t.Fatalf("expected size error, got %v", err)
		}
	})
}

func TestAIEndpointAndRedirects(t *testing.T) {
	for input, want := range map[string]string{
		"https://api.example.com/v1/":               "https://api.example.com/v1/chat/completions",
		"https://api.example.com":                   "https://api.example.com/v1/chat/completions",
		"http://localhost:11434/v1":                 "http://localhost:11434/v1/chat/completions",
		"http://[::1]:11434/v1/chat/completions":    "http://[::1]:11434/v1/chat/completions",
		"https://api.example.com/api/custom-prefix": "https://api.example.com/api/custom-prefix/chat/completions",
	} {
		got, err := aiEndpoint(input)
		if err != nil || got != want {
			t.Errorf("endpoint %q: %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"", "file:///tmp/test", "http://api.example.com/v1", "https://user:key@api.example.com/v1", "https://api.example.com/v1?key=secret", "https://api.example.com/v1#secret"} {
		if _, err := aiEndpoint(input); err == nil {
			t.Errorf("accepted invalid endpoint %q", input)
		}
	}
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("followed AI redirect") }))
	defer destination.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	_, err := requestAI(context.Background(), AIConfig{BaseURL: server.URL, Model: "test", APIKey: "secret"}, []ChatMessage{{Role: "user", Content: "hello"}}, nil)
	if err == nil {
		t.Fatal("redirect unexpectedly succeeded")
	}
}
