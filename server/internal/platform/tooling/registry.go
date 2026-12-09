package tooling

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Catalogue is one tool as the prompt describes it: a name, and a sentence about when to reach
// for it. A prompt is a prefix a provider caches, so it carries no state: what is callable is the
// request's tool list, not this.
type Catalogue struct {
	Name        string
	Description string
}

type providerInstructions struct {
	full, withoutReplyCharts string
}

type ToolRegistry struct {
	tools  map[string]Tool
	names  []string
	always map[string]bool
	// provider remembers where each tool came from, for the one thing that needs to know: a
	// duplicate name is two domains claiming the same verb, and the message should say which.
	provider map[string]string
	// order is the registration order of the providers, which is the order their sections appear
	// in the prompt: harness first, then the domains as the composition root listed them.
	order []string
	text  map[string]providerInstructions
	// providers is every provider that contributed a tool, in registration order. It is the order
	// a person choosing tools sees them in, which is why it is not the alphabetical order of the
	// names: data work reads memory, notes, connections, datasets, the way the composition root
	// writes them down.
	providers []string
}

func NewToolRegistry(harness []Tool, providers ...Provider) *ToolRegistry {
	registry := &ToolRegistry{
		tools:    map[string]Tool{},
		always:   map[string]bool{},
		provider: map[string]string{},
		text:     map[string]providerInstructions{},
	}
	for _, tool := range harness {
		registry.add("harness", tool)
		registry.always[tool.Name()] = true
	}
	registry.providers = append(registry.providers, "harness")
	for _, provider := range providers {
		for _, tool := range provider.Tools() {
			registry.add(provider.Name(), tool)
		}
		registry.providers = append(registry.providers, provider.Name())
		if text := strings.TrimSpace(provider.Instructions()); text != "" {
			if _, seen := registry.text[provider.Name()]; !seen {
				registry.order = append(registry.order, provider.Name())
			}
			withoutReplyCharts := text
			if charts, ok := provider.(replyChartProvider); ok {
				withoutReplyCharts = strings.TrimSpace(charts.Provider.Instructions())
			}
			registry.text[provider.Name()] = providerInstructions{full: text, withoutReplyCharts: withoutReplyCharts}
		}
	}
	sort.Strings(registry.names)
	return registry
}

// add is the one place a name enters the catalogue, so a duplicate is caught where it happens
// rather than at the call that picks the wrong tool.
func (r *ToolRegistry) add(from string, tool Tool) {
	if previous, taken := r.provider[tool.Name()]; taken {
		panic("two providers offer a tool named " + tool.Name() + ": " + previous + " and " + from)
	}
	r.tools[tool.Name()] = tool
	r.provider[tool.Name()] = from
	r.names = append(r.names, tool.Name())
}

// AlwaysVisible answers the same registry with every allowed tool already readable: what a model
// that cannot follow progressive disclosure gets instead. It costs the schemas this design
// otherwise spends steps to avoid, a trade a small model wins by not wasting turns.
func (r *ToolRegistry) AlwaysVisible() *ToolRegistry {
	for _, name := range r.names {
		r.always[name] = true
	}
	return r
}

// For is this registry narrowed to the tools one agent allows: the registry a run holds when its
// conversation was started from an agent. Nil offers every domain tool; an empty list offers none,
// which is a real answer for an agent that is only a way of talking. The harness's own two are never
// part of that list — `tool_schema` is how the deferred catalogue works, `ask_user` exists when the
// run may ask a person — so `asks` is a parameter: removing one in one place and leaving it in the
// other teaches a model to call what will be refused. A name no longer in the registry is dropped
// rather than refused; a domain removed from a deployment must not make every agent that mentioned
// it unusable.
func (r *ToolRegistry) For(names []string, asks bool) *ToolRegistry {
	return r.ForTurn(names, asks, nil)
}

