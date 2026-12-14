package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"

	"io"
	"mygo-demo/locales"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
)

const (
	maxChatSessions     = 200
	maxChatHistoryBytes = 64 << 20
)

type ChatSession struct {
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	UpdatedAt time.Time     `json:"updatedAt"`
	Messages  []ChatMessage `json:"messages"`
}

type chatHistoryFile struct {
	Version  int           `json:"version"`
	Sessions []ChatSession `json:"sessions"`
}

// ChatStore is owned by the UI thread. Accessors return deep snapshots so an
// in-flight model request cannot change the history behind the UI's back.
type ChatStore struct {
	path     string
	sessions []ChatSession
	loadErr  error
}

func OpenChatStore(path string) (*ChatStore, error) {
	s := &ChatStore{path: path}
	if path == "" {
		return s, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		s.loadErr = formatError(locales.LoadChatsError, err)
		return s, s.loadErr
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxChatHistoryBytes+1))
	if err != nil {
		s.loadErr = formatError(locales.LoadChatsError, err)
		return s, s.loadErr
	}
	if len(b) > maxChatHistoryBytes {
		s.loadErr = messageError(locales.HistoryOversize)
		return s, s.loadErr
	}
	var saved chatHistoryFile
	if json.Unmarshal(b, &saved) != nil || saved.Version != 1 {
		s.loadErr = messageError(locales.InvalidHistory)
		return s, s.loadErr
	}
	if len(saved.Sessions) > maxChatSessions {
		s.loadErr = messageError(locales.TooManyChats)
		return s, s.loadErr
	}
	seen := make(map[string]bool)
	for _, session := range saved.Sessions {
		if session.ID == "" || seen[session.ID] {
			s.loadErr = messageError(locales.InvalidChatRecord)
			return s, s.loadErr
		}
		seen[session.ID] = true
	}
	s.sessions = saved.Sessions
	return s, nil
}

func cloneChatSession(session ChatSession) ChatSession {
	session.Messages = slices.Clone(session.Messages)
	for i := range session.Messages {
		session.Messages[i].ToolCalls = slices.Clone(session.Messages[i].ToolCalls)
	}
	return session
}
func cloneChatSessions(sessions []ChatSession) []ChatSession {
	out := make([]ChatSession, len(sessions))
	for i, session := range sessions {
		out[i] = cloneChatSession(session)
	}
	return out
}

func (s *ChatStore) List() []ChatSession {
	out := cloneChatSessions(s.sessions)
	slices.SortStableFunc(out, func(a, b ChatSession) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return out
}
func (s *ChatStore) Get(id string) (ChatSession, bool) {
	for _, session := range s.sessions {
		if session.ID == id {
			return cloneChatSession(session), true
		}
	}
	return ChatSession{}, false
}
func (s *ChatStore) New(title string) (ChatSession, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return ChatSession{}, messageError(locales.CreateChatID)
	}
	session := ChatSession{ID: hex.EncodeToString(random[:]), Title: chatTitle(title), UpdatedAt: time.Now()}
	if err := s.Upsert(session); err != nil {
		return ChatSession{}, err
	}
	created, _ := s.Get(session.ID)
	return created, nil
}

func chatTitle(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "新会话"
	}
	r := []rune(text)
	if len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return text
}

func (s *ChatStore) Upsert(session ChatSession) error {
	if session.ID == "" {
		return messageError(locales.MissingChatID)
	}
	session = cloneChatSession(session)
	session.Title = chatTitle(session.Title)
	if session.Title == "新会话" {
		for _, msg := range session.Messages {
			if msg.Role == "user" && strings.TrimSpace(msg.Content) != "" {
				session.Title = chatTitle(msg.Content)
				break
			}
		}
	}
	session.UpdatedAt = time.Now()
	proposed := cloneChatSessions(s.sessions)
	index := slices.IndexFunc(proposed, func(c ChatSession) bool { return c.ID == session.ID })
	if index < 0 {
		if len(proposed) >= maxChatSessions {
			return formatError(locales.ChatLimit, maxChatSessions)
		}
		proposed = append(proposed, session)
	} else {
		proposed[index] = session
	}
	return s.commit(proposed)
}
func (s *ChatStore) Rename(id, title string) error {
	if strings.TrimSpace(title) == "" {
		return messageError(locales.BlankChatTitle)
	}
	session, ok := s.Get(id)
	if !ok {
		return messageError(locales.MissingChat)
	}
	session.Title = chatTitle(title)
	return s.Upsert(session)
}
func (s *ChatStore) Delete(id string) error {
	if _, ok := s.Get(id); !ok {
		return messageError(locales.MissingChat)
	}
	proposed := cloneChatSessions(s.sessions)
	proposed = slices.DeleteFunc(proposed, func(c ChatSession) bool { return c.ID == id })
	return s.commit(proposed)
}
func (s *ChatStore) commit(sessions []ChatSession) error {
	if s.loadErr != nil {
		return s.loadErr
	}
	b, err := json.MarshalIndent(chatHistoryFile{Version: 1, Sessions: sessions}, "", "  ")
	if err != nil {
		return messageError(locales.SaveHistory)
	}
	if len(b) > maxChatHistoryBytes {
		return messageError(locales.HistoryFull)
	}
	if s.path != "" {
		if err := writeChatHistory(s.path, b); err != nil {
			return formatError(locales.SaveChatsError, err)
		}
	}
	s.sessions = sessions
	return nil
}

func writeChatHistory(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".chat-history-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Save only a continuation of the currently saved messages. A late response
// must not recreate a deleted chat or overwrite a newly started request.
func saveConversationProgress(store *ChatStore, next ChatSession) (bool, error) {
	current, ok := store.Get(next.ID)
	if !ok || len(current.Messages) > len(next.Messages) {
		return false, nil
	}
	if !reflect.DeepEqual(current.Messages, next.Messages[:len(current.Messages)]) {
		return false, nil
	}
	next.Title = current.Title
	if err := store.Upsert(next); err != nil {
		return false, err
	}
	return true, nil
}
