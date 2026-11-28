package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hszjj221/gg/internal/agent"
	"github.com/hszjj221/gg/internal/runlog"
)

const (
	// maxRetries bounds the retry budget: 1 initial attempt + 2 retries.
	maxRetries = 2
	// retryBaseDelay is the backoff base; the actual delay is
	// base*2^attempt with full jitter, so concurrent clients don't
	// synchronize their retries into a thundering herd.
	retryBaseDelay = 250 * time.Millisecond
	retryMaxDelay  = 8 * time.Second
	// maxRetryAfter caps a server-sent Retry-After so a misbehaving
	// endpoint can't park the client indefinitely.
	maxRetryAfter = 60 * time.Second
)

// Compat declares known protocol quirks of the remote endpoint. When a
// quirk is set, the client sends the right request shape on the first
// attempt; when unset, the client probes the provider and falls back
// after a failed request, as before.
type Compat struct {
	// NoStreamUsage omits stream_options.include_usage.
	NoStreamUsage bool
	// CompletionTokens sends max_completion_tokens instead of max_tokens.
	CompletionTokens bool
}

type Config struct {
	APIKey     string
	BaseURL    string
	Model      string
	Compat     Compat
	HTTPClient *http.Client
}

type Client struct {
	apiKey  string
	baseURL string
	model   string
	compat  Compat
	http    *http.Client
}

func NewClient(config Config) *Client {
	httpClient := config.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Minute}
	}
	return &Client{
		apiKey:  config.APIKey,
		baseURL: strings.TrimRight(config.BaseURL, "/"),
		model:   config.Model,
		compat:  config.Compat,
		http:    httpClient,
	}
}

func (c *Client) Complete(ctx context.Context, req agent.Request, onEvent func(agent.Event)) (result agent.AssistantMessage, finalErr error) {
	logger := runlog.Logger(ctx, slog.Default())
	attempts, retries, compatibilityRetries := 0, 0, 0
	returned := false
	defer func() {
		outcome := "panic"
		if returned {
			outcome = runlog.Outcome(finalErr)
		}
		logger.DebugContext(ctx, "provider attempts finished", "attempts", attempts, "retries", retries, "compatibilityRetries", compatibilityRetries, "outcome", outcome, "errorType", fmt.Sprintf("%T", finalErr), "httpStatus", errorStatus(finalErr))
	}()
	includeUsage := !c.compat.NoStreamUsage
	completionLimit := c.compat.CompletionTokens
	for attempt := 0; ; {
		attempts++
		reply, err := c.complete(ctx, req, onEvent, includeUsage, completionLimit)
		if isUnsupportedUsageError(err) && includeUsage {
			includeUsage = false
			compatibilityRetries++
			logger.DebugContext(ctx, "provider compatibility fallback", "fallback", "stream_usage", "attempt", attempts)
			continue
		}
		var apiErr apiError
		if !completionLimit && req.MaxOutputTokens > 0 && errors.As(err, &apiErr) && apiErr.statusCode == http.StatusBadRequest && strings.Contains(apiErr.body, "max_tokens") && strings.Contains(apiErr.body, "max_completion_tokens") {
			completionLimit = true
			compatibilityRetries++
			logger.DebugContext(ctx, "provider compatibility fallback", "fallback", "completion_tokens", "attempt", attempts)
			continue
		}
		if err == nil {
			returned = true
			return reply, nil
		}
		if attempt >= maxRetries || !isRetryableError(err) {
			returned = true
			return reply, err
		}
		delay := retryDelay(attempt, err)
		logger.DebugContext(ctx, "provider retry scheduled", "attempt", attempts, "retry", attempt+1, "delayMs", float64(delay.Microseconds())/1000, "httpStatus", errorStatus(err), "errorType", fmt.Sprintf("%T", err))
		if err := sleepContext(ctx, delay); err != nil {
			returned = true
			return agent.AssistantMessage{}, err
		}
		attempt++
		retries++
	}
}

func errorStatus(err error) int {
	var apiErr apiError
	if errors.As(err, &apiErr) {
		return apiErr.statusCode
	}
	return 0
}

