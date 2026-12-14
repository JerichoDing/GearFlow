package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"mygo-demo/locales"

	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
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
	return requestReply(ctx, cfg, messages, definitions, nil)
}
func requestReply(ctx context.Context, cfg AIConfig, messages []ChatMessage, definitions []AIToolDefinition, update func(string)) (ChatMessage, error) {
	var mode replyMode
	return mode.request(ctx, cfg, messages, definitions, update)
}

// Only remember a compatibility adjustment after a successful response.
// Each option can be dropped once, within the original request deadline.
type replyMode struct{ noStream, noTools bool }

type optionRejected struct {
	option string
	status int
}

func (e optionRejected) Error() string { return formatError(locales.ChatRejected, e.status).Error() }

var streamWord = regexp.MustCompile(`\bstream(ing)?\b|流式`)
var toolWord = regexp.MustCompile(`\btools?\b|\bfunction[ _-]?calling\b|schema for function\b|工具调用`)
var rejectedWord = regexp.MustCompile(`unsupported|not (supported|allowed|available|permitted)|does(n't| not) support|invalid|unknown (field|parameter)|not support|不支持|无效`)

// Never return the response body, which may contain user text or credentials.
// Prefer a structured parameter over guesses from the service's description.
func rejectedOption(body []byte) string {
	var envelope struct {
		Error struct{ Param, Message, Code string }
	}
	text := strings.ToLower(string(body))
	if json.Unmarshal(body, &envelope) == nil && envelope.Error.Message+envelope.Error.Param+envelope.Error.Code != "" {
		param := strings.ToLower(envelope.Error.Param)
		switch {
		case param == "stream":
			return "stream"
		case param == "tools" || strings.HasPrefix(param, "tools[") || strings.HasPrefix(param, "tools."):
			return "tools"
		case param != "":
			return ""
		}
		text = strings.ToLower(envelope.Error.Message + " " + strings.ReplaceAll(envelope.Error.Code, "_", " "))
	}
	if !rejectedWord.MatchString(text) || strings.Contains(text, "tool_call_id") || strings.Contains(text, "tool_calls") {
		return ""
	}
	if streamWord.MatchString(text) {
		return "stream"
	}
	if toolWord.MatchString(text) {
		return "tools"
	}
	return ""
}

func (mode *replyMode) request(ctx context.Context, cfg AIConfig, messages []ChatMessage, definitions []AIToolDefinition, update func(string)) (ChatMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, aiRequestTimeout)
	defer cancel()
	next := *mode
	for {
		if err := ctx.Err(); err != nil {
			return ChatMessage{}, err
		}
		if next.noStream {
			update = nil
		}
		if next.noTools {
			definitions = nil
		}
		reply, err := requestOnce(ctx, cfg, messages, definitions, update)
		if err == nil {
			if len(definitions) == 0 && len(reply.ToolCalls) > 0 {
				return ChatMessage{}, messageError(locales.UnsupportedTool)
			}
			*mode = next
			return reply, nil
		}
		rejection, ok := err.(optionRejected)
		switch {
		case ok && rejection.option == "stream" && update != nil:
			next.noStream = true
		case ok && rejection.option == "tools" && len(definitions) > 0:
			next.noTools = true
		default:
			return ChatMessage{}, err
		}
	}
}

