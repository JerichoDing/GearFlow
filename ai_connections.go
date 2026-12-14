package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"mygo-demo/locales"
)

// AIBaseURL and AIModel remain the active connection for older settings files.
// Only inactive connections are kept here. Credentials stay in the system store.
type aiConnection struct {
	BaseURL string `json:"baseURL"`
	Model   string `json:"model,omitempty"`
}

var providerURLs = map[string]string{
	"OpenAI":     "https://api.openai.com/v1",
	"OpenRouter": "https://openrouter.ai/api/v1",
	"Ollama":     "http://localhost:11434/v1",
}

func providerForURL(base string) string {
	for id, url := range providerURLs {
		if strings.TrimRight(strings.TrimSpace(base), "/") == url {
			return id
		}
	}
	return "custom"
}

func providerName(id string) string {
	if id == "custom" {
		return locales.CustomProvider()
	}
	return id
}

func (p *settingsPanel) selectProvider(id string) {
	old := p.provider.Peek()
	if id == old {
		return
	}
	connections := maps.Clone(p.connections)
	if connections == nil {
		connections = make(map[string]aiConnection)
	}
	current := aiConnection{strings.TrimRight(strings.TrimSpace(p.url.Peek()), "/"), strings.TrimSpace(p.model.Peek())}
	if current.BaseURL != "" {
		if _, err := aiEndpoint(current.BaseURL); err != nil {
			p.modelStatus.Show(err.Error)
			return
		}
	}
	if current.BaseURL != providerURLs[old] || current.Model != "" {
		connections[old] = current
	}
	next := connections[id]
	delete(connections, id)
	if len(connections) == 0 {
		connections = nil
	}
	p.connections = connections
	if base, preset := providerURLs[id]; preset {
		next.BaseURL = base
	}
	if key := strings.TrimSpace(p.key.Peek()); key != "" && current.BaseURL != "" {
		p.pendingKeys[aiSecretKey(current.BaseURL)] = key
	}
	nextSecret := aiSecretKey(next.BaseURL)
	p.resetModelLookup()
	p.key.Set(p.pendingKeys[nextSecret])
	delete(p.pendingKeys, nextSecret)
	p.provider.Set(id)
	p.url.Set(next.BaseURL)
	p.model.Set(next.Model)
}

func (p *settingsPanel) connectionFields() {
	settingsField(locales.ServiceProvider(), func() {
		ui.ButtonBase().Label(locales.ServiceProvider()).Style(s.Height(34), s.Padding(0, 10), s.Gap(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6)).Menu(func(m *ui.Menu) {
			for _, id := range []string{"OpenAI", "OpenRouter", "Ollama", "custom"} {
				m.Item(providerName(id)).Radio(p.provider.Peek() == id).OnClick(func() { p.selectProvider(id) })
			}
		}).Children(func() {
			ui.Text(func() string { return providerName(p.provider.Get()) })
			icon("chevron-down", 12)
		})
	})
	settingsField(locales.Endpoint(), func() {
		ui.TextInput(p.url).Placeholder("https://api.example.com/v1").
			ReadOnly(func() bool { return p.provider.Get() != "custom" }).OnChange(func() {
			p.key.Set("")
			p.resetModelLookup()
		}).Label(locales.Endpoint()).Style(s.Height(34))
	})
	settingsField("API Key", func() {
		ui.TextInput(p.key).Password(true).Placeholder(locales.KeepKey()).Label("API Key").OnChange(p.resetModelLookup).Style(s.Height(34))
	})
	settingsField(locales.DefaultModel(), func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Autocomplete(p.model, p.models).Placeholder(locales.ModelPlaceholder()).Label(locales.DefaultModel()).Style(s.Height(34), s.Grow(1), s.MinWidth(0))
			ui.Show(func() bool { return len(p.models.Get()) > 0 }, func() {
				ui.ButtonBase().Label(locales.AvailableModels()).Tooltip(locales.AvailableModels()).Style(s.Height(32), s.Padding(0, 8)).Menu(func(m *ui.Menu) {
					for _, id := range p.models.Peek() {
						m.Item(id).Radio(p.model.Peek() == id).OnClick(func() { p.model.Set(id) })
					}
				}).Children(func() { icon("chevron-down", 12) })
			})
			iconButton("link", locales.TestConnection(), func() { p.lookup(true) }).Tooltip(locales.TestModelHint()).Disabled(func() bool { return p.loadingModels.Get() || p.model.Get() == "" })
			actionButton("", locales.FetchModels(), false, p.fetchModels).Disabled(func() bool { return p.loadingModels.Get() || strings.TrimSpace(p.url.Get()) == "" })
		})
	})
	ui.Show(func() bool { return p.modelStatus.Get() != "" }, func() {
		ui.Text(p.modelStatus.Get).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
	})
}

