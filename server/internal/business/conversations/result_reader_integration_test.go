package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// The data package exercises the actual binding logic against grants and
// changed definitions. Here an observable authorizer tests the tool boundary.
type boundTestTool struct {
	tooling.Tool
	allow bool
}

func (b *boundTestTool) AuthorizeResult(ctx context.Context, args, key string) bool {
	run, ok := tooling.RuntimeFrom(ctx)
	return ok && run.Actor != nil && b.allow && args == "{}" && key == "binding"
}

func TestTurnPostgresContextReadsOnlyAuthorizedQueryMessages(t *testing.T) {
	service, _, actor, c := serviceTurnFixture(t, "http://127.0.0.1:1")
	ctx := t.Context()
	raw := savedRows(1000)
	ask := &boundTestTool{allow: true, Tool: tooling.Define("dataset_ask", "Test only", func(ctx context.Context, _ struct{}) (any, error) {
		run, _ := tooling.RuntimeFrom(ctx)
		if run.BindResult != nil {
			run.BindResult("binding")
		}
		return json.RawMessage(raw), nil
	})}
	metrics := tooling.Define("prometheus_query", "Test only", func(context.Context, struct{}) (any, error) {
		return json.RawMessage(`{"type":"matrix","series":[{"samples":[{"time":1,"value":"-Inf"},{"time":2,"value":"NaN"},{"time":3,"value":"-0"}]}]}`), nil
	})
	service.WithTools(tooling.NewToolRegistry(harness.HarnessTools(), tooling.ProviderOf("test", "", ask, metrics)))
	for _, id := range []string{"", c.ID} {
		host, err := service.MCPRuntime(ctx, actor, MCPPersonalWorkspace, id, "en")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := host.Tools.Get(harness.ContextReadMessage); ok {
			t.Fatal("external host received native reader")
		}
		body, err := service.InvokeMCPTool(ctx, host, ask, json.RawMessage("{}"))
		if err != nil || string(body) != raw {
			t.Fatal("external host did not receive the full result", err)
		}
	}
	without := *c
	without.Tools = []string{"prometheus_query"}
	limited, err := service.turnRegistry(ctx, actor, &without, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := limited.Get(harness.ContextReadMessage); ok {
		t.Fatal("reader offered without query capability")
	}
	if _, err := service.SubmitTurn(ctx, actor, c.ID, SubmitTurnInput{ClientMessageID: "loader", Content: "test"}, "en"); err != nil {
		t.Fatal(err)
	}
	turn, err := service.repo.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	writer := store.WithTurnLease(ctx, turn)
	rt, err := service.newRuntime(writer, c, actor, turn, nil)
	if err != nil {
		t.Fatal(err)
	}
	reader, ok := rt.Tools.Get(harness.ContextReadMessage)
	if !ok || rt.Tools.Visible(harness.ContextReadMessage, rt.Disclosed) {
		t.Fatal("reader should start deferred")
	}
	for _, name := range []string{"prometheus_query", "dataset_ask"} {
		if err := service.runTool(writer, rt, c.ID, 0, domain.ToolCall{Name: "tool_schema", Arguments: `{"name":"` + name + `"}`}); err != nil {
			t.Fatal(err)
		}
		if err := service.runTool(writer, rt, c.ID, 0, domain.ToolCall{Name: name, Arguments: "{}"}); err != nil {
			t.Fatal(err)
		}
		if rt.Tools.Visible(harness.ContextReadMessage, rt.Disclosed) != (name == "dataset_ask") {
			t.Fatal("reader residency should follow query previews only")
		}
	}
	turns, err := service.repo.TurnTools(ctx, turn.ID)
	if err != nil || len(turns) != 4 || turns[3].Result != raw || !strings.Contains(turns[1].Result, `"samples"`) {
		t.Fatal("lost full responses", err)
	}
	h, err := service.repo.RequestHistory(ctx, c.ID)
	if err != nil || len(h.Messages) != 9 || !strings.Contains(h.Messages[4].Content, `"values":["-Inf","NaN","-0"]`) || strings.Contains(h.Messages[8].Content, `[999,`) {
		t.Fatal("expected projected model history", err)
	}
	var preview rowPage
	snapshot, err := service.repo.SnapshotTools(ctx, c.ID)
	if err != nil || len(snapshot) != 4 || json.Unmarshal([]byte(h.Messages[8].Content), &preview) != nil ||
		preview.MessageID != h.Messages[8].ID || preview.MessageID != snapshot[3].ResultMessageID || preview.MessageID == turns[3].ID {
		t.Fatal("the model and transcript must refer to the same result message", err)
	}
	runtime := tooling.WithRuntime(ctx, rt.Runtime)
	for _, id := range []string{turns[3].ID, h.Messages[0].ID, h.Messages[4].ID, "invalid"} {
		if data, err := reader.Invoke(runtime, json.RawMessage(`{"messageId":"`+id+`","offset":0}`)); err == nil || data != nil {
			t.Fatal("read a tool call, user input or another tool's response")
		}
	}
	arg := json.RawMessage(`{"messageId":"` + preview.MessageID + `","offset":998,"limit":1,"columns":["id"]}`)
	result, err := reader.Invoke(runtime, arg)
	if err != nil || result.(rowPage).MessageID != preview.MessageID || string(result.(rowPage).Rows[0]) != "[999]" {
		t.Fatal("lookup failed", err)
	}
	ask.allow = false
	if _, err := reader.Invoke(runtime, arg); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatal("reader ignored revocation", err)
	}
	if err := service.repo.FinishTurn(writer, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
}
