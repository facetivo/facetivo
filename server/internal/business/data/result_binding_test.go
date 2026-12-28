package data

import (
	"encoding/json"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestDatasetResultMustStillBindWithoutReadingAnswers(t *testing.T) {
	for _, change := range []string{"grant", "membership", "admission", "identity", "policy", "version", "definition", "query", "workspace"} {
		t.Run(change, func(t *testing.T) {
			service, state := newDatasetGroupService(t)
			actor := &domain.User{ID: "reader", Role: domain.RoleMember}
			rt := tooling.Runtime{Actor: actor, GroupID: "team", ConversationID: "active"}
			var key string
			rt.BindResult = func(k string) { key = k }
			ctx := tooling.WithRuntime(t.Context(), rt)
			dataset := state.items["orders"]
			scope := definitions.ForWorkspace(actor, rt.GroupID)
			state.definitions = map[definitions.Scope]map[string]domain.DataDefinition{scope: {dataset.ID: {Name: "score", Kind: "metric", Expression: "count(*) * 2", Version: 1}}}
			tool := NewDatasetAskTool(service).(datasetAskTool)
			args := `{"sql":"select id, @score as score from orders group by 1"}`
			if _, err := tool.Invoke(ctx, json.RawMessage(args)); err != nil || key == "" {
				t.Fatalf("binding: %v", err)
			}
			if !tool.AuthorizeResult(ctx, args, key) || tool.AuthorizeResult(ctx, args, "") {
				t.Fatal("wanted exactly the original binding")
			}
			switch change {
			case "grant":
				delete(state.groupGrants, "orders-id:team")
			case "membership":
				delete(state.members, "team:reader")
			case "admission":
				state.admission["team"] = map[string]bool{}
			case "identity":
				dataset.ID = "replacement"
				state.groupGrants["replacement:team"] = true
			case "policy":
				dataset.Columns[0].Dimension = false
			case "version":
				dataset.Version++
			case "definition":
				state.definitions[scope][dataset.ID] = domain.DataDefinition{Name: "score", Kind: "metric", Expression: "count(*) * 3", Version: 2}
			case "query":
				args = `{"sql":"select count(*) from orders"}`
			case "workspace":
				rt.GroupID = ""
				ctx = tooling.WithRuntime(t.Context(), rt)
			}
			if tool.AuthorizeResult(ctx, args, key) {
				t.Fatal("stale result authorized")
			}
			if state.reads["cache"] != 1 {
				t.Fatalf("rebind read the answer cache: %v", state.reads)
			}
		})
	}
}