func (c *Client) complete(ctx context.Context, req agent.Request, onEvent func(agent.Event), includeUsage, completionLimit bool) (agent.AssistantMessage, error) {
	if c.apiKey == "" {
		return agent.AssistantMessage{}, fmt.Errorf("missing API key: set OPENAI_API_KEY or pass --api-key")
	}
	if c.baseURL == "" {
		return agent.AssistantMessage{}, fmt.Errorf("missing base URL")
	}
	payload := c.requestPayload(req, includeUsage)
	if completionLimit && req.MaxOutputTokens > 0 {
		delete(payload, "max_tokens")
		payload["max_completion_tokens"] = req.MaxOutputTokens
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return agent.AssistantMessage{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return agent.AssistantMessage{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return agent.AssistantMessage{}, transportError{err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return agent.AssistantMessage{}, apiError{
			statusCode: resp.StatusCode,
			status:     resp.Status,
			body:       strings.TrimSpace(string(data)),
			retryAfter: parseRetryAfter(resp.Header.Get("Retry-After")),
		}
	}
	return parseStream(resp.Body, onEvent)
}

type transportError struct {
	err error
}

func (e transportError) Error() string {
	return e.err.Error()
}

func (e transportError) Unwrap() error {
	return e.err
}

type apiError struct {
	statusCode int
	status     string
	body       string
	// retryAfter is the server's Retry-After instruction, 0 when the
	// header is absent or unparseable.
	retryAfter time.Duration
}

func (e apiError) Error() string {
	return fmt.Sprintf("OpenAI-compatible API returned %s: %s", e.status, e.body)
}

func isUnsupportedUsageError(err error) bool {
	var apiErr apiError
	if !errors.As(err, &apiErr) || apiErr.statusCode != http.StatusBadRequest {
		return false
	}
	body := strings.ToLower(apiErr.body)
	return strings.Contains(body, "stream_options") || strings.Contains(body, "include_usage")
}

func isRetryableError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var apiErr apiError
	if errors.As(err, &apiErr) {
		return apiErr.statusCode == http.StatusTooManyRequests || (apiErr.statusCode >= 500 && apiErr.statusCode <= 599)
	}
	var transportErr transportError
	return errors.As(err, &transportErr)
}

// retryDelay computes how long to wait before retry attempt (0-based).
// A server-sent Retry-After wins, capped so a misbehaving endpoint can't
// park the client; otherwise exponential backoff with full jitter.
func retryDelay(attempt int, err error) time.Duration {
	var apiErr apiError
	if errors.As(err, &apiErr) && apiErr.retryAfter > 0 {
		return min(apiErr.retryAfter, maxRetryAfter)
	}
	backoff := retryBaseDelay << attempt
	if backoff > retryMaxDelay || backoff <= 0 {
		backoff = retryMaxDelay
	}
	return time.Duration(rand.Int64N(int64(backoff) + 1))
}

// parseRetryAfter parses a Retry-After header value: either delta-seconds
// or an HTTP date. Returns 0 when absent, unparseable, or in the past.
func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	digits := strings.TrimPrefix(value, "+")
	if digits != "" && strings.Trim(digits, "0123456789") == "" {
		// The syntax is already checked. ParseUint saturates large integers;
		// clamp again before converting seconds to nanoseconds.
		secs, _ := strconv.ParseUint(digits, 10, 64)
		const maxDurationSeconds = uint64((1<<63 - 1) / time.Second)
		return time.Duration(min(secs, maxDurationSeconds)) * time.Second
	}
	if t, err := http.ParseTime(value); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *Client) requestPayload(req agent.Request, includeUsage bool) map[string]any {
	payload := map[string]any{
		"model":    c.model,
		"messages": chatMessages(req.Messages),
		"stream":   true,
	}
	if req.MaxOutputTokens > 0 {
		payload["max_tokens"] = req.MaxOutputTokens
	}
	if includeUsage {
		payload["stream_options"] = map[string]any{"include_usage": true}
	}
	if len(req.Tools) > 0 {
		payload["tools"] = chatTools(req.Tools)
		payload["tool_choice"] = "auto"
	}
	return payload
}

func chatMessages(messages []agent.Message) []map[string]any {
	out := make([]map[string]any, 0, len(messages))
	for _, msg := range messages {
		msg.Content = agent.MessageText(msg)
		item := map[string]any{"role": string(msg.Role)}
		switch msg.Role {
		case agent.RoleTool:
			item["tool_call_id"] = msg.ToolCallID
			item["content"] = msg.Content
		case agent.RoleAssistant:
			item["content"] = msg.Content
			if msg.Reasoning != "" {
				item["reasoning_content"] = msg.Reasoning
			}
			if len(msg.ToolCalls) > 0 {
				item["tool_calls"] = outboundToolCalls(msg.ToolCalls)
			}
		default:
			item["content"] = msg.Content
		}
		out = append(out, item)
	}
	return out
}

func outboundToolCalls(calls []agent.ToolCall) []map[string]any {
	out := make([]map[string]any, 0, len(calls))
	for _, call := range calls {
		out = append(out, map[string]any{
			"id":   call.ID,
			"type": "function",
			"function": map[string]any{
				"name":      call.Name,
				"arguments": string(call.Arguments),
			},
		})
	}
	return out
}

func chatTools(defs []agent.ToolDefinition) []map[string]any {
	out := make([]map[string]any, 0, len(defs))
	for _, def := range defs {
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        def.Name,
				"description": def.Description,
				"parameters":  def.Parameters,
			},
		})
	}
	return out
}