func requestOnce(ctx context.Context, cfg AIConfig, messages []ChatMessage, definitions []AIToolDefinition, update func(string)) (ChatMessage, error) {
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
		Stream   bool            `json:"stream,omitempty"`
	}{cfg.Model, wire, tools, update != nil})
	if err != nil {
		return ChatMessage{}, messageError(locales.EncodeRequest)
	}
	if len(body) > maxAIRequestBytes {
		return ChatMessage{}, messageError(locales.ConversationTooLong)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return ChatMessage{}, messageError(locales.CreateRequest)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if update != nil {
		req.Header.Set("Accept", "text/event-stream, application/json")
	}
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
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return ChatMessage{}, optionRejected{option: rejectedOption(b), status: resp.StatusCode}
	}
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
	if strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		reply, err := readStream(resp.Body, update)
		if ctx.Err() != nil {
			return ChatMessage{}, ctx.Err()
		}
		return reply, err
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
	return validateAnswer(choice.Message, choice.FinishReason)
}
func validateAnswer(msg aiWireMessage, finish string) (ChatMessage, error) {
	if finish == "content_filter" {
		return ChatMessage{}, messageError(locales.NoResponse)
	}
	if msg.Role != "assistant" {
		return ChatMessage{}, messageError(locales.InvalidReplyRole)
	}
	answer := ChatMessage{Role: "assistant"}
	if msg.Content != nil {
		answer.Content = *msg.Content
	}
	if len(msg.ToolCalls) > 16 {
		return ChatMessage{}, messageError(locales.TooManyTools)
	}
	seen := make(map[string]bool)
	for _, call := range msg.ToolCalls {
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

// A partial stream is display-only. Only a complete, validated message may
// enter history or trigger a tool. Tool arguments often span many events.
func readStream(body io.Reader, update func(string)) (ChatMessage, error) {
	reader := &io.LimitedReader{R: body, N: maxAIResponseBytes + 1}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(nil, maxAIResponseBytes+1)
	var text strings.Builder
	var args [16]strings.Builder
	msg := aiWireMessage{Role: "assistant"}
	var last time.Time
	finish := ""
	done := false
	for scanner.Scan() {
		if reader.N <= 0 {
			return ChatMessage{}, messageError(locales.ResponseTooLarge)
		}
		line, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "[DONE]" {
			done = true
			break
		}
		if line == "" {
			continue
		}
		var chunk struct {
			Error   json.RawMessage `json:"error"`
			Choices []struct {
				Index  int
				Finish string `json:"finish_reason"`
				Delta  struct {
					Role, Content string
					Calls         []struct {
						Index    int
						ID, Type string
						Function aiWireFunction
					} `json:"tool_calls"`
				}
			}
		}
		if json.Unmarshal([]byte(line), &chunk) != nil || len(chunk.Error) > 0 {
			return ChatMessage{}, messageError(locales.InvalidResponse)
		}
		for _, choice := range chunk.Choices {
			if choice.Index != 0 {
				continue
			}
			d := choice.Delta
			if d.Role != "" && d.Role != "assistant" {
				return ChatMessage{}, messageError(locales.InvalidReplyRole)
			}
			if choice.Finish != "" {
				finish = choice.Finish
			}
			if d.Content != "" {
				text.WriteString(d.Content)
				if update != nil && time.Since(last) >= 40*time.Millisecond {
					update(text.String())
					last = time.Now()
				}
			}
			for _, part := range d.Calls {
				i := part.Index
				if i < 0 || i >= len(args) {
					return ChatMessage{}, messageError(locales.TooManyTools)
				}
				for len(msg.ToolCalls) <= i {
					msg.ToolCalls = append(msg.ToolCalls, aiWireTool{})
				}
				c := &msg.ToolCalls[i]
				if part.ID != "" {
					c.ID = part.ID
				}
				if part.Type != "" {
					c.Type = part.Type
				}
				if len(c.Function.Name)+len(part.Function.Name) > 1024 {
					return ChatMessage{}, messageError(locales.InvalidToolCall)
				}
				c.Function.Name += part.Function.Name
				args[i].WriteString(part.Function.Arguments)
			}
		}
	}
	if reader.N <= 0 {
		return ChatMessage{}, messageError(locales.ResponseTooLarge)
	}
	if scanner.Err() != nil || (!done && finish == "") {
		return ChatMessage{}, messageError(locales.ReadResponse)
	}
	if len(msg.ToolCalls) > 0 && finish != "tool_calls" {
		return ChatMessage{}, messageError(locales.InvalidToolCall)
	}
	for i := range msg.ToolCalls {
		msg.ToolCalls[i].Function.Arguments = args[i].String()
	}
	content := text.String()
	msg.Content = &content
	return validateAnswer(msg, finish)
}
