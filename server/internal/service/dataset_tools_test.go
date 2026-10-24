package service

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/agent"
	"github.com/facetivo/facetivo/server/internal/domain"
)

// The dataset tools are the semantic layer's only door from a conversation, so three things have to
// hold: the right three are offered, none of them is offered before its arguments have been read,
// and what the ask tool's schema says a question may contain is the same vocabulary the resolver
// accepts. The last one is the one that would rot silently.

func datasetTools(t *testing.T) []agent.Tool {
	t.Helper()
	return DatasetTools(NewDatasetService(nil, nil)).Tools()
}

func TestDatasetToolsAreTheThreeSteps(t *testing.T) {
	names := make([]string, 0, 3)
	for _, tool := range datasetTools(t) {
		names = append(names, tool.Name())
	}
	if got := strings.Join(names, ","); got != "dataset_list,dataset_describe,dataset_ask" {
		t.Errorf("tools = %s", got)
	}
}

func TestDatasetToolsAreNotOfferedBeforeTheyAreRead(t *testing.T) {
	// A domain tool that appeared in the first request would be a domain putting itself in the
	// prompt, which is the privilege the boundary exists to keep.
	registry := testRegistry(t)
	for _, tool := range datasetTools(t) {
		if registry.Visible(tool.Name(), nil) {
			t.Errorf("%s is callable before anything has been read", tool.Name())
		}
	}
	for _, tool := range datasetTools(t) {
		read := map[string]domain.ToolDisclosure{tool.Name(): {First: 1, Last: 1}}
		if !registry.Visible(tool.Name(), read) {
			t.Errorf("%s is still not callable after being read", tool.Name())
		}
	}
}

// TestTheAskSchemaSpeaksTheResolversVocabulary is a drift guard: the schema is what a model writes
// against, and the resolver is what accepts it. Two lists that are meant to be the same list are two
// lists that will differ — so they are compared here rather than trusted.
func TestTheAskSchemaSpeaksTheResolversVocabulary(t *testing.T) {
	var ask agent.Tool
	for _, tool := range datasetTools(t) {
		if tool.Name() == "dataset_ask" {
			ask = tool
		}
	}
	if ask == nil {
		t.Fatal("dataset_ask is not offered")
	}
	schema := ask.Schema()

	// The schema states a node's grammar per kind, so the vocabulary is spread over the branches of
	// one definition rather than sitting in one flat property table.
	definition := called(t, schema, "expr")
	cases := []struct {
		name  string
		truth []string
	}{
		{"kind", domain.ExprKinds()},
		{"op", domain.Ops()},
		{"grain", domain.Grains()},
		// fn carries no enum here: which functions exist is the engine's answer, and the schema
		// says so rather than keeping a second list that would drift from dialect.Functions().
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			offered := acrossBranches(t, definition, one.name)
			if offered == nil {
				t.Fatalf("the schema states no choices for %s", one.name)
			}
			sort.Strings(offered)
			truth := append([]string{}, one.truth...)
			sort.Strings(truth)
			if strings.Join(offered, ",") != strings.Join(truth, ",") {
				t.Errorf("schema offers %v\nthe resolver accepts %v", offered, truth)
			}
		})
	}
}

// called is the definition a $ref points at, by name.
func called(t *testing.T, schema map[string]any, name string) map[string]any {
	t.Helper()
	defs, ok := schema["$defs"].(map[string]any)
	if !ok {
		t.Fatalf("the schema has no $defs")
	}
	one, ok := defs[name].(map[string]any)
	if !ok {
		t.Fatalf("no definition named %q", name)
	}
	return one
}

