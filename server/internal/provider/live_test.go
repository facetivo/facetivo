package provider

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// TestBedrockPointsAtTheEndpointItIsGiven checks the override reaches the client at all. It aims at
// a port nothing listens on, so what comes back is a connection failure naming that address — which
// is the only way to see the override without a second endpoint to point it at.
func TestBedrockPointsAtTheEndpointItIsGiven(t *testing.T) {
	_, err := Bedrock{Region: "us-east-1", Endpoint: "http://127.0.0.1:9"}.Models(context.Background())
	if err == nil {
		t.Fatal("want a failure, got none")
	}
	if strings.Contains(err.Error(), "no aws credential") {
		t.Skip("no credential on this machine")
	}
	if !strings.Contains(err.Error(), "127.0.0.1:9") {
		t.Errorf("err = %v, want it to name the endpoint it was given", err)
	}
}

// TestBedrockLive is the only test here that talks to a real region, and it is skipped unless
// BEDROCK_LIVE is set. It exists because the Converse mapping — block unions, tool arguments that
// stream in pieces, usage that arrives on its own event — cannot be checked against a fixture
// without the fixture being the implementation.
func TestBedrockLive(t *testing.T) {
	if os.Getenv("BEDROCK_LIVE") == "" {
		t.Skip("set BEDROCK_LIVE=1 to run against a real region")
	}
	ctx := context.Background()
	bedrock := Bedrock{Region: "us-east-1"}

	models, err := bedrock.Models(ctx)
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	t.Logf("Models: %d", len(models))
	for _, one := range models {
		if one.ID == "us.amazon.nova-2-lite-v1:0" || one.ID == "amazon.nova-2-lite-v1:0" {
			t.Logf("found %s (%s)", one.ID, one.OwnedBy)
		}
	}

	said, err := bedrock.Chat(ctx, "us.amazon.nova-2-lite-v1:0", "Reply with exactly: ok", 32)
	if err != nil {
		t.Errorf("Chat: %v", err)
	} else {
		t.Logf("Chat: %q", said)
	}

	var pieces int
	result, err := bedrock.Stream(ctx, "us.amazon.nova-2-lite-v1:0",
		[]ChatMessage{{Role: "user", Content: "Name the first three planets."}},
		ChatOptions{MaxTokens: 200},
		func(Delta) error { pieces++; return nil })
	if err != nil {
		t.Errorf("Stream: %v", err)
	} else {
		t.Logf("Stream: pieces=%d usage=%+v text=%q", pieces, result.Usage, result.Text)
	}

	parameters, _ := json.Marshal(map[string]any{
		"type":       "object",
		"properties": map[string]any{"city": map[string]any{"type": "string"}},
		"required":   []string{"city"},
	})
	tooled, err := bedrock.Stream(ctx, "us.amazon.nova-2-lite-v1:0",
		[]ChatMessage{{Role: "user", Content: "What is the weather in Shenzhen? Use the tool."}},
		ChatOptions{MaxTokens: 300, Tools: []domain.ToolSpec{
			{Name: "get_weather", Description: "Current weather for a city.", Parameters: parameters},
		}},
		func(Delta) error { return nil })
	if err != nil {
		t.Errorf("Tools: %v", err)
	} else {
		t.Logf("Tools: calls=%+v text=%q", tooled.ToolCalls, tooled.Text)
	}
}

// TestBedrockThinksAndHandsItsWorkBack checks the two halves of thinking: an effort asked for in the
// endpoint's own shape comes back as reasoning, and that working-out can be handed back on the next
// turn. The signature is what makes the second half legal where a vendor signs it; Nova does not, and
// a turn without one is still accepted.
func TestBedrockThinksAndHandsItsWorkBack(t *testing.T) {
	if os.Getenv("BEDROCK_LIVE") == "" {
		t.Skip("set BEDROCK_LIVE=1 to run against a real region")
	}
	ctx := context.Background()
	bedrock := Bedrock{Region: "us-east-1", Reasoning: domain.Reasoning(
		"reasoningConfig:\n  type: enabled\n  maxReasoningEffort: \"{{effort}}\"")}

	question := "What is 17*23? Think it through."
	first, err := bedrock.Stream(ctx, "us.amazon.nova-2-lite-v1:0",
		[]ChatMessage{{Role: "user", Content: question}},
		ChatOptions{MaxTokens: 1200, ReasoningEffort: string(domain.ReasoningLow)},
		func(Delta) error { return nil })
	if err != nil {
		t.Fatalf("first stream: %v", err)
	}
	if first.Reasoning == "" {
		t.Fatalf("want reasoning, got none (text %q)", first.Text)
	}
	t.Logf("reasoning=%d chars, signature=%d chars", len(first.Reasoning), len(first.ReasoningSignature))

	second, err := bedrock.Stream(ctx, "us.amazon.nova-2-lite-v1:0", []ChatMessage{
		{Role: "user", Content: question},
		{Role: "assistant", Content: first.Text, Reasoning: first.Reasoning,
			ReasoningSignature: first.ReasoningSignature},
		{Role: "user", Content: "And what is that number plus one?"},
	}, ChatOptions{MaxTokens: 300}, func(Delta) error { return nil })
	if err != nil {
		t.Fatalf("second stream (reasoning handed back): %v", err)
	}
	if !strings.Contains(second.Text, "392") {
		t.Errorf("second text = %q, want it to carry 392", second.Text)
	}
}

