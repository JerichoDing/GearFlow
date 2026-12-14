package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestChatHistoryLifecycleAndSnapshots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "GearSys", "chats.json")
	store, err := OpenChatStore(path)
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.New("")
	if err != nil {
		t.Fatal(err)
	}
	first.Messages = []ChatMessage{{Role: "user", Content: "查询本机外观设置"}, {Role: "assistant", ToolCalls: []AIToolCall{{ID: "one", Name: "read_local_setting", Arguments: `{}`}}}}
	if err := store.Upsert(first); err != nil {
		t.Fatal(err)
	}
	first.Messages[0].Content = "changed outside store"
	first.Messages[1].ToolCalls[0].Name = "changed outside store"
	got, ok := store.Get(first.ID)
	if !ok || got.Title != "查询本机外观设置" || got.Messages[0].Content != "查询本机外观设置" || got.Messages[1].ToolCalls[0].Name != "read_local_setting" {
		t.Fatalf("store alias or bad auto title: %#v", got)
	}
	listed := store.List()
	listed[0].Messages[0].Content = "changed snapshot"
	got, _ = store.Get(first.ID)
	if got.Messages[0].Content != "查询本机外观设置" {
		t.Fatal("List exposed live messages")
	}
	second, err := store.New("另一个会话")
	if err != nil {
		t.Fatal(err)
	}
	if len(store.List()) != 2 || store.List()[0].ID != second.ID {
		t.Fatal("newest conversation should be listed first")
	}
	if err := store.Rename(first.ID, "  外观\n配置  "); err != nil {
		t.Fatal(err)
	}
	if got, _ = store.Get(first.ID); got.Title != "外观 配置" {
		t.Fatalf("rename: %q", got.Title)
	}
	reopened, err := OpenChatStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got, ok = reopened.Get(first.ID)
	if !ok || got.Title != "外观 配置" || len(got.Messages) != 2 || got.Messages[1].ToolCalls[0].ID != "one" {
		t.Fatalf("lost persisted conversation: %#v", got)
	}
	info, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("history permissions: %v, %v", info, err)
	}
	if err := reopened.Delete(first.ID); err != nil {
		t.Fatal(err)
	}
	reopened, err = OpenChatStore(path)
	if err != nil || len(reopened.List()) != 1 || reopened.List()[0].ID != second.ID {
		t.Fatalf("delete did not persist: %v", err)
	}
}

func TestChatHistoryPreservesCorruptFileAndFailedSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chats.json")
	original := []byte("invalid-history")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenChatStore(path)
	if err == nil {
		t.Fatal("corrupt history was silently accepted")
	}
	if _, err := store.New("test"); err == nil {
		t.Fatal("corrupt history was overwritten")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(original) {
		t.Fatal("corrupt history was not preserved")
	}
	memory, _ := OpenChatStore("")
	first, _ := memory.New("before")
	memory.path = t.TempDir() // A directory cannot be replaced with a history file.
	if err := memory.Rename(first.ID, "after"); err == nil {
		t.Fatal("save should fail")
	}
	if got, _ := memory.Get(first.ID); got.Title != "before" {
		t.Fatal("failed save mutated in-memory history")
	}
}

func TestChatHistoryTitleAndMissingSession(t *testing.T) {
	if got := chatTitle(strings.Repeat("中", 100)); len([]rune(got)) != 61 {
		t.Fatalf("UTF-8 title was not bounded: %q", got)
	}
	store, _ := OpenChatStore("")
	if err := store.Rename("missing", "x"); err == nil {
		t.Fatal("renamed missing session")
	}
	if err := store.Delete("missing"); err == nil {
		t.Fatal("deleted missing session")
	}
}