// acrossBranches collects one field's vocabulary from every branch of a discriminated union: a kind
// states itself as a const, every other list as an enum.
func acrossBranches(t *testing.T, union map[string]any, field string) []string {
	t.Helper()
	branches, ok := union["oneOf"].([]any)
	if !ok {
		t.Fatalf("the definition is not a union")
	}
	seen := map[string]bool{}
	for _, raw := range branches {
		branch, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		properties, _ := branch["properties"].(map[string]any)
		field_, ok := properties[field].(map[string]any)
		if !ok {
			continue
		}
		if value, ok := field_["const"].(string); ok {
			seen[value] = true
		}
		if values, ok := field_["enum"].([]string); ok {
			for _, value := range values {
				seen[value] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for value := range seen {
		out = append(out, value)
	}
	return out
}

// TestTheAskSchemaRequiresWhatAQuestionNeeds pins the two fields a tree cannot be read without.
func TestTheAskSchemaRequiresWhatAQuestionNeeds(t *testing.T) {
	var ask agent.Tool
	for _, tool := range datasetTools(t) {
		if tool.Name() == "dataset_ask" {
			ask = tool
		}
	}
	required, _ := ask.Schema()["required"].([]string)
	sort.Strings(required)
	if got := strings.Join(required, ","); got != "from,select" {
		t.Errorf("required = %s", got)
	}
}

// TestADatasetIsDescribedByWhatItIsFor checks the words the describe tool hands a model: they are
// the words a question uses, not the column names a dataset happens to store. A description is
// authored per language and a model reads one, so the shape carries the default language's — or
// the only one written, when the default has nothing.
// TestAListedDatasetSaysNothingAboutWhereItLives keeps the list to what picking one takes. A kind or
// a connection in it is a field a question has no use for, and the one place it can go is `from`,
// where it is refused — so the summary is where it must not be offered.
func TestAListedDatasetSaysNothingAboutWhereItLives(t *testing.T) {
	brief := briefOf(domain.DatasetSummary{
		Slug: "orders", Name: "Orders", Description: "One row per order.",
		Kind: domain.DatasetPhysical, DataSource: "warehouse",
		ColumnCount: 12, MeasureCount: 3,
	})
	shape := reflect.TypeOf(brief)
	for index := 0; index < shape.NumField(); index++ {
		field := shape.Field(index)
		if name := field.Tag.Get("json"); strings.HasPrefix(name, "kind") ||
			strings.HasPrefix(name, "dataSource") {
			t.Fatalf("a brief carries %s", name)
		}
	}
	if brief.Slug != "orders" || brief.ColumnCount != 12 || brief.MeasureCount != 3 {
		t.Errorf("brief = %+v", brief)
	}
}

func TestADatasetIsDescribedByWhatItIsFor(t *testing.T) {
	item := &domain.Dataset{
		Slug: "orders", Name: "Orders", Description: "One row per order.",
		DefaultLocale: "en",
		Columns: []domain.DatasetColumn{
			{Name: "amount", DataType: "number", Filterable: true, Aggregatable: true},
			{Name: "day", DataType: "text", Temporal: true, Dimension: true,
				Description: map[string]string{"en": "the order date", "zh": "下单日期"}},
		},
		Measures: []domain.DatasetMeasure{{Name: "revenue",
			Description: map[string]string{"zh": "金额合计"}}},
	}
	shape := shapeOf(item)

	if len(shape.Columns) != 2 || len(shape.Measures) != 1 {
		t.Fatalf("shape = %+v", shape)
	}
	amount := shape.Columns[0]
	if amount.Show || !amount.Filter || !amount.Aggregate || amount.Time {
		t.Errorf("amount = %+v, want filter+aggregate and nothing else", amount)
	}
	day := shape.Columns[1]
	if !day.Show || day.Filter || !day.Time || day.Description != "the order date" {
		t.Errorf("day = %+v, want shown and timeable, with the default language's description", day)
	}
	// Written in Chinese only: a model still gets the sentence rather than an empty field.
	if shape.Measures[0].Name != "revenue" || shape.Measures[0].Description != "金额合计" {
		t.Errorf("measures = %+v", shape.Measures[0])
	}
}

// TestAColumnIsDescribedWithItsDisplayName checks the half of a description that is not about what
// a column may do: what it is called. A question is written with the name; a table is read under
// the label, and both travel together because a reader needs both.
func TestAColumnIsDescribedWithItsDisplayName(t *testing.T) {
	shape := shapeOf(&domain.Dataset{
		Slug: "orders", Name: "Orders", DefaultLocale: "zh",
		Columns: []domain.DatasetColumn{
			{Name: "amount", DataType: "number", Labels: map[string]string{"zh": "金额"}},
		},
		Measures: []domain.DatasetMeasure{
			{Name: "revenue", Labels: map[string]string{"en": "Revenue", "zh": "收入"}},
		},
	})

	if shape.DefaultLocale != "zh" {
		t.Errorf("defaultLocale = %q, want the language its labels are written in", shape.DefaultLocale)
	}
	if got := shape.Columns[0].Labels["zh"]; got != "金额" {
		t.Errorf("column labels = %v", shape.Columns[0].Labels)
	}
	if got := shape.Measures[0].Labels["en"]; got != "Revenue" {
		t.Errorf("measure labels = %v", shape.Measures[0].Labels)
	}
}

// enumAt walks a schema by keys and returns the choices a field offers.
func enumAt(t *testing.T, schema map[string]any, path ...string) []string {
	t.Helper()
	var node any = schema
	for _, step := range path {
		object, ok := node.(map[string]any)
		if !ok {
			t.Fatalf("%s: %q is not an object", strings.Join(path, "."), step)
		}
		node, ok = object[step]
		if !ok {
			t.Fatalf("%s: no %q", strings.Join(path, "."), step)
		}
	}
	field, ok := node.(map[string]any)
	if !ok {
		return nil
	}
	values, _ := field["enum"].([]string)
	return values
}

// The schema is derived from the type, so the only thing to check is that the derivation reaches the
// parts a question is written in — a recursively shaped node is written as a plain object, and a
// model that cannot see inside it has to be told by the description instead.
func TestTheNestedQuestionIsAtLeastAnObject(t *testing.T) {
	nested := agent.InputSchema(reflect.TypeOf(domain.Question{}))
	node := nested
	for _, step := range []string{"properties", "joins", "items", "properties", "source", "properties", "query"} {
		object, ok := node[step].(map[string]any)
		if !ok {
			t.Fatalf("%q is missing from the join's source", step)
		}
		node = object
	}
	if node["type"] != "object" {
		t.Errorf("a nested question is described as %v", node["type"])
	}
	if node["description"] == "" || node["description"] == nil {
		t.Error("a nested question carries no description, so nothing says it is the same shape")
	}
}

// The prompt is the only place a model is told that a question may be asked over a window, and the
// schema is the only place it is told what the window is called. Both are derived from something
// else, so both are checked here: a `range` the service understands but the model cannot name is a
// feature nothing can reach, and it fails silently — the model simply never asks for one.
func TestRangesReachTheModel(t *testing.T) {
	tools := DatasetTools(nil)
	for _, want := range []string{"`range`", "`slice`", "`zone`", "`slices`"} {
		if !strings.Contains(tools.Instructions(), want) {
			t.Errorf("the datasets section never says %s", want)
		}
	}

	var ask agent.Tool
	for _, tool := range tools.Tools() {
		if tool.Name() == "dataset_ask" {
			ask = tool
		}
	}
	if ask == nil {
		t.Fatal("there is no dataset_ask")
	}
	if !strings.Contains(ask.Description(), "`range`") {
		t.Error("the tool's one sentence does not say that it takes a window")
	}

	properties, _ := ask.Schema()["properties"].(map[string]any)
	window, ok := properties["range"].(map[string]any)
	if !ok {
		t.Fatal("the schema has no range, so nothing may be sent")
	}
	fields, _ := window["properties"].(map[string]any)
	for _, field := range []string{"from", "to", "zone"} {
		if _, ok := fields[field]; !ok {
			t.Errorf("range has no %q", field)
		}
	}

	// And the kind the window is cut along: without `slice` in the enum, a model told to select one
	// has no way of writing it that the decoder will accept.
	kinds := acrossBranches(t, called(t, ask.Schema(), "expr"), "kind")
	found := false
	for _, kind := range kinds {
		if kind == domain.ExprSlice {
			found = true
		}
	}
	if !found {
		t.Errorf("the expression kinds do not include %q: %v", domain.ExprSlice, kinds)
	}
}
