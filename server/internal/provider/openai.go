package provider

import (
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
