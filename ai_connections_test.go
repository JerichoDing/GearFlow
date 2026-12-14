package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestDiscoverProviderModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/gateway/v1/models" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("incorrect discovery request: %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"z"},{"id":"a"},{"id":"z"},{"id":""}]}`))
	}))
	defer server.Close()
	for _, path := range []string{"/gateway/v1/", "/gateway/v1/chat/completions"} {
		models, err := discoverModels(context.Background(), server.URL+path, "test-token")
		if err != nil || !slices.Equal(models, []string{"a", "z"}) {
			t.Fatalf("models %v, error %v", models, err)
		}
	}
}

func TestModelDiscoveryRejectsRedirectsAndErrors(t *testing.T) {
	next := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed redirect") }))
	defer next.Close()
	for _, status := range []int{302, 401, 403, 404, 429, 500, 200} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", next.URL)
			w.WriteHeader(status)
			_, _ = w.Write([]byte("test-secret"))
		}))
		_, err := discoverModels(context.Background(), server.URL, "test-secret")
		server.Close()
		if err == nil || strings.Contains(err.Error(), "test-secret") {
			t.Fatalf("status %d: %v", status, err)
		}
	}
}

func TestProviderSwitchPreservesConnectionsAndIsolatesKeys(t *testing.T) {
	v := defaultSettings()
	v.AIBaseURL, v.AIModel = "https://example.test/v1", "old-model"
	_, p, _ := settingsDraftFixture(t, v)
	if p.provider.Peek() != "custom" || p.hasChanges() {
		t.Fatal("legacy custom profile changed on open")
	}
	p.key.Set("custom-test-key")
	p.selectProvider("Ollama")
	if p.url.Peek() != providerURLs["Ollama"] || p.model.Peek() != "" || p.key.Peek() != "" {
		t.Fatal("leaked old provider fields")
	}
	p.model.Set("local-model")
	p.selectProvider("custom")
	if p.key.Peek() != "custom-test-key" || p.model.Peek() != "old-model" {
		t.Fatal("lost custom draft")
	}
	draft, err := p.draftSettings()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err = writeSettings(path, draft); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "custom-test-key") {
		t.Fatal("settings file contains a credential or cannot be read")
	}
	stored, err := readSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	_, reopened, _ := settingsDraftFixture(t, stored)
	reopened.selectProvider("Ollama")
	if reopened.url.Peek() != providerURLs["Ollama"] || reopened.model.Peek() != "local-model" {
		t.Fatal("lost inactive provider after restarting")
	}
}

type testKeyStore map[string][]byte

func (s testKeyStore) Get(k string) ([]byte, error) {
	if v, ok := s[k]; ok {
		return v, nil
	}
	return nil, mygo.ErrSecretNotFound
}
func (s testKeyStore) Set(k string, v []byte) error { s[k] = v; return nil }
func (s testKeyStore) Delete(k string) error        { delete(s, k); return nil }
func TestProviderKeysRollBackTogetherWithShortcuts(t *testing.T) {
	store := testKeyStore{"first": []byte("before")}
	keys := map[string]string{"first": "changed", "second": "created"}
	blocked := errors.New("shortcut unavailable")
	if err := saveAIKeys(store, keys, func() error { return blocked }); !errors.Is(err, blocked) || string(store["first"]) != "before" || len(store) != 1 {
		t.Fatal("failed settings save changed credentials")
	}
	if err := saveAIKeys(store, keys, func() error { return nil }); err != nil || string(store["first"]) != "changed" || string(store["second"]) != "created" {
		t.Fatal("provider keys not saved")
	}
}
