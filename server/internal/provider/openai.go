package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Client talks to one OpenAI-compatible endpoint. Every vendor the platform
// supports speaks this shape, so there is no protocol switch here: a different
// upstream is a different base URL, not a different implementation.
type Client struct {
	BaseURL string
	APIKey  string
	Timeout time.Duration
}

const defaultTimeout = 20 * time.Second

// UpstreamError keeps the vendor's status and a slice of its body so the console
// can say "401 invalid api key" instead of "request failed".
type UpstreamError struct {
	Status int
	Body   string
}

func (e *UpstreamError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("upstream returned %d", e.Status)
	}
	return fmt.Sprintf("upstream returned %d: %s", e.Status, e.Body)
}

// IsAuthFailure reports a rejected credential, which the service turns into a
// field error on the key rather than a server fault.
func IsAuthFailure(err error) bool {
	var upstream *UpstreamError
	if !errors.As(err, &upstream) {
		return false
	}
	return upstream.Status == http.StatusUnauthorized || upstream.Status == http.StatusForbidden
}

// Models lists what the endpoint serves. It doubles as the connectivity check:
// if the key and the URL are right, this returns.
func (c Client) Models(ctx context.Context) ([]domain.RemoteModel, error) {
	url := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") + "/models"

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(c.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("call %s: %w", req.URL.Host, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &UpstreamError{Status: resp.StatusCode, Body: truncate(body, 400)}
	}

	var payload struct {
		Data []struct {
			ID      string `json:"id"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode %s response: %w", req.URL.Host, err)
	}

	models := make([]domain.RemoteModel, 0, len(payload.Data))
	for _, item := range payload.Data {
		if item.ID == "" {
			continue
		}
		models = append(models, domain.RemoteModel{ID: item.ID, OwnedBy: item.OwnedBy})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, nil
}

func truncate(body []byte, limit int) string {
	text := strings.TrimSpace(string(body))
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}

// Chat sends the smallest possible completion. It is the only call that proves the
// credential, the URL and the model id together — /models can succeed while the
// chat path is wrong, and a model id can be typed wrong without anything noticing.
func (c Client) Chat(ctx context.Context, model, prompt string, maxTokens int) (string, error) {
	url := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") + "/chat/completions"
	if maxTokens <= 0 {
		maxTokens = 16
	}
	payload, err := json.Marshal(map[string]any{
		"model":      model,
		"messages":   []map[string]string{{"role": "user", "content": prompt}},
		"max_tokens": maxTokens,
	})
	if err != nil {
		return "", err
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(c.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return "", fmt.Errorf("call %s: %w", req.URL.Host, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", &UpstreamError{Status: resp.StatusCode, Body: truncate(body, 400)}
	}

	var decoded struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return "", fmt.Errorf("decode %s response: %w", req.URL.Host, err)
	}
	if len(decoded.Choices) == 0 {
		return "", &UpstreamError{Status: resp.StatusCode, Body: "no choices in response"}
	}
	return decoded.Choices[0].Message.Content, nil
}

// ChatMessage is one turn sent upstream.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatOptions carries the tier the conversation was started at.
type ChatOptions struct {
	MaxTokens       int
	ReasoningEffort string
}

// Stream sends a completion and reports each content delta as it arrives. The
// caller decides what to do with them — the workbench forwards them to the browser
// and accumulates the same text for storage.
func (c Client) Stream(ctx context.Context, model string, messages []ChatMessage, opts ChatOptions, emit func(string) error) (string, error) {
	url := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") + "/chat/completions"

	payload := map[string]any{
		"model":    model,
		"messages": messages,
		"stream":   true,
	}
	if opts.MaxTokens > 0 {
		payload["max_tokens"] = opts.MaxTokens
	}
	if opts.ReasoningEffort != "" {
		payload["reasoning_effort"] = opts.ReasoningEffort
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if key := strings.TrimSpace(c.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("call %s: %w", req.URL.Host, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return "", &UpstreamError{Status: resp.StatusCode, Body: truncate(raw, 400)}
	}

	var (
		acc     strings.Builder
		scanner = bufio.NewScanner(resp.Body)
	)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 || chunk.Choices[0].Delta.Content == "" {
			continue
		}
		delta := chunk.Choices[0].Delta.Content
		acc.WriteString(delta)
		if err := emit(delta); err != nil {
			return acc.String(), err
		}
	}
	if err := scanner.Err(); err != nil {
		return acc.String(), fmt.Errorf("read stream: %w", err)
	}
	return acc.String(), nil
}
