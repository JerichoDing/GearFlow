package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAIConversationToolApprovalAndHistory(t *testing.T) {
	for _, approved := range []bool{false, true} {
		name := "rejected"
		if approved {
			name = "approved"
		}
		t.Run(name, func(t *testing.T) {
			store, _ := OpenChatStore("")
			session, _ := store.New("配置测试")
			session.Messages = []ChatMessage{{Role: "user", Content: "修改主题"}}
			if err := store.Upsert(session); err != nil {
				t.Fatal(err)
			}
			requests, writes, checkpoints := 0, 0, 0
			result, err := runAIConversation(context.Background(), session, []AIToolDefinition{{Name: "write_local_setting"}}, aiConversationHooks{
				request: func(ctx context.Context, messages []ChatMessage, defs []AIToolDefinition) (ChatMessage, error) {
					requests++
					if requests == 1 {
						return ChatMessage{Role: "assistant", ToolCalls: []AIToolCall{{ID: "change-1", Name: "write_local_setting", Arguments: `{"value":true}`}}}, nil
					}
					last := messages[len(messages)-1]
					if last.Role != "tool" || last.ToolCallID != "change-1" {
						t.Errorf("lost tool response: %#v", messages)
					}
					if approved && last.Content != "changed" {
						t.Errorf("missing successful result: %q", last.Content)
					}
					if !approved && !strings.Contains(last.Content, "用户取消") {
						t.Errorf("missing declined result: %q", last.Content)
					}
					return ChatMessage{Role: "assistant", Content: "完成"}, nil
				},
				write: func(ctx context.Context, call AIToolCall) (string, error) {
					decision := make(chan bool, 1)
					decision <- approved
					return applyAfterAIConfirmation(ctx, decision, func(context.Context) (string, error) { writes++; return "changed", nil })
				},
				progress: func(snapshot ChatSession) error {
					checkpoints++
					_, err := saveConversationProgress(store, snapshot)
					return err
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			wantWrites := 0
			if approved {
				wantWrites = 1
			}
			if writes != wantWrites || requests != 2 || checkpoints != 1 || len(result.Messages) != 4 {
				t.Fatalf("writes=%d requests=%d checkpoints=%d result=%#v", writes, requests, checkpoints, result)
			}
			stored, _ := store.Get(session.ID)
			if len(stored.Messages) != 3 || stored.Messages[2].Role != "tool" {
				t.Fatal("completed tool result wasn't checkpointed")
			}
		})
	}
}

func TestAIConfirmationCancelNeverApplies(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	decision := make(chan bool, 1)
	decision <- true
	cancel()
	called := false
	_, err := applyAfterAIConfirmation(ctx, decision, func(context.Context) (string, error) { called = true; return "", nil })
	if !errors.Is(err, context.Canceled) || called {
		t.Fatalf("canceled approval applied=%t err=%v", called, err)
	}
}

func TestAIConversationCancellationClosesUnfinishedToolCalls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	writes := 0
	result, err := runAIConversation(ctx, ChatSession{ID: "one", Messages: []ChatMessage{{Role: "user", Content: "change"}}}, []AIToolDefinition{{Name: "write_local_setting"}}, aiConversationHooks{
		request: func(context.Context, []ChatMessage, []AIToolDefinition) (ChatMessage, error) {
			return ChatMessage{Role: "assistant", ToolCalls: []AIToolCall{{ID: "first", Name: "write_local_setting", Arguments: `{}`}, {ID: "second", Name: "write_local_setting", Arguments: `{}`}}}, nil
		},
		write: func(context.Context, AIToolCall) (string, error) {
			writes++
			cancel()
			return "first operation completed", nil
		},
	})
	if !errors.Is(err, context.Canceled) || writes != 1 {
		t.Fatalf("writes=%d err=%v", writes, err)
	}
	if len(result.Messages) != 4 || result.Messages[2].Content != "first operation completed" || result.Messages[3].ToolCallID != "second" || !strings.Contains(result.Messages[3].Content, "中断") {
		t.Fatalf("partial history lost outcome or orphaned tool call: %#v", result.Messages)
	}
}

func TestAIConversationRejectsUnadvertisedTools(t *testing.T) {
	requests := 0
	result, err := runAIConversation(context.Background(), ChatSession{ID: "one", Messages: []ChatMessage{{Role: "user", Content: "hello"}}}, nil, aiConversationHooks{
		request: func(context.Context, []ChatMessage, []AIToolDefinition) (ChatMessage, error) {
			requests++
			if requests == 1 {
				return ChatMessage{Role: "assistant", ToolCalls: []AIToolCall{{ID: "bad", Name: "write_local_setting", Arguments: `{}`}}}, nil
			}
			return ChatMessage{Role: "assistant", Content: "无法执行"}, nil
		},
		write: func(context.Context, AIToolCall) (string, error) { t.Fatal("executed disabled tool"); return "", nil },
	})
	if err != nil || len(result.Messages) != 4 || !strings.Contains(result.Messages[2].Content, "未启用") {
		t.Fatalf("unexpected disabled tool result: %#v %v", result, err)
	}
}

func TestLateAIProgressDoesNotOverwriteNewMessagesOrRecreateDeletedChat(t *testing.T) {
	store, _ := OpenChatStore("")
	session, _ := store.New("session")
	session.Messages = []ChatMessage{{Role: "user", Content: "first"}}
	if err := store.Upsert(session); err != nil {
		t.Fatal(err)
	}
	old := cloneChatSession(session)
	old.Messages = append(old.Messages, ChatMessage{Role: "assistant", Content: "late reply"})
	session.Messages = append(session.Messages, ChatMessage{Role: "user", Content: "new request"})
	if err := store.Upsert(session); err != nil {
		t.Fatal(err)
	}
	if saved, err := saveConversationProgress(store, old); err != nil || saved {
		t.Fatalf("overwrote new request: %t %v", saved, err)
	}
	if err := store.Delete(session.ID); err != nil {
		t.Fatal(err)
	}
	if saved, err := saveConversationProgress(store, old); err != nil || saved {
		t.Fatalf("recreated deleted chat: %t %v", saved, err)
	}
}
