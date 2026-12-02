package harness

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// HarnessTools is what a run needs in order to be a run at all: asking a person a question, and
// reading a tool's arguments. Both are about the run itself rather than about any domain.
func HarnessTools() []tooling.Tool {
	return []tooling.Tool{NewAskTool(), NewToolSchemaTool()}
}

// toolSchemaIn is the disclosure tool's contract: one name, and the whole contract comes
// back. It carries no `enum`, because the set of names is the registry's and would be stale
// in a schema generated once at startup.
type toolSchemaIn struct {
	Name string `json:"name" desc:"The tool's name, as listed in the prompt's Tools section."`
}

// NewToolSchemaTool is the other half of the deferred catalogue: the prompt says what exists,
// this says what it takes. Reading a schema also makes the tool callable for the rest of the
// run — otherwise the model would have to read it again on every step.
func NewToolSchemaTool() tooling.Tool {
	return tooling.Define("tool_schema",
		"Read a tool's argument contract. Call it before calling any tool you have not read "+
			"yet; the tool becomes callable from the next step on.",
		func(ctx context.Context, in toolSchemaIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("tool schemas are not available in this run")
			}
			spec, found := rt.Schemas[in.Name]
			if !found {
				return nil, fmt.Errorf("no tool named %q", in.Name)
			}
			// Residency starts here and is refreshed by every call: a tool read once and then
			// used every turn should not fall out, and one never used again should. The first
			// disclosure is kept, because that is the tool's position in every request after it —
			// and it is tested by value rather than by presence, so the number this run holds and
			// the number it writes to the row cannot disagree about a tool whose entry exists but
			// has never carried a turn.
			seat := rt.Disclosed[in.Name]
			if seat.First == 0 {
				seat.First = rt.Turn
			}
			seat.Last = rt.Turn
			rt.Disclosed[in.Name] = seat
			if rt.Touch != nil {
				if err := rt.Touch(ctx, in.Name); err != nil {
					return nil, err
				}
			}
			return map[string]any{
				"name":        spec.Name,
				"description": spec.Description,
				"parameters":  json.RawMessage(spec.Parameters),
			}, nil
		},
		// Reading a contract is a lookup by name, and the name is what makes the row mean
		// something: which tool this run went and read about.
		tooling.Appearance{Icon: "schema", Summary: []string{"name"}})
}
