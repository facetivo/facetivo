package mcptools

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type externalToolFixture struct{ tooling.Tool }

func (externalToolFixture) Name() string { return "external_fixture" }

func (externalToolFixture) Schema() map[string]any {
	return map[string]any{
		"type":  "object",
		"$defs": map[string]any{"id": map[string]any{"type": "string"}},
		"properties": map[string]any{
			"workspaceId": map[string]any{"$ref": "#/$defs/id"},
			"put":         map[string]any{"type": "object"},
		},
		"required": []string{"workspaceId"},
	}
}

func TestExternalToolRoutingDoesNotChangeUpstreamArguments(t *testing.T) {
	access := toolAccess{Tool: externalToolFixture{}, workspaces: []string{"personal", "team"}}
	raw, err := access.schema(false)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Required   []string `json:"required"`
		Properties struct {
			Input struct {
				Properties map[string]map[string]string `json:"properties"`
			} `json:"input"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(schema.Required, []string{"input", "workspaceId"}) {
		t.Fatalf("expected required routing and upstream input, got %v", schema.Required)
	}
	inputSchema := schema.Properties.Input.Properties
	if inputSchema["workspaceId"]["$ref"] != "#/properties/input/$defs/id" || inputSchema["put"]["type"] != "object" {
		t.Fatalf("expected an intact input schema rooted under input, got %s", raw)
	}
	const payload = `{"workspaceId":"remote-id","conversationId":"remote-session","put":{}}`
	workspace, conversation, input, err := access.arguments(json.RawMessage(`{"workspaceId":"team","input":` + payload + `}`))
	if err != nil || workspace != "team" || conversation != "" || string(input) != payload {
		t.Fatalf("routed to %q, conversation %q, with %s and error %v", workspace, conversation, input, err)
	}
}