// TestBedrockToolLoop checks the second half of a tool call: the result handed back as a block of the
// next turn. A call that parses but whose answer cannot be returned is a conversation that stops
// after its first tool — and the shapes are not the same shape, so parsing one proves nothing about
// accepting the other.
func TestBedrockToolLoop(t *testing.T) {
	if os.Getenv("BEDROCK_LIVE") == "" {
		t.Skip("set BEDROCK_LIVE=1 to run against a real region")
	}
	ctx := context.Background()
	bedrock := Bedrock{Region: "us-east-1"}
	parameters, _ := json.Marshal(map[string]any{
		"type":       "object",
		"properties": map[string]any{"city": map[string]any{"type": "string"}},
		"required":   []string{"city"},
	})
	tools := []domain.ToolSpec{{
		Name: "get_weather", Description: "Current weather for a city.", Parameters: parameters,
	}}
	question := "What is the weather in Shenzhen? Use the tool."

	first, err := bedrock.Stream(ctx, "us.amazon.nova-2-lite-v1:0",
		[]ChatMessage{{Role: "user", Content: question}},
		ChatOptions{MaxTokens: 300, Tools: tools}, func(Delta) error { return nil })
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	if len(first.ToolCalls) == 0 {
		t.Fatalf("no call was made; text %q", first.Text)
	}

	second, err := bedrock.Stream(ctx, "us.amazon.nova-2-lite-v1:0", []ChatMessage{
		{Role: "user", Content: question},
		{Role: "assistant", Content: first.Text, ToolCalls: first.ToolCalls},
		{Role: "tool", ToolCallID: first.ToolCalls[0].ID, Content: `{"tempC": 27, "sky": "clear"}`},
	}, ChatOptions{MaxTokens: 200, Tools: tools}, func(Delta) error { return nil })
	if err != nil {
		t.Fatalf("second (tool result handed back): %v", err)
	}
	if !strings.Contains(second.Text, "27") {
		t.Errorf("second text = %q, want it to use the result", second.Text)
	}
}

// TestBedrockKeepsThePrefixCached is the only test that can tell a cache point from a comment: the
// marker is accepted whether or not anything is cached, so the proof is the second turn reporting
// tokens the first one wrote.
func TestBedrockKeepsThePrefixCached(t *testing.T) {
	if os.Getenv("BEDROCK_LIVE") == "" {
		t.Skip("set BEDROCK_LIVE=1 to run against a real region")
	}
	ctx := context.Background()
	bedrock := Bedrock{Region: "us-east-1", Cache: true}
	system := strings.Repeat("You are a careful assistant. Answer in one short sentence. ", 160)

	first, err := bedrock.Stream(ctx, "us.amazon.nova-2-lite-v1:0", []ChatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: "Name one planet."},
	}, ChatOptions{MaxTokens: 60}, func(Delta) error { return nil })
	if err != nil {
		t.Fatalf("first: %v", err)
	}

	second, err := bedrock.Stream(ctx, "us.amazon.nova-2-lite-v1:0", []ChatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: "Name one planet."},
		{Role: "assistant", Content: first.Text},
		{Role: "user", Content: "Name another."},
	}, ChatOptions{MaxTokens: 60}, func(Delta) error { return nil })
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	t.Logf("first=%+v second=%+v", first.Usage, second.Usage)
	if second.Usage.CachedTokens == 0 {
		t.Errorf("nothing was read from cache: %+v", second.Usage)
	}
	if second.Usage.PromptTokens < second.Usage.CachedTokens {
		t.Errorf("prompt is smaller than what the cache served: %+v", second.Usage)
	}
}
