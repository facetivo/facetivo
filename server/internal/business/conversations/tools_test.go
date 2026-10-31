package conversations

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/memories"
	"github.com/facetivo/facetivo/server/internal/business/notes"

	"github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/business/documents"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func testRegistry(t *testing.T) *ToolRegistry {
	t.Helper()
	return NewToolRegistry(HarnessTools(),
		memories.MemoryTools(nil),
		notes.NoteTools(nil),
		data.DataSourceTools(nil),
		data.DatasetTools(nil),
		documents.DocumentTools(documents.New(nil, nil, nil)),
		PresetTools(nil, nil),
		ContextTools(),
	)
}

// The catalogue is the harness's own tools plus what the domains and the builtin context source
// offer, and only the first group is in the request before anything has been read. A domain that
// could put itself there would be claiming a privilege over the prompt, which is the one thing the
// boundary exists to prevent.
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
	NewToolRegistry(nil, memories.MemoryTools(nil), memories.MemoryTools(nil))
}

// The prompt is a constant: every tool the registry has appears in it, and nothing in it says
// which of them is callable — that is the request's job, and a prompt that said it too would be
// rewritten every time the answer changed.
func TestThePromptListsEveryToolAndNoState(t *testing.T) {
	registry := testRegistry(t)
	prompt := Prompt("", registry.Catalogue(), registry.Instructions(), true)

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
	if Prompt("", registry.Catalogue(), registry.Instructions(), true) != prompt {
		t.Fatal("two assemblies of the same prompt differ")
	}
}

// A registry with no providers must produce a prompt with no domain sections at all: the harness
// knows about tools and asking, and nothing about what any domain is for.
func TestTheHarnessNamesNoDomains(t *testing.T) {
	registry := NewToolRegistry(HarnessTools())
	prompt := Prompt("", registry.Catalogue(), registry.Instructions(), true)
	for _, word := range []string{"## Memory", "## Notes", "## Data", "## Datasets"} {
		if strings.Contains(prompt, word) {
			t.Fatalf("the harness wrote a section of its own about %q", word)
		}
	}
}

