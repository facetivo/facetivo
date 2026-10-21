package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/facetivo/facetivo/server/internal/agent"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/store"
)

// toolResidencyTurns is how long a tool stays callable after it was last read or called.
//
// In turns rather than seconds: what a resident tool costs is room in a request, and a request
// is one turn. Eight is a guess in the safe direction — long enough that a tool used twice in a
// session is not read twice, short enough that a conversation which changed subject stops
// paying for the catalogue it left behind.
const toolResidencyTurns = 8

// ToolRuntime is what a tool is allowed to touch: the conversation it is running in and the
// store. It travels in the context because a tool's own signature is only (ctx, input) —
// what it needs to know about this run is not part of its argument contract.
//
// `Disclosed` and `Schemas` are the run's own state: which tools this turn has read the
// arguments of, and where to read them. Opening a schema writes to the map, which is why it
// is a map and not a slice.
type ToolRuntime struct {
	Store          *store.Store
	ConversationID string
	// Turn is the seq of the message this run is answering: the clock a tool's residency is
	// measured against.
	Turn int64
	// Actor is who is running: a domain tool answers for itself — permissions, ownership —
	// and that is the difference between a domain tool and a harness one.
	Actor     *domain.User
	Disclosed map[string]bool
	Schemas   map[string]domain.ToolSpec
}

type runtimeKey struct{}

func withRuntime(ctx context.Context, rt ToolRuntime) context.Context {
	return context.WithValue(ctx, runtimeKey{}, rt)
}

func runtimeFrom(ctx context.Context) (ToolRuntime, bool) {
	rt, ok := ctx.Value(runtimeKey{}).(ToolRuntime)
	return rt, ok
}

// ToolRegistry holds the tools offered in a step. Order is stable so a conversation shows
// the same catalogue every step.
//
// `always` is what is offered before anything has been read: the tools a run needs in order
// to be a run at all — asking a question, and reading a schema. Everything else waits to be
// asked for by name.
type ToolRegistry struct {
	tools  map[string]agent.Tool
	names  []string
	always map[string]bool
}

func NewToolRegistry(always []string, tools ...agent.Tool) *ToolRegistry {
	registry := &ToolRegistry{tools: map[string]agent.Tool{}, always: map[string]bool{}}
	for _, name := range always {
		registry.always[name] = true
	}
	for _, tool := range tools {
		registry.tools[tool.Name()] = tool
		registry.names = append(registry.names, tool.Name())
	}
	sort.Strings(registry.names)
	return registry
}

// Visible says whether a call may be made: offered from the start, or read this run.
func (r *ToolRegistry) Visible(name string, disclosed map[string]bool) bool {
	if r.always[name] {
		return true
	}
	_, known := r.tools[name]
	return known && disclosed[name]
}

// Specs is what travels as `tools` in the request. Only the visible ones: a schema sent is a
// schema paid for on every step, which is the cost this design exists to avoid.
func (r *ToolRegistry) Specs(disclosed map[string]bool) []domain.ToolSpec {
	specs := make([]domain.ToolSpec, 0, len(r.names))
	for _, name := range r.names {
		if !r.Visible(name, disclosed) {
			continue
		}
		if spec, ok := r.spec(name); ok {
			specs = append(specs, spec)
		}
	}
	return specs
}

// Catalogue is every tool the prompt should mention, ready or not: a model cannot ask for
// what it does not know exists.
func (r *ToolRegistry) Catalogue(disclosed map[string]bool) []agent.Catalogue {
	entries := make([]agent.Catalogue, 0, len(r.names))
	for _, name := range r.names {
		tool, ok := r.tools[name]
		if !ok {
			continue
		}
		entries = append(entries, agent.Catalogue{
			Name:        name,
			Description: tool.Description(),
			Ready:       r.Visible(name, disclosed),
		})
	}
	return entries
}

// Schemas is the lookup `tool_schema` reads from, so the disclosure tool needs no handle on
// the registry itself.
func (r *ToolRegistry) Schemas() map[string]domain.ToolSpec {
	schemas := make(map[string]domain.ToolSpec, len(r.names))
	for _, name := range r.names {
		if spec, ok := r.spec(name); ok {
			schemas[name] = spec
		}
	}
	return schemas
}

func (r *ToolRegistry) spec(name string) (domain.ToolSpec, bool) {
	tool, ok := r.tools[name]
	if !ok {
		return domain.ToolSpec{}, false
	}
	encoded, err := json.Marshal(tool.Schema())
	if err != nil {
		return domain.ToolSpec{}, false
	}
	return domain.ToolSpec{Name: tool.Name(), Description: tool.Description(), Parameters: encoded}, true
}

func (r *ToolRegistry) Get(name string) (agent.Tool, bool) {
	tool, ok := r.tools[name]
	return tool, ok
}

// Describe is how a call to this tool reads: its glyph, and the arguments its author named as
// worth a reader's eye, read out of what the model actually sent. A tool nothing knows about
// answers with the zero value, which is the right answer for a call made before its tool was
// registered — or by a version of this process that has since been replaced.
func (r *ToolRegistry) Describe(name, arguments string) domain.ToolCallView {
	view := domain.ToolCallView{Name: name, Arguments: arguments}
	tool, ok := r.tools[name]
	if !ok {
		return view
	}
	looks := agent.ToolAppearance(tool)
	view.Icon = looks.Icon
	view.Summary = looks.Describe(arguments)
	return view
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
func NewToolSchemaTool() agent.Tool {
	return agent.Define("tool_schema",
		"Read a tool's argument contract. Call it before calling any tool you have not read "+
			"yet; the tool becomes callable from the next step on.",
		func(ctx context.Context, in toolSchemaIn) (any, error) {
			rt, ok := runtimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("tool schemas are not available in this run")
			}
			spec, found := rt.Schemas[in.Name]
			if !found {
				return nil, fmt.Errorf("no tool named %q", in.Name)
			}
			rt.Disclosed[in.Name] = true
			// Residency starts here and is refreshed by every call: a tool read once and then
			// used every turn should not fall out, and one never used again should.
			if err := rt.Store.TouchTool(ctx, rt.ConversationID, in.Name, rt.Turn,
				toolResidencyTurns); err != nil {
				return nil, err
			}
			return map[string]any{
				"name":        spec.Name,
				"description": spec.Description,
				"parameters":  json.RawMessage(spec.Parameters),
			}, nil
		},
		// Reading a contract is a lookup by name, and the name is what makes the row mean
		// something: which tool this run went and read about.
		agent.Appearance{Icon: "schema", Summary: []string{"name"}})
}
