package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A stream that is accepted and then goes quiet used to hang the turn forever: `Scan` blocks on a
// socket nobody is writing to, the request's context only ends when the client walks away, and
// nothing else in the path has a deadline. The reader saw a spinner count into the thousands.
//
// This is the guard against that, and it is a test rather than a comment because the failure is
// silence — there is no error to notice, so nothing else would tell us the guard had stopped
// working.
func TestASilentStreamIsCalledDead(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// One chunk, then nothing: the connection stays open, which is the shape of a wedged
		// upstream rather than one that failed.
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n"))
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-release
	}))
	defer func() {
		close(release)
		server.Close()
	}()

	previous := streamIdle
	streamIdle = 150 * time.Millisecond
	defer func() { streamIdle = previous }()

	client := OpenAI{BaseURL: server.URL, APIKey: "mock-key"}
	started := time.Now()
	result, err := client.Stream(context.Background(), "test-model", nil, ChatOptions{},
		func(Delta) error { return nil })
	if !errors.Is(err, ErrUpstreamIdle) {
		t.Fatalf("err = %v, want ErrUpstreamIdle", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("took %s to notice silence", elapsed)
	}
	// What arrived before the silence is still the turn's: the text is kept, the answer is not
	// thrown away because the stream ended badly.
	if result.Text != "hello" {
		t.Errorf("text = %q, want %q", result.Text, "hello")
	}
}

// The wire gate: whatever built the messages, what leaves this package holds the shape the
// endpoint requires — a call is followed by the answer to it, or it is not sent at all.
func TestTheWireGateHoldsTheEndpointShape(t *testing.T) {
	dangling := []wireMessage{
		{Role: "user", Content: "how many pages"},
		{Role: "assistant", Content: "looking", ToolCalls: []wireToolCall{{ID: "c1", Type: "function"}}},
		{Role: "user", Content: "never mind"},
	}
	kept := wellFormed(dangling)
	for _, message := range kept {
		if len(message.ToolCalls) > 0 {
			t.Fatalf("a call with nothing answering it reached the wire: %s", message.ToolCalls[0].ID)
		}
	}

	answered := []wireMessage{
		{Role: "user", Content: "how many pages"},
		{Role: "assistant", Content: "looking", ToolCalls: []wireToolCall{
			{ID: "c1", Type: "function"}, {ID: "c2", Type: "function"},
		}},
		{Role: "tool", ToolCallID: "c1", Content: "{}"},
		{Role: "tool", ToolCallID: "c2", Content: "{}"},
	}
	kept = wellFormed(answered)
	var calls, results int
	for _, message := range kept {
		calls += len(message.ToolCalls)
		if message.Role == "tool" {
			results++
		}
	}
	if calls != 2 || results != 2 {
		t.Fatalf("a complete exchange was altered at the wire: calls=%d results=%d", calls, results)
	}
}