// A tool disclosed later is appended to the request's tools rather than inserted: the array is a
// cache prefix, and a refresh of an old tool must not move it.
func TestToolsAreOrderedByFirstDisclosure(t *testing.T) {
	registry := NewToolRegistry(HarnessTools(), memories.MemoryTools(nil))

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

// An agent's allowlist narrows the catalogue and the schemas, and it does not narrow the harness:
// `tool_schema` is how the catalogue is read, and `ask_user` is decided by whether the run may ask.
func TestAnAgentNarrowsTheCatalogueButNeverTheHarness(t *testing.T) {
	registry := testRegistry(t)
	narrow := registry.For([]string{"memory_put"}, true)

	listed := map[string]bool{}
	for _, entry := range narrow.Catalogue() {
		listed[entry.Name] = true
	}
	for _, want := range []string{"memory_put", "tool_schema", "ask_user"} {
		if !listed[want] {
			t.Fatalf("%s is missing from a narrowed catalogue: %v", want, narrow.Catalogue())
		}
	}
	for _, unwanted := range []string{"memory_search", "note_put", "datasource_query", "dataset_ask", "context"} {
		if listed[unwanted] {
			t.Fatalf("%s survived an allowlist that did not name it", unwanted)
		}
	}

	// A section is the domain's paragraph about its own tools. With no note tool left, the note
	// section must be gone too — a paragraph about tools that are not in the request is advice
	// about something that is not there.
	sections := strings.Join(narrow.Instructions(), "\n")
	if strings.Contains(sections, "## Notes") {
		t.Fatalf("a domain with no tools left kept its section: %s", sections)
	}
	if !strings.Contains(sections, "## Memory") {
		t.Fatalf("the surviving domain lost its section: %s", sections)
	}
}

// Nil is "every tool" and an empty list is "no tools". They are different answers, and a switch
// that is off for every capability is not the same as one that was never touched.
func TestNoToolsIsNotTheSameAsAllTools(t *testing.T) {
	registry := testRegistry(t)

	all := registry.For(nil, true)
	if all.Catalogue() == nil {
		t.Fatal("nil allowlist produced no catalogue")
	}
	allNames := map[string]bool{}
	for _, entry := range all.Catalogue() {
		allNames[entry.Name] = true
	}
	if !allNames["dataset_ask"] || !allNames["note_put"] || !allNames["context"] {
		t.Fatalf("nil allowlist dropped a source: %v", allNames)
	}

	none := registry.For([]string{}, true)
	if _, ok := none.Schemas()["memory_put"]; ok {
		t.Fatal("an empty allowlist kept a selectable tool")
	}
	for _, entry := range none.Catalogue() {
		if entry.Name != "ask_user" && entry.Name != "tool_schema" {
			t.Fatalf("an empty allowlist kept %q", entry.Name)
		}
	}
	if len(none.Instructions()) != 0 {
		t.Fatalf("an empty allowlist kept a provider section: %v", none.Instructions())
	}
}

// A run that cannot ask loses the tool, and only that tool: the catalogue is still readable.
func TestAnAgentThatCannotAskLosesOnlyTheAskingTool(t *testing.T) {
	registry := testRegistry(t)
	narrow := registry.For(nil, false)
	for _, entry := range narrow.Catalogue() {
		if entry.Name == "ask_user" {
			t.Fatal("ask_user survived an agent that cannot ask")
		}
	}
	if _, ok := narrow.Get("tool_schema"); !ok {
		t.Fatal("tool_schema was removed with the asking tool")
	}
	if _, ok := narrow.Get("memory_put"); !ok {
		t.Fatal("a domain tool was removed with the asking tool")
	}
}

// The listing is what a person choosing tools reads: the domains in the order they registered and
// none of the harness's own two, because those are not choices.
func TestTheToolListingIsInSourceOrder(t *testing.T) {
	registry := testRegistry(t)
	listing := registry.Listing()

	if len(listing) == 0 {
		t.Fatal("the listing is empty")
	}
	providers := make([]string, 0, 6)
	seen := map[string]bool{}
	for _, item := range listing {
		if item.Name == "ask_user" || item.Name == "tool_schema" {
			t.Fatalf("the listing offered the harness tool %q", item.Name)
		}
		if item.Provider == "harness" {
			t.Fatalf("%q was listed under the harness", item.Name)
		}
		if !seen[item.Provider] {
			seen[item.Provider] = true
			providers = append(providers, item.Provider)
		}
	}
	if got := strings.Join(providers, ","); got != "memory,notes,datasources,datasets,documents,presets,context" {
		t.Fatalf("providers listed %s, want the registration order", got)
	}
	if !registry.SelectableTool("context") {
		t.Fatal("the context tool is not selectable")
	}
	if registry.SelectableTool("ask_user") {
		t.Fatal("the harness's asking tool was offered as a choice")
	}
}

// The clock is a tool, not a line in the prompt. What it answers has to carry the zone and the
// same instant in UTC, because "now" without either is a number that only means something to the
// server that wrote it.
func TestTheContextToolReportsTheClockAndTheInterfaceLanguage(t *testing.T) {
	value, err := NewContextTool().Invoke(
		withRuntime(context.Background(), ToolRuntime{Locale: "zh-cn"}),
		json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("context tool: %v", err)
	}
	out, ok := value.(contextOut)
	if !ok {
		t.Fatalf("context tool returned %T", value)
	}
	for name, got := range map[string]string{
		"now": out.Now, "date": out.Date, "weekday": out.Weekday,
		"timeZone": out.TimeZone, "utcOffset": out.UTCOffset, "utc": out.UTC,
	} {
		if got == "" {
			t.Errorf("context tool left %s empty", name)
		}
	}
	if out.TimeZone == "Local" {
		t.Error("the context tool reported the unnamed location instead of a zone or offset")
	}
	if out.InterfaceLanguage != "zh-cn" {
		t.Errorf("interface language = %q, want the request's tag", out.InterfaceLanguage)
	}

	provider := ContextTools()
	if provider.Name() != "context" || len(provider.Tools()) != 1 ||
		provider.Tools()[0].Name() != "context" {
		t.Fatalf("the builtin source offered %s%v", provider.Name(), provider.Tools())
	}
}