// ForTurn adds server-authorized, run-local tools to the narrowed catalogue. A run-local tool is
// available immediately. Deferred tools use the same disclosure as built-in domain tools.
// Both are resolved for the current conversation and never enter the shared registry.
func (r *ToolRegistry) ForTurn(names []string, asks bool, turnTools []Tool, deferred ...Tool) *ToolRegistry {
	all := names == nil
	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[name] = true
	}
	narrow := &ToolRegistry{
		tools:    make(map[string]Tool, len(r.tools)),
		always:   map[string]bool{},
		provider: map[string]string{},
		text:     map[string]providerInstructions{},
	}
	for _, name := range r.names {
		from := r.provider[name]
		if from == "harness" {
			// `ask_user` is the one harness tool a run can be without; `tool_schema` is not.
			if name == "ask_user" && !asks {
				continue
			}
		} else if !all && !wanted[name] {
			continue
		}
		narrow.add(from, r.tools[name])
		if r.always[name] {
			narrow.always[name] = true
		}
	}
	// A provider's section survives only when one of its tools does. A paragraph about memory in a
	// conversation with no memory tools is the prompt talking about something that is not there.
	for _, provider := range r.providers {
		included := false
		for _, name := range narrow.names {
			if narrow.provider[name] == provider {
				included = true
				break
			}
		}
		if !included {
			continue
		}
		narrow.providers = append(narrow.providers, provider)
		if text, ok := r.text[provider]; ok {
			narrow.text[provider] = text
			narrow.order = append(narrow.order, provider)
		}
	}
	for _, tool := range turnTools {
		narrow.add("turn", tool)
		narrow.always[tool.Name()] = true
	}
	for _, tool := range deferred {
		narrow.add("external", tool)
	}
	sort.Strings(narrow.names)
	return narrow
}

// Listing is the catalogue as a person reads it: the tools an author may choose, grouped by the
// source that wrote them, in registration order. The harness's two are left out because they are
// not choices — one is how the catalogue itself is read, the other is decided by whether the run
// can ask.
func (r *ToolRegistry) Listing() []domain.ToolInfo {
	items := make([]domain.ToolInfo, 0, len(r.names))
	for _, provider := range r.providers {
		if provider == "harness" {
			continue
		}
		for _, name := range r.names {
			if r.provider[name] != provider {
				continue
			}
			tool := r.tools[name]
			items = append(items, domain.ToolInfo{
				Name:        name,
				Description: tool.Description(),
				Provider:    provider,
				Icon:        ToolAppearance(tool).Icon,
			})
		}
	}
	return items
}

// SelectableTool says whether a name is a capability an author may choose: a domain tool, or a
// builtin like the context tool. The harness's always-offered tools are not a choice, so an author
// cannot name one and then wonder why it is not in the list.
func (r *ToolRegistry) SelectableTool(name string) bool {
	_, known := r.tools[name]
	return known && r.provider[name] != "harness"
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
func (r *ToolRegistry) Catalogue() []Catalogue {
	entries := make([]Catalogue, 0, len(r.names))
	for _, name := range r.names {
		tool, ok := r.tools[name]
		if !ok {
			continue
		}
		entries = append(entries, Catalogue{Name: name, Description: tool.Description()})
	}
	return entries
}

// Instructions is what the prompt says about the tools that are not the harness's own, one
// section per provider that wrote one. The harness appends them without reading them.
func (r *ToolRegistry) Instructions() []string {
	return r.instructions(true)
}

// InstructionsWithoutReplyCharts skips guidance on placing charts in the assistant reply.
func (r *ToolRegistry) InstructionsWithoutReplyCharts() []string {
	return r.instructions(false)
}

func (r *ToolRegistry) instructions(replyCharts bool) []string {
	sections := make([]string, 0, len(r.order))
	for _, name := range r.order {
		instructions := r.text[name]
		text := instructions.withoutReplyCharts
		if replyCharts {
			text = instructions.full
		}
		if text != "" {
			sections = append(sections, text)
		}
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

func (r *ToolRegistry) Get(name string) (Tool, bool) {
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
	looks := ToolAppearance(tool)
	view.Icon = looks.Icon
	view.Summary = looks.Describe(arguments)
	return view
}