type streamChunk struct {
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Choices []struct {
		Delta struct {
			Content          string          `json:"content"`
			ReasoningContent string          `json:"reasoning_content"`
			ToolCalls        []deltaToolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage openAIUsage `json:"usage"`
}

type openAIUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func (u openAIUsage) agentUsage() agent.Usage {
	return agent.Usage{
		PromptTokens:     u.PromptTokens,
		CompletionTokens: u.CompletionTokens,
		TotalTokens:      u.TotalTokens,
	}
}

type deltaToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type toolCallBuilder struct {
	id   string
	name string
	args strings.Builder
}

func parseStream(r io.Reader, onEvent func(agent.Event)) (result agent.AssistantMessage, streamErr error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	var text strings.Builder
	var reasoning strings.Builder
	toolCalls := map[int]*toolCallBuilder{}
	finishReason := ""
	var usage agent.Usage
	done := false
	defer func() {
		if streamErr != nil {
			result = agent.AssistantMessage{Message: agent.Message{Role: agent.RoleAssistant, Content: text.String()}, StopReason: agent.StopReasonError, Error: streamErr.Error(), Usage: usage}
			if finishReason == "length" {
				result.StopReason = agent.StopReasonMaxTokens
			}
		}
	}()

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return agent.AssistantMessage{}, err
		}
		if chunk.Error != nil {
			return agent.AssistantMessage{}, fmt.Errorf("model stream error: %s", chunk.Error.Message)
		}
		if chunk.Usage.TotalTokens != 0 || chunk.Usage.PromptTokens != 0 || chunk.Usage.CompletionTokens != 0 {
			usage = chunk.Usage.agentUsage()
		}
		for _, choice := range chunk.Choices {
			if choice.Delta.Content != "" {
				text.WriteString(choice.Delta.Content)
				if onEvent != nil {
					onEvent(agent.Event{Type: agent.EventTextDelta, Text: choice.Delta.Content})
				}
			}
			if choice.Delta.ReasoningContent != "" {
				reasoning.WriteString(choice.Delta.ReasoningContent)
				if onEvent != nil {
					onEvent(agent.Event{Type: agent.EventThinkingDelta, Text: choice.Delta.ReasoningContent})
				}
			}
			for _, tc := range choice.Delta.ToolCalls {
				builder := toolCalls[tc.Index]
				if builder == nil {
					builder = &toolCallBuilder{}
					toolCalls[tc.Index] = builder
				}
				if tc.ID != "" {
					builder.id = tc.ID
				}
				if tc.Function.Name != "" {
					builder.name = tc.Function.Name
				}
				if tc.Function.Arguments != "" {
					builder.args.WriteString(tc.Function.Arguments)
				}
			}
			if choice.FinishReason != "" {
				finishReason = choice.FinishReason
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return agent.AssistantMessage{}, err
	}
	if !done && finishReason == "" {
		return agent.AssistantMessage{}, fmt.Errorf("model stream interrupted: %w", io.ErrUnexpectedEOF)
	}
	switch finishReason {
	case "", "stop", "tool_calls":
	case "length":
		return agent.AssistantMessage{}, fmt.Errorf("model output reached its token limit; response is incomplete")
	default:
		return agent.AssistantMessage{}, fmt.Errorf("model response ended with %q", finishReason)
	}

	content := text.String()
	msg := agent.AssistantMessage{
		Message: agent.Message{
			Role:      agent.RoleAssistant,
			Content:   content,
			Reasoning: reasoning.String(),
		},
		StopReason: agent.StopReasonEndTurn,
		Usage:      usage,
	}
	if content != "" {
		msg.ContentBlocks = []agent.ContentBlock{{Type: agent.ContentText, Text: content}}
	}
	if len(toolCalls) > 0 {
		msg.ToolCalls = buildToolCalls(toolCalls)
		for _, call := range msg.ToolCalls {
			var args map[string]json.RawMessage
			if call.ID == "" || call.Name == "" || json.Unmarshal(call.Arguments, &args) != nil || args == nil {
				return agent.AssistantMessage{}, fmt.Errorf("incomplete or invalid tool call in model stream")
			}
		}
		msg.StopReason = agent.StopReasonToolUse
	}
	if finishReason == "tool_calls" {
		if len(msg.ToolCalls) == 0 {
			return agent.AssistantMessage{}, fmt.Errorf("model requested tools without providing a tool call")
		}
		msg.StopReason = agent.StopReasonToolUse
	}
	return msg, nil
}

func buildToolCalls(builders map[int]*toolCallBuilder) []agent.ToolCall {
	indexes := make([]int, 0, len(builders))
	for idx := range builders {
		indexes = append(indexes, idx)
	}
	sort.Ints(indexes)
	out := make([]agent.ToolCall, 0, len(indexes))
	for _, idx := range indexes {
		builder := builders[idx]
		args := builder.args.String()
		out = append(out, agent.ToolCall{
			ID:        builder.id,
			Name:      builder.name,
			Arguments: json.RawMessage(args),
		})
	}
	return out
}
