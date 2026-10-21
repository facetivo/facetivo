package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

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
	Actor *domain.User
	// Disclosed is each callable tool and its two turns: when it was first disclosed, and when
	// it was last touched. The second is the residency clock; the first is the order a request
	// puts the tools in, because that order is a cache prefix.
	Disclosed map[string]domain.ToolDisclosure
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
// The catalogue is what the harness itself brings plus what the domains offer.
//
// Only the harness's own tools are offered before anything has been read, and the privilege is
// structural rather than declared: a provider cannot ask for it, because the parameter it would
// ask in does not exist. Everything a domain contributes is made callable by reading its
// arguments, the same way as everything else.
type ToolRegistry struct {
	tools  map[string]agent.Tool
	names  []string
	always map[string]bool
	// provider remembers where each tool came from, for the one thing that needs to know: a
	// duplicate name is two domains claiming the same verb, and the message should say which.
	provider map[string]string
	// order is the registration order of the providers, which is the order their sections appear
	// in the prompt: harness first, then the domains as the composition root listed them.
	order []string
	text  map[string]string
}

// HarnessTools is what a run needs in order to be a run at all: asking a person a question, and
// reading a tool's arguments. Both are about the run itself rather than about any domain.
func HarnessTools() []agent.Tool {
	return []agent.Tool{agent.NewAskTool(), NewToolSchemaTool()}
}

// toolProvider is one domain's answer to "what do you offer". Unexported because a provider is made
// by its own domain's constructor, which is the only place that knows what its tools take.
type toolProvider struct {
	name         string
	tools        []agent.Tool
	instructions string
}

func (p toolProvider) Name() string         { return p.name }
func (p toolProvider) Tools() []agent.Tool  { return p.tools }
func (p toolProvider) Instructions() string { return p.instructions }

func NewToolRegistry(harness []agent.Tool, providers ...agent.Provider) *ToolRegistry {
	registry := &ToolRegistry{
		tools:    map[string]agent.Tool{},
		always:   map[string]bool{},
		provider: map[string]string{},
		text:     map[string]string{},
	}
	for _, tool := range harness {
		registry.add("harness", tool)
		registry.always[tool.Name()] = true
	}
	for _, provider := range providers {
		for _, tool := range provider.Tools() {
			registry.add(provider.Name(), tool)
		}
		if text := strings.TrimSpace(provider.Instructions()); text != "" {
			if _, seen := registry.text[provider.Name()]; !seen {
				registry.order = append(registry.order, provider.Name())
			}
			registry.text[provider.Name()] = text
		}
	}
	sort.Strings(registry.names)
	return registry
}

// add is the one place a name enters the catalogue, so a duplicate is caught where it happens
// rather than at the call that picks the wrong tool.
func (r *ToolRegistry) add(from string, tool agent.Tool) {
	if previous, taken := r.provider[tool.Name()]; taken {
		panic("two providers offer a tool named " + tool.Name() + ": " + previous + " and " + from)
	}
	r.tools[tool.Name()] = tool
	r.provider[tool.Name()] = from
	r.names = append(r.names, tool.Name())
}

// Visible says whether a call may be made: offered from the start, or read this run.
func (r *ToolRegistry) Visible(name string, disclosed map[string]domain.ToolDisclosure) bool {
	if r.always[name] {
		return true
	}
	_, known := r.tools[name]
	_, open := disclosed[name]
	return known && open
}

// Specs is what travels as `tools` in the request. Only the visible ones: a schema sent is a
// schema paid for on every step, which is the cost this design exists to avoid.
//
// Ordered by when each tool was first disclosed, oldest first, and not alphabetically. The
// request's tools sit at the head of the prompt, so their order is a cache prefix: appending the
// tool somebody just read leaves every byte before it untouched, while inserting it in the middle
// of the alphabet rewrites the rest of the array. A tool that has been around longest keeps its
// place; the name breaks a tie, so the order is the same on two runs that started together.
func (r *ToolRegistry) Specs(disclosed map[string]domain.ToolDisclosure) []domain.ToolSpec {
	visible := make([]string, 0, len(r.names))
	for _, name := range r.names {
		if r.Visible(name, disclosed) {
			visible = append(visible, name)
		}
	}
	sort.SliceStable(visible, func(i, j int) bool {
		left, right := r.since(visible[i], disclosed), r.since(visible[j], disclosed)
		if left != right {
			return left < right
		}
		return visible[i] < visible[j]
	})

	specs := make([]domain.ToolSpec, 0, len(visible))
	for _, name := range visible {
		if spec, ok := r.spec(name); ok {
			specs = append(specs, spec)
		}
	}
	return specs
}

// since is a tool's place in the request: the turn it was first disclosed, and a number older
// than any turn for the harness's own tools — they were offered before the conversation started
// and should never be moved by anything that happens in it.
func (r *ToolRegistry) since(name string, disclosed map[string]domain.ToolDisclosure) int64 {
	if r.always[name] {
		return -1
	}
	return disclosed[name].First
}

// Catalogue is every tool the prompt should mention, ready or not: a model cannot ask for
// what it does not know exists.
//
// It takes no state and never changes: what is callable is the request's tools, and a prompt that
// also said it would be a prompt rewritten every time that changed. The order is the registry's,
// which is stable, so the listing is the same text on every step of every conversation.
func (r *ToolRegistry) Catalogue() []agent.Catalogue {
	entries := make([]agent.Catalogue, 0, len(r.names))
	for _, name := range r.names {
		tool, ok := r.tools[name]
		if !ok {
			continue
		}
		entries = append(entries, agent.Catalogue{Name: name, Description: tool.Description()})
	}
	return entries
}

// Instructions is what the prompt says about the tools that are not the harness's own, one
// section per provider that wrote one. The harness appends them without reading them.
func (r *ToolRegistry) Instructions() []string {
	sections := make([]string, 0, len(r.order))
	for _, name := range r.order {
		sections = append(sections, r.text[name])
	}
	return sections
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
