package main

import (
	"bytes"
	"context"
	"encoding/json"
	"mygo-demo/locales"

	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AIConfig is supplied by settings. APIKey never belongs in a chat history.
type AIConfig struct {
	BaseURL string
	Model   string
	APIKey  string
}

type ChatMessage struct {
	Role       string       `json:"role"`
	Content    string       `json:"content,omitempty"`
	ToolCalls  []AIToolCall `json:"toolCalls,omitempty"`
	ToolCallID string       `json:"toolCallID,omitempty"`
}

type AIToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type AIToolDefinition struct {
	Name        string
	Description string
	Parameters  map[string]any
}

const (
	maxAIRequestBytes  = 8 << 20
	maxAIResponseBytes = 4 << 20
	aiRequestTimeout   = 2 * time.Minute
)

type aiWireFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
	Arguments   string         `json:"arguments,omitempty"`
}
type aiWireTool struct {
	ID       string         `json:"id,omitempty"`
	Type     string         `json:"type"`
	Function aiWireFunction `json:"function"`
}
type aiWireMessage struct {
	Role       string       `json:"role"`
	Content    *string      `json:"content,omitempty"`
	ToolCalls  []aiWireTool `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

// aiEndpoint accepts an OpenAI-compatible base URL, including Ollama's local
// /v1 endpoint. Credentials cannot be embedded in a URL or sent over remote HTTP.
func aiEndpoint(base string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", messageError(locales.InvalidApiURL)
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		local := strings.EqualFold(u.Hostname(), "localhost") || (ip != nil && ip.IsLoopback())
		if u.Scheme != "http" || !local {
			return "", messageError(locales.HttpsRequired)
		}
	}
	path := strings.TrimRight(u.Path, "/")
	if path == "" {
		path = "/v1"
	}
	if !strings.HasSuffix(path, "/chat/completions") {
		path += "/chat/completions"
	}
	u.Path, u.RawPath = path, ""
	return u.String(), nil
}

var aiHTTPClient = &http.Client{Timeout: aiRequestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// requestAI performs one round only. The caller owns the tool-execution and
// confirmation loop; a model response itself can never perform a local action.
func requestAI(ctx context.Context, cfg AIConfig, messages []ChatMessage, definitions []AIToolDefinition) (ChatMessage, error) {
	endpoint, err := aiEndpoint(cfg.BaseURL)
	if err != nil {
		return ChatMessage{}, err
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return ChatMessage{}, messageError(locales.MissingModel)
	}
	if len(messages) == 0 {
		return ChatMessage{}, messageError(locales.MissingMessage)
	}
	wire := make([]aiWireMessage, 0, len(messages))
	for _, msg := range messages {
		switch msg.Role {
		case "system", "developer", "user", "assistant", "tool":
		default:
			return ChatMessage{}, messageError(locales.InvalidHistoryRole)
		}
		w := aiWireMessage{Role: msg.Role, ToolCallID: msg.ToolCallID}
		if msg.Content != "" || len(msg.ToolCalls) == 0 {
			content := msg.Content
			w.Content = &content
		}
		for _, call := range msg.ToolCalls {
			w.ToolCalls = append(w.ToolCalls, aiWireTool{ID: call.ID, Type: "function", Function: aiWireFunction{Name: call.Name, Arguments: call.Arguments}})
		}
		wire = append(wire, w)
	}
	var tools []aiWireTool
	for _, d := range definitions {
		tools = append(tools, aiWireTool{Type: "function", Function: aiWireFunction{Name: d.Name, Description: d.Description, Parameters: d.Parameters}})
	}
	body, err := json.Marshal(struct {
		Model    string          `json:"model"`
		Messages []aiWireMessage `json:"messages"`
		Tools    []aiWireTool    `json:"tools,omitempty"`
		Stream   bool            `json:"stream"`
	}{cfg.Model, wire, tools, false})
	if err != nil {
		return ChatMessage{}, messageError(locales.EncodeRequest)
	}
	if len(body) > maxAIRequestBytes {
		return ChatMessage{}, messageError(locales.ConversationTooLong)
	}
	ctx, cancel := context.WithTimeout(ctx, aiRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return ChatMessage{}, messageError(locales.CreateRequest)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	// Do not follow redirects: a configured endpoint must not forward a chat
	// or its bearer credential to an unreviewed host.
	resp, err := aiHTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ChatMessage{}, ctx.Err()
		}
		return ChatMessage{}, messageError(locales.ConnectFailure)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Error bodies can echo prompts or credentials. Give actionable status
		// guidance without logging or displaying the server's arbitrary text.
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return ChatMessage{}, messageError(locales.AccessDenied)
		case http.StatusTooManyRequests:
			return ChatMessage{}, messageError(locales.RateLimited)
		case http.StatusNotFound:
			return ChatMessage{}, messageError(locales.ModelNotFound)
		default:
			return ChatMessage{}, formatError(locales.ProviderStatus, resp.StatusCode)
		}
	}
	response, err := io.ReadAll(io.LimitReader(resp.Body, maxAIResponseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return ChatMessage{}, ctx.Err()
		}
		return ChatMessage{}, messageError(locales.ReadResponse)
	}
	if len(response) > maxAIResponseBytes {
		return ChatMessage{}, messageError(locales.ResponseTooLarge)
	}
	var result struct {
		Choices []struct {
			Message      aiWireMessage `json:"message"`
			FinishReason string        `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(response, &result) != nil || len(result.Choices) == 0 {
		return ChatMessage{}, messageError(locales.InvalidResponse)
	}
	choice := result.Choices[0]
	if choice.FinishReason == "content_filter" {
		return ChatMessage{}, messageError(locales.NoResponse)
	}
	if choice.Message.Role != "assistant" {
		return ChatMessage{}, messageError(locales.InvalidReplyRole)
	}
	answer := ChatMessage{Role: "assistant"}
	if choice.Message.Content != nil {
		answer.Content = *choice.Message.Content
	}
	if len(choice.Message.ToolCalls) > 16 {
		return ChatMessage{}, messageError(locales.TooManyTools)
	}
	seen := make(map[string]bool)
	for _, call := range choice.Message.ToolCalls {
		if call.Type != "function" || call.ID == "" || call.Function.Name == "" || seen[call.ID] || !json.Valid([]byte(call.Function.Arguments)) {
			return ChatMessage{}, messageError(locales.InvalidToolCall)
		}
		seen[call.ID] = true
		answer.ToolCalls = append(answer.ToolCalls, AIToolCall{ID: call.ID, Name: call.Function.Name, Arguments: call.Function.Arguments})
	}
	if strings.TrimSpace(answer.Content) == "" && len(answer.ToolCalls) == 0 {
		return ChatMessage{}, messageError(locales.EmptyReply)
	}
	return answer, nil
}
