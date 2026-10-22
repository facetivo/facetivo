package service

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/agent"
	"github.com/facetivo/facetivo/server/internal/domain"
)

func testRegistry(t *testing.T) *ToolRegistry {
	t.Helper()
	return NewToolRegistry(HarnessTools(),
		MemoryTools(NewMemoryService(nil)),
		NoteTools(NewNoteService(nil)),
		DataSourceTools(NewDataSourceService(nil, nil, nil)),
		DatasetTools(NewDatasetService(nil, nil)),
	)
}

// The catalogue is the harness's own tools plus what the domains offer, and only the first group
// is in the request before anything has been read. A domain that could put itself there would be
// claiming a privilege over the prompt, which is the one thing the boundary exists to prevent.
func TestOnlyHarnessToolsAreOfferedFromTheStart(t *testing.T) {
	registry := testRegistry(t)

	if got := names(registry.Specs(nil)); got != "ask_user,tool_schema" {
		t.Fatalf("offered from the start = %s, want the harness's two and nothing else", got)
	}

	// Reading one is what moves it: the same request, with the arguments read.
	read := map[string]domain.ToolDisclosure{"memory_put": {First: 1, Last: 1}}
	if got := names(registry.Specs(read)); !strings.Contains(got, "memory_put") {
		t.Fatalf("offerings after a read = %s, want memory_put among them", got)
	}
}

func names(specs []domain.ToolSpec) string {
	out := make([]string, 0, len(specs))
	for _, spec := range specs {
		out = append(out, spec.Name)
	}
	return strings.Join(out, ",")
}

// Two domains offering the same verb is a wiring mistake, and it should fail at the moment the
// catalogue is built rather than at the call that picks the wrong one.
func TestTwoProvidersCannotOfferTheSameTool(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("a duplicate tool name was accepted")
		}
	}()
	NewToolRegistry(nil, MemoryTools(NewMemoryService(nil)), MemoryTools(NewMemoryService(nil)))
}

// The prompt is a constant: every tool the registry has appears in it, and nothing in it says
// which of them is callable — that is the request's job, and a prompt that said it too would be
// rewritten every time the answer changed.
func TestThePromptListsEveryToolAndNoState(t *testing.T) {
	registry := testRegistry(t)
	prompt := agent.Prompt("", registry.Catalogue(), registry.Instructions())

	for _, entry := range registry.Catalogue() {
		if !strings.Contains(prompt, "- "+entry.Name+" — ") {
			t.Fatalf("%s is in the registry but the prompt does not list it", entry.Name)
		}
	}
	for _, said := range []string{"Callable now", "not callable yet", "Ready to call"} {
		if strings.Contains(prompt, said) {
			t.Fatalf("the prompt carries disclosure state (%q) and will be rewritten with it", said)
		}
	}
	if agent.Prompt("", registry.Catalogue(), registry.Instructions()) != prompt {
		t.Fatal("two assemblies of the same prompt differ")
	}
}

// A registry with no providers must produce a prompt with no domain sections at all: the harness
// knows about tools and asking, and nothing about what any domain is for.
func TestTheHarnessNamesNoDomains(t *testing.T) {
	registry := NewToolRegistry(HarnessTools())
	prompt := agent.Prompt("", registry.Catalogue(), registry.Instructions())
	for _, word := range []string{"## Memory", "## Notes", "## Data", "## Datasets"} {
		if strings.Contains(prompt, word) {
			t.Fatalf("the harness wrote a section of its own about %q", word)
		}
	}
}

// A tool disclosed later is appended to the request's tools rather than inserted: the array is a
// cache prefix, and a refresh of an old tool must not move it.
func TestToolsAreOrderedByFirstDisclosure(t *testing.T) {
	registry := NewToolRegistry(HarnessTools(), MemoryTools(NewMemoryService(nil)))

	// The harness's two have never been disclosed, and are older than any turn.
	if got := names(registry.Specs(map[string]domain.ToolDisclosure{
		"memory_put":    {First: 4, Last: 9},
		"memory_search": {First: 2, Last: 2},
	})); got != "ask_user,tool_schema,memory_search,memory_put" {
		t.Fatalf("tools ordered %s, want the harness first and then oldest disclosure", got)
	}

	// Reading it again moves the residency clock and not the position.
	if got := names(registry.Specs(map[string]domain.ToolDisclosure{
		"memory_put":    {First: 4, Last: 12},
		"memory_search": {First: 2, Last: 2},
	})); got != "ask_user,tool_schema,memory_search,memory_put" {
		t.Fatalf("a refreshed tool moved to %s, want its original position", got)
	}

	// The harness's two lead even when the map happens to carry a turn for them: they were
	// offered before the conversation started, and a tool that moves is a prefix thrown away.
	if got := names(registry.Specs(map[string]domain.ToolDisclosure{
		"tool_schema": {First: 1, Last: 2},
		"memory_put":  {First: 1, Last: 1},
	})); got != "ask_user,tool_schema,memory_put" {
		t.Fatalf("harness tools ordered %s, want them in front of a tool disclosed on the same turn", got)
	}
}
