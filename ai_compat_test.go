package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

type chatPayload struct {
	Tools    []aiWireTool
	Messages []aiWireMessage
	Stream   bool
}

func serveChat(t *testing.T, handle func(http.ResponseWriter, chatPayload)) AIConfig {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatPayload
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		handle(w, body)
	}))
	t.Cleanup(server.Close)
	return AIConfig{BaseURL: server.URL, Model: "deepseek-flash"}
}
func answerChat(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
}

func TestFirstSendWithLocalTools(t *testing.T) {
	var requests atomic.Int32
	cfg := serveChat(t, func(w http.ResponseWriter, body chatPayload) {
		requests.Add(1)
		for _, tool := range body.Tools {
			if required, ok := tool.Function.Parameters["required"]; ok && required == nil {
				http.Error(w, `{"error":{"param":"tools[0].function.parameters","message":"required must be an array"}}`, 400)
				return
			}
		}
		answerChat(w)
	})
	send := func(defs []AIToolDefinition) (ChatSession, error) {
		return runAIConversation(context.Background(), ChatSession{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}, defs, aiConversationHooks{request: func(ctx context.Context, messages []ChatMessage, tools []AIToolDefinition) (ChatMessage, error) {
			return requestReply(ctx, cfg, messages, tools, func(string) {})
		}})
	}
	got, err := send(localToolDefinitions())
	if err != nil {
		retried, retryErr := send(nil)
		t.Fatalf("first send: %v, retry succeeded=%t", err, retryErr == nil && len(retried.Messages) == 2)
	}
	if len(got.Messages) != 2 || requests.Load() != 1 {
		t.Fatalf("expected one valid tool-enabled request, got %d", requests.Load())
	}
}

func TestAIProviderCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, body                     string
		code                           int
		wantStream, wantTools, success bool
	}{
		{"noTools", `{"error":{"param":"tools","message":"unsupported parameter"}}`, 400, true, false, true},
		{"toolSchema", `{"error":{"message":"Invalid schema for function 'search_local_settings'"}}`, 400, true, false, true},
		{"noFunctions", `{"error":{"message":"This model does not support function calling"}}`, 422, true, false, true},
		{"noStreamWithTools", "streaming with tools is not supported", 400, false, true, true},
		{"upstream", "upstream failure", 400, false, false, false},
		{"notMessages", `{"error":{"param":"messages[1].tool_calls","message":"tool calls out of order"}}`, 400, false, false, false},
		{"serverError", "tools not supported", 500, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			cfg := serveChat(t, func(w http.ResponseWriter, b chatPayload) {
				if len(b.Messages) != 1 || b.Messages[0].Role != "user" || *b.Messages[0].Content != "hi" {
					t.Error("changed user message")
				}
				if attempts.Add(1) == 1 {
					if !b.Stream || len(b.Tools) != 3 {
						t.Error("missing tools or stream on first send")
					}
					http.Error(w, tc.body, tc.code)
					return
				}
				if b.Stream != tc.wantStream || (len(b.Tools) > 0) != tc.wantTools {
					t.Errorf("bad fallback: stream=%v, tools=%d", b.Stream, len(b.Tools))
				}
				answerChat(w)
			})
			reply, err := requestReply(context.Background(), cfg, []ChatMessage{{Role: "user", Content: "hi"}}, localToolDefinitions(), func(string) {})
			if tc.success {
				if err != nil || reply.Content != "hello" || attempts.Load() != 2 {
					t.Fatalf("reply %q, attempts %d, error %v", reply.Content, attempts.Load(), err)
				}
			} else if err == nil || attempts.Load() != 1 {
				t.Fatalf("unrelated rejection retried, attempts=%d", attempts.Load())
			}
		})
	}
}

func TestNoReplayAfterStreamingStarts(t *testing.T) {
	var attempts atomic.Int32
	cfg := serveChat(t, func(w http.ResponseWriter, b chatPayload) {
		attempts.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"partial"}}]}`)
		fmt.Fprintln(w, `data: {"error":{"message":"stream unsupported"}}`)
	})
	var mode replyMode
	partial := ""
	_, err := mode.request(context.Background(), cfg, []ChatMessage{{Role: "user", Content: "hi"}}, localToolDefinitions(), func(v string) { partial = v })
	if err == nil || partial != "partial" || attempts.Load() != 1 || mode != (replyMode{}) {
		t.Fatalf("replayed partial reply or learned invalid mode: attempts=%d", attempts.Load())
	}
}

func TestToolFallbackRejectsUnexpectedCalls(t *testing.T) {
	var attempts atomic.Int32
	cfg := serveChat(t, func(w http.ResponseWriter, b chatPayload) {
		attempts.Add(1)
		if len(b.Tools) > 0 {
			http.Error(w, "tools unsupported", 400)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"write_local_setting","arguments":"{}"}}]}}]}`)
	})
	var mode replyMode
	reply, err := mode.request(context.Background(), cfg, []ChatMessage{{Role: "user", Content: "hi"}}, localToolDefinitions(), func(string) {})
	if err == nil || len(reply.ToolCalls) > 0 || attempts.Load() != 2 || mode != (replyMode{}) {
		t.Fatal("accepted tool call after disabling tools")
	}
}
