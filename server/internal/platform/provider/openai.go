package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// OpenAI talks to one OpenAI-compatible endpoint. Every vendor that speaks this shape needs nothing
// more than a base URL and a key: a different upstream is a different URL, not a different client.
type OpenAI struct {
	BaseURL string
	APIKey  string
	Timeout time.Duration
}

const defaultTimeout = 20 * time.Second

// How long a streaming reply may go without a single byte before it is called dead. Generous
// enough for a model that thinks without emitting, short enough that a wedged connection is a
// failure the reader sees instead of a spinner that counts to a thousand.
//
// A variable so a test can make the wait short: what is worth testing is that silence is noticed
// at all, and nobody is going to sit through two minutes of it.
var streamIdle = 120 * time.Second

// UpstreamError keeps the vendor's status and a slice of its body so the console
// can say "401 invalid api key" instead of "request failed".
type UpstreamError struct {
	Status int
	Body   string
}

// ErrUpstreamIdle is a stream that went quiet without ending: the socket is still open, nobody is
// writing to it, and nothing above it has a deadline. It is the one failure a read cannot see on
// its own, so it is detected by absence rather than by an error.
var ErrUpstreamIdle = errors.New("the upstream stopped sending without ending the stream")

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
func (c OpenAI) Models(ctx context.Context) ([]domain.RemoteModel, error) {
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
func (c OpenAI) Chat(ctx context.Context, model, prompt string, maxTokens int) (string, error) {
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
	// The same two spellings of the working-out as the streaming path: a field, or tags inline at
	// the head of the content. A probe that answered with its thinking would otherwise read as a
	// model that rambled instead of one that works.
	var splitter thinkSplitter
	text, _ := splitter.feed(decoded.Choices[0].Message.Content)
	rest, _ := splitter.flush()
	return text + rest, nil
}

// ChatMessage is one turn sent upstream. A tool result names the call it answers; an
// assistant turn may carry the calls it asked for and no text at all.
//
// It is not what goes on the wire — see encodeMessages — because the wire spells a call
// as an object around a function and an endpoint rejects anything else.
type ChatMessage struct {
	Role    string
	Content string
	// Parts are the turn as it was written: words and pictures in the order they came, so that "this
	// picture" still points at the one just above it. Empty means the turn is only Content.
	Parts     []Part
	Reasoning string
	// ReasoningSignature is what the vendor signed the working-out with. OpenAI-shaped endpoints
	// neither send nor want one; Bedrock refuses a turn that hands reasoning back without it.
	ReasoningSignature string
	ToolCalls          []domain.ToolCall
	ToolCallID         string
}

// Part is one piece of a turn. Exactly one of the two is set: a run of words, or one picture.
type Part struct {
	Text  string
	Image *Image
}

// Image is one picture on its way to a model, as the bytes that were stored and nothing else.
type Image struct {
	Bytes []byte
	// Type is the media type the bytes were stored under: image/png, image/jpeg.
	Type string
}

// wireMessage is one entry of the `messages` array. `content` is omitted rather than sent
// empty: an assistant turn that says nothing carries its calls instead, and an endpoint
// reading `"content": ""` beside them calls the turn empty.
type wireMessage struct {
	Role string `json:"role"`
	// A string when the turn is words, a list of parts when it carries pictures: that is the shape the
	// OpenAI wire defines, and an endpoint handed a string where it wanted parts refuses the request.
	Content any `json:"content,omitempty"`
	// Reasoning is a pointer because its absence and its emptiness mean different things:
	// a vendor in thinking mode accepts `"reasoning_content": ""` and refuses a turn that
	// leaves the field out altogether, even when the model thought nothing.
	Reasoning  *string        `json:"reasoning_content,omitempty"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

// wirePart is one piece of a turn that has more than words in it.
type wirePart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *wireImageURL `json:"image_url,omitempty"`
}

type wireImageURL struct {
	// A data URL: the bytes travel inside the request, because the model cannot reach a bucket this
	// deployment owns.
	URL string `json:"url"`
}

type wireToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function wireFunctionCall `json:"function"`
}

type wireFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// encodeMessages turns our transcript into the shape an endpoint accepts.
//
// Two things it will not send, both of which are refused outright rather than ignored:
// an assistant turn with neither text nor calls ("content or tool_calls must be set"),
// and a call whose arguments are not a JSON object — a model that asked for a tool with
// no arguments leaves the string empty, which is not JSON.
//
// echoReasoning is the third rule and the one with no way around it: a thinking model
// asks to have its own working-out handed back on every assistant turn of a request that
// carries tools, and refuses the turn that omits it even when it thought nothing. So the
// field goes out empty rather than absent — see wireMessage.
func encodeMessages(messages []ChatMessage, echoReasoning bool) []wireMessage {
	encoded := make([]wireMessage, 0, len(messages))
	for _, message := range messages {
		assistant := message.Role == string(domain.RoleAssistant)
		if assistant && message.Content == "" && len(message.ToolCalls) == 0 {
			continue
		}
		item := wireMessage{
			Role:       message.Role,
			Content:    message.Content,
			ToolCallID: message.ToolCallID,
		}
		if len(message.Parts) > 0 {
			parts := make([]wirePart, 0, len(message.Parts))
			for _, part := range message.Parts {
				if part.Image != nil {
					parts = append(parts, wirePart{Type: "image_url", ImageURL: &wireImageURL{
						URL: "data:" + part.Image.Type + ";base64," +
							base64.StdEncoding.EncodeToString(part.Image.Bytes),
					}})
					continue
				}
				// An empty run of words between two pictures is not a part: an endpoint is free to
				// refuse a text part with nothing in it.
				if strings.TrimSpace(part.Text) != "" {
					parts = append(parts, wirePart{Type: "text", Text: part.Text})
				}
			}
			if len(parts) > 0 {
				item.Content = parts
			}
		}
		if assistant && (echoReasoning || message.Reasoning != "") {
			reasoning := message.Reasoning
			item.Reasoning = &reasoning
		}
		for _, call := range message.ToolCalls {
			// A call with no arguments leaves the string empty, and a model that wrote
			// broken JSON leaves something worse. Neither is a JSON object, and the
			// endpoint refuses the whole request over one of them — repairing the
			// arguments loses less than losing the turn.
			arguments := strings.TrimSpace(call.Arguments)
			if arguments == "" || !json.Valid([]byte(arguments)) {
				arguments = "{}"
			}
			item.ToolCalls = append(item.ToolCalls, wireToolCall{
				ID:       call.ID,
				Type:     "function",
				Function: wireFunctionCall{Name: call.Name, Arguments: arguments},
			})
		}
		encoded = append(encoded, item)
	}
	return encoded
}

// wellFormed is the last gate before the wire, and the only one every request passes through.
//
// The endpoint's rule is positional: an assistant turn that asks for something must be followed,
// immediately, by one message answering each call it made. Whatever built the request — a turn, a
// summary, a future caller nobody has written yet — this drops every exchange that does not hold
// that shape, and says so, because a request that reaches the wire half-formed is a 400 with no
// clue in it.
func wellFormed(messages []wireMessage) []wireMessage {
	dropped := map[string]bool{}
	for index, message := range messages {
		if len(message.ToolCalls) == 0 {
			continue
		}
		answered := map[string]bool{}
		for _, call := range message.ToolCalls {
			answered[call.ID] = false
		}
		at := index + 1
		for ; at < len(messages) && messages[at].Role == "tool"; at++ {
			if _, asked := answered[messages[at].ToolCallID]; asked {
				answered[messages[at].ToolCallID] = true
			}
		}
		var missing []string
		for id, done := range answered {
			if !done {
				missing = append(missing, id)
			}
		}
		if len(missing) == 0 {
			continue
		}
		// The one place this can be seen: what was asked, and what came back to it.
		slog.Warn("upstream request would be refused",
			"call_count", len(message.ToolCalls), "unanswered", missing,
			"followed_by", rolesAt(messages, index+1))
		for _, call := range message.ToolCalls {
			dropped[call.ID] = true
		}
	}
	// The other half of the same rule: a tool message answering a call that is not in the request
	// is refused just as firmly. Both shapes come from the same half-written turn.
	made := map[string]bool{}
	for _, message := range messages {
		for _, call := range message.ToolCalls {
			if !dropped[call.ID] {
				made[call.ID] = true
			}
		}
	}
	kept := make([]wireMessage, 0, len(messages))
	for _, message := range messages {
		if message.Role == "tool" && (dropped[message.ToolCallID] || !made[message.ToolCallID]) {
			continue
		}
		if len(message.ToolCalls) > 0 {
			calls := make([]wireToolCall, 0, len(message.ToolCalls))
			for _, call := range message.ToolCalls {
				if !dropped[call.ID] {
					calls = append(calls, call)
				}
			}
			if len(calls) == 0 && message.Content == "" && message.Reasoning == nil {
				continue
			}
			message.ToolCalls = calls
		}
		kept = append(kept, message)
	}
	return kept
}

// rolesAt is what follows a turn, as far as a log needs to say it.
func rolesAt(messages []wireMessage, from int) string {
	seen := make([]string, 0, 4)
	for at := from; at < len(messages) && len(seen) < 4; at++ {
		if messages[at].Role == "tool" {
			seen = append(seen, "tool:"+messages[at].ToolCallID)
			continue
		}
		seen = append(seen, messages[at].Role)
	}
	return strings.Join(seen, ",")
}

// ChatOptions carries the tier the conversation was started at and the tools the model
// is allowed to call.
type ChatOptions struct {
	MaxTokens       int
	ReasoningEffort string
	Tools           []domain.ToolSpec
	// EchoReasoning sends every assistant turn back with the working-out it came with, tools
	// or no tools. A summarisation asks about a transcript that already contains thinking
	// turns, and a vendor in thinking mode refuses a transcript it cannot account for.
	EchoReasoning bool
}

// StreamResult is what one upstream call produced. Text and tool calls can both be
// non-empty: a model may say something and then ask for a tool in the same step.
//
// Reasoning is the working-out a thinking model streams on a channel of its own. It is not
// forwarded as text — it is not what the model said — but it is kept, because the vendor
// requires it back on the assistant turn before it will continue a tool call.
type StreamResult struct {
	Text      string
	Reasoning string
	// ReasoningSignature is the vendor's signature over Reasoning, empty for the vendors that do not
	// sign it. It is kept so the next turn can hand the working-out back the way it came.
	ReasoningSignature string
	ToolCalls          []domain.ToolCall
	Usage              domain.Usage
	// Limited marks an incomplete answer even if a provider omits usage.
	Limited bool
}

// Delta is one piece of what a model produced, and which channel it came on. Text is what
// the model said; Reasoning is the working-out it thinks with. They are not interchangeable
// — only one of the two fields is ever set — but they arrive interleaved, so they travel
// through the same callback.
type Delta struct {
	Text      string
	Reasoning string
}

// Stream sends a completion and reports each delta as it arrives. The caller decides what
// to do with them — the workbench forwards text to the browser and accumulates the same text
// for storage, and shows the reasoning without storing it per piece.
func (c OpenAI) Stream(ctx context.Context, model string, messages []ChatMessage, opts ChatOptions, emit func(Delta) error) (StreamResult, error) {
	url := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") + "/chat/completions"

	payload := map[string]any{
		"model":    model,
		"messages": wellFormed(encodeMessages(messages, len(opts.Tools) > 0 || opts.EchoReasoning)),
		"stream":   true,
		// Without this a streaming endpoint reports no tokens at all: the usage object only
		// rides along when it is asked for.
		"stream_options": map[string]any{"include_usage": true},
	}
	if opts.MaxTokens > 0 {
		payload["max_tokens"] = opts.MaxTokens
	}
	if opts.ReasoningEffort != "" {
		payload["reasoning_effort"] = opts.ReasoningEffort
	}
	if len(opts.Tools) > 0 {
		tools := make([]map[string]any, 0, len(opts.Tools))
		for _, tool := range opts.Tools {
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        tool.Name,
					"description": tool.Description,
					"parameters":  tool.Parameters,
				},
			})
		}
		payload["tools"] = tools
		payload["tool_choice"] = "auto"
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return StreamResult{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return StreamResult{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if key := strings.TrimSpace(c.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		return StreamResult{}, fmt.Errorf("call %s: %w", req.URL.Host, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return StreamResult{}, &UpstreamError{Status: resp.StatusCode, Body: truncate(raw, 400)}
	}

	var (
		scanning struct {
			text      strings.Builder
			reasoning strings.Builder
			// Some servers inline the working-out in the content channel; the splitter is what
			// makes that arrive as reasoning instead of as part of the answer.
			splitter thinkSplitter
			// A reply does not begin with blank lines: servers that separate the working-out into
			// a field leave the newline that followed it at the head of the content.
			started bool
			calls   map[int]*domain.ToolCall
			ordered []int
			usage   domain.Usage
			limited bool
		}
	)
	scanning.calls = map[int]*domain.ToolCall{}

	// A stream that goes silent without closing would block the scan forever: `Read` has no
	// deadline of its own, and the request's context only ends when the client walks away. The
	// watchdog closes the body after this much silence, which unblocks the read; the flag is what
	// tells the error below apart from an upstream that closed the connection properly.
	var stalled atomic.Bool
	idle := time.AfterFunc(streamIdle, func() {
		stalled.Store(true)
		_ = resp.Body.Close()
	})
	defer idle.Stop()

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	collect := func() []domain.ToolCall {
		if len(scanning.ordered) == 0 {
			return nil
		}
		out := make([]domain.ToolCall, 0, len(scanning.ordered))
		for _, index := range scanning.ordered {
			out = append(out, *scanning.calls[index])
		}
		return out
	}
	finish := func(err error) (StreamResult, error) {
		return StreamResult{
			Text:      scanning.text.String(),
			Reasoning: scanning.reasoning.String(),
			ToolCalls: collect(),
			Usage:     scanning.usage,
			Limited:   scanning.limited,
		}, err
	}

	for scanner.Scan() {
		idle.Reset(streamIdle)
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
				FinishReason string `json:"finish_reason"`
				Delta        struct {
					Content   string `json:"content"`
					Reasoning string `json:"reasoning_content"`
					// Some endpoints spell the same channel without the suffix.
					ReasoningAlso string `json:"reasoning"`
					ToolCalls     []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			// Usage arrives on a chunk of its own, with no choices in it — so it has to be
			// read before the empty-choices check, not after.
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
				PromptDetails    struct {
					CachedTokens     int `json:"cached_tokens"`
					CacheWriteTokens int `json:"cache_write_tokens"`
				} `json:"prompt_tokens_details"`
				// DeepSeek reports the cache by hits rather than by details; Anthropic-style
				// endpoints report what was written to the cache under a name of their own.
				CacheHitTokens       int `json:"prompt_cache_hit_tokens"`
				CacheCreationTokens  int `json:"cache_creation_input_tokens"`
				CacheWriteTokensAlso int `json:"cache_write_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Usage != nil {
			cached := chunk.Usage.PromptDetails.CachedTokens
			if chunk.Usage.CacheHitTokens > cached {
				cached = chunk.Usage.CacheHitTokens
			}
			written := chunk.Usage.PromptDetails.CacheWriteTokens
			if chunk.Usage.CacheCreationTokens > written {
				written = chunk.Usage.CacheCreationTokens
			}
			if chunk.Usage.CacheWriteTokensAlso > written {
				written = chunk.Usage.CacheWriteTokensAlso
			}
			scanning.usage = domain.Usage{
				PromptTokens:     chunk.Usage.PromptTokens,
				CompletionTokens: chunk.Usage.CompletionTokens,
				CachedTokens:     cached,
				CacheWriteTokens: written,
			}
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		switch chunk.Choices[0].FinishReason {
		case "length", "content_filter", "max_tokens":
			scanning.limited = true
		}
		delta := chunk.Choices[0].Delta

		// Calls arrive as fragments keyed by index: the name lands once, the arguments
		// stream in pieces that only mean anything concatenated.
		for _, fragment := range delta.ToolCalls {
			entry, ok := scanning.calls[fragment.Index]
			if !ok {
				entry = &domain.ToolCall{}
				scanning.calls[fragment.Index] = entry
				scanning.ordered = append(scanning.ordered, fragment.Index)
			}
			if fragment.ID != "" {
				entry.ID = fragment.ID
			}
			if fragment.Function.Name != "" {
				if name := wireName(fragment.Function.Name); name != "" {
					entry.Name = name
				}
			}
			entry.Arguments += fragment.Function.Arguments
		}

		// The working-out is accumulated for the row and also reported: a reader who wants to
		// watch the model think can, and the transcript keeps it either way.
		if piece := delta.Reasoning + delta.ReasoningAlso; piece != "" {
			scanning.reasoning.WriteString(piece)
			if err := emit(Delta{Reasoning: piece}); err != nil {
				return finish(err)
			}
		}

		if delta.Content == "" {
			continue
		}
		text, inline := scanning.splitter.feed(delta.Content)
		if !scanning.started {
			text = strings.TrimLeftFunc(text, unicode.IsSpace)
			scanning.started = text != ""
		}
		if inline != "" {
			scanning.reasoning.WriteString(inline)
			if err := emit(Delta{Reasoning: inline}); err != nil {
				return finish(err)
			}
		}
		if text != "" {
			scanning.text.WriteString(text)
			if err := emit(Delta{Text: text}); err != nil {
				return finish(err)
			}
		}
	}
	if text, inline := scanning.splitter.flush(); text != "" || inline != "" {
		if !scanning.started {
			text = strings.TrimLeftFunc(text, unicode.IsSpace)
			scanning.started = text != ""
		}
		if inline != "" {
			scanning.reasoning.WriteString(inline)
			if err := emit(Delta{Reasoning: inline}); err != nil {
				return finish(err)
			}
		}
		if text != "" {
			scanning.text.WriteString(text)
			if err := emit(Delta{Text: text}); err != nil {
				return finish(err)
			}
		}
	}
	if stalled.Load() {
		return finish(ErrUpstreamIdle)
	}
	if err := scanner.Err(); err != nil {
		return finish(fmt.Errorf("read stream: %w", err))
	}
	return finish(nil)
}
