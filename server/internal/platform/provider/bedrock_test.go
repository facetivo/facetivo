package provider

import (
	"strings"
	"testing"

	bedrocktypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestWireName(t *testing.T) {
	cases := map[string]string{
		"dataset_list":                      "dataset_list",
		"dataset_list<|channel|>commentary": "dataset_list",
		"to=functions.dataset_ask":          "dataset_ask",
		"assistant<|channel|>commentary":    "",
		"":                                  "",
		"has space":                         "",
	}
	for raw, want := range cases {
		if got := wireName(raw); got != want {
			t.Errorf("wireName(%q) = %q, want %q", raw, got, want)
		}
	}
}

// A name the wire would refuse is repaired before it is sent, and a name that cannot be repaired
// takes its result with it: Converse refuses a result whose call is missing, exactly as it refuses
// a call whose name it cannot read.
func TestAHistoryIsSentWithNamesTheWireAccepts(t *testing.T) {
	messages := []ChatMessage{
		{Role: "user", Content: "hello"},
		{Role: "assistant", ToolCalls: []domain.ToolCall{
			{ID: "call-1", Name: "dataset_list<|channel|>commentary", Arguments: "{}"},
			{ID: "call-2", Name: "<|channel|>commentary", Arguments: "{}"},
		}},
		{Role: "tool", ToolCallID: "call-1", Content: `{"datasets":[]}`},
		{Role: "tool", ToolCallID: "call-2", Content: `{"error":"unknown tool"}`},
	}
	names, results := sentNamesAndResults(conversation(messages, false))
	if len(names) != 1 || names[0] != "dataset_list" {
		t.Fatalf("calls sent = %v, want the repaired dataset_list alone", names)
	}
	if len(results) != 1 || results[0] != "call-1" {
		t.Fatalf("results sent = %v, want the answer to the repaired call alone", results)
	}
}

func sentNamesAndResults(turns []bedrocktypes.Message) (names, results []string) {
	for _, turn := range turns {
		for _, block := range turn.Content {
			if use, ok := block.(*bedrocktypes.ContentBlockMemberToolUse); ok && use.Value.Name != nil {
				names = append(names, *use.Value.Name)
			}
			if result, ok := block.(*bedrocktypes.ContentBlockMemberToolResult); ok && result.Value.ToolUseId != nil {
				results = append(results, *result.Value.ToolUseId)
			}
		}
	}
	return names, results
}

// One assistant message that asked four tools is answered by one user message carrying four
// results: splitting them is what Converse refuses with "Expected toolResult blocks".
func TestTheAnswersToOneTurnTravelTogether(t *testing.T) {
	messages := []ChatMessage{
		{Role: "user", Content: "go"},
		{Role: "assistant", ToolCalls: []domain.ToolCall{
			{ID: "a", Name: "tool_schema", Arguments: "{}"},
			{ID: "b", Name: "tool_schema", Arguments: "{}"},
			{ID: "c", Name: "tool_schema", Arguments: "{}"},
			{ID: "d", Name: "tool_schema", Arguments: "{}"},
		}},
		{Role: "tool", ToolCallID: "a", Content: `{}`},
		{Role: "tool", ToolCallID: "b", Content: `{}`},
		{Role: "tool", ToolCallID: "c", Content: `{}`},
		{Role: "tool", ToolCallID: "d", Content: `{}`},
	}
	turns := conversation(messages, false)
	if len(turns) != 3 {
		t.Fatalf("turns = %d, want 3 (user, assistant, answers)", len(turns))
	}
	_, results := sentNamesAndResults(turns)
	if len(results) != 4 {
		t.Fatalf("results in the answering turn = %v, want four", results)
	}
}

// A turn with pictures goes out as its parts and not also as its text: the text still carries the
// tags, and a model handed both reads the sentence twice.
func TestBedrockSendsPartsInsteadOfTheWholeText(t *testing.T) {
	messages := []ChatMessage{{
		Role:    string(domain.RoleUser),
		Content: "[图1]这张图帮我看下",
		Parts: []Part{
			{Image: &Image{Bytes: []byte{1, 2}, Type: "image/png"}},
			{Text: "这张图帮我看下"},
		},
	}}
	turns := conversation(messages, false)
	if len(turns) != 1 {
		t.Fatalf("turns = %d, want 1", len(turns))
	}
	blocks := turns[0].Content
	if len(blocks) != 2 {
		t.Fatalf("blocks = %d, want the picture and the words around it", len(blocks))
	}
	if _, ok := blocks[0].(*bedrocktypes.ContentBlockMemberImage); !ok {
		t.Errorf("the first block is %T, want the picture", blocks[0])
	}
	if text, ok := blocks[1].(*bedrocktypes.ContentBlockMemberText); !ok || strings.Contains(text.Value, "[图1]") {
		t.Errorf("the words block is %#v, want the sentence without the reference", blocks[1])
	}
}