func (p *settingsPanel) resetModelLookup() {
	if p.cancelModels != nil {
		p.cancelModels()
		p.cancelModels = nil
	}
	p.models.Set(nil)
	p.loadingModels.Set(false)
	p.modelStatus.Set("")
}

func (p *settingsPanel) fetchModels() { p.lookup(false) }
func (p *settingsPanel) lookup(test bool) {
	model := p.model.Peek()
	base, key := strings.TrimSpace(p.url.Peek()), strings.TrimSpace(p.key.Peek())
	if _, err := aiEndpoint(base); err != nil {
		p.modelStatus.Show(err.Error)
		return
	}
	p.resetModelLookup()
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelModels = cancel
	p.loadingModels.Set(true)
	if test {
		p.modelStatus.Show(locales.Requesting)
	} else {
		p.modelStatus.Show(locales.FetchingModels)
	}
	go func() {
		request, stop := context.WithTimeout(ctx, 12*time.Second)
		defer stop()
		var err error
		if key == "" {
			var saved []byte
			saved, err = credentialStore().Get(aiSecretKey(base))
			if err == nil {
				key = string(saved)
			} else if errors.Is(err, mygo.ErrSecretNotFound) {
				err = nil
			} else {
				err = messageError(locales.CredentialAccessError)
			}
		}
		var models []string
		if err == nil {
			if test {
				_, err = requestAI(request, AIConfig{BaseURL: base, Model: model, APIKey: key}, []ChatMessage{{Role: "user", Content: "Reply with OK."}}, nil)
			} else {
				models, err = discoverModels(request, base, key)
			}
		}
		p.window.Update(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			p.cancelModels = nil
			p.loadingModels.Set(false)
			if test {
				if p.model.Peek() != model {
					p.modelStatus.Set("")
				} else if err != nil {
					p.modelStatus.Show(err.Error)
				} else {
					p.modelStatus.Show(locales.ConnectionOK)
				}
				return
			}
			if err != nil {
				p.modelStatus.Show(func() string { return err.Error() + " " + locales.ManualModelHint() })
				return
			}
			p.models.Set(models)
			if len(models) == 0 {
				p.modelStatus.Show(locales.NoModels)
			} else {
				p.modelStatus.Show(func() string { return locales.ModelsAvailable(len(models)) })
			}
		})
	}()
}

func discoverModels(ctx context.Context, base, key string) ([]string, error) {
	endpoint, err := aiEndpoint(base)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(endpoint, "/chat/completions")+"/models", nil)
	if err != nil {
		return nil, messageError(locales.CreateRequest)
	}
	req.Header.Set("Accept", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := aiHTTPClient.Do(req)
	if err != nil {
		return nil, messageError(locales.ConnectFailure)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, messageError(locales.AccessDenied)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, formatError(locales.ProviderStatus, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAIResponseBytes+1))
	if err != nil {
		return nil, messageError(locales.ReadResponse)
	}
	if len(body) > maxAIResponseBytes {
		return nil, messageError(locales.ResponseTooLarge)
	}
	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &result) != nil || result.Data == nil {
		return nil, messageError(locales.InvalidResponse)
	}
	var models []string
	for _, item := range result.Data {
		if id := strings.TrimSpace(item.ID); id != "" {
			models = append(models, id)
		}
	}
	slices.Sort(models)
	return slices.Compact(models), nil
}

type aiKeyStore interface {
	Get(string) ([]byte, error)
	Set(string, []byte) error
	Delete(string) error
}

// An edit can cover multiple providers. Restore previous credentials if
// any key write, shortcut registration or settings write fails.
func saveAIKeys(store aiKeyStore, keys map[string]string, apply func() error) error {
	type previousKey struct {
		name    string
		value   []byte
		missing bool
	}
	var written []previousKey
	var err error
	for _, name := range slices.Sorted(maps.Keys(keys)) {
		old, readErr := store.Get(name)
		missing := errors.Is(readErr, mygo.ErrSecretNotFound)
		if readErr != nil && !missing {
			err = messageError(func() string { return locales.KeyReadFailure() + readErr.Error() })
			break
		}
		if writeErr := store.Set(name, []byte(keys[name])); writeErr != nil {
			err = messageError(func() string { return locales.KeySaveFailure() + writeErr.Error() })
			break
		}
		written = append(written, previousKey{name, old, missing})
	}
	if err == nil {
		err = apply()
	}
	if err == nil {
		return nil
	}
	for _, old := range written {
		var restore error
		if old.missing {
			restore = store.Delete(old.name)
		} else {
			restore = store.Set(old.name, old.value)
		}
		if restore != nil {
			err = errors.Join(err, messageError(locales.KeyRestoreFailure))
		}
	}
	return err
}
