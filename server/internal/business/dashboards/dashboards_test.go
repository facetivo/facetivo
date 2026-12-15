package dashboards

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func panel(id, dataset string) domain.DashboardPanel {
	return domain.DashboardPanel{
		ID: id, W: 6, H: 8, Dataset: dataset,
		Question: json.RawMessage(`{"select":[{"expr":{"kind":"column","name":"id"},"key":"id"}]}`),
		Viz:      json.RawMessage(`{"kind":"table"}`),
	}
}

func check(name string, body *domain.DashboardBody) map[string]string {
	fields := map[string]string{}
	checkDashboard(fields, name, "", body)
	return fields
}

func TestDashboardPanelsResolveOneDataset(t *testing.T) {
	grouped := panel("bar", "")
	grouped.Section = "orders"
	grouped.Filters = []domain.DashboardPanelFilter{{Field: "region", Op: "eq", Values: []string{"east"}}}
	standalone := panel("table", "returns")
	body := domain.DashboardBody{
		Panels: []domain.DashboardPanel{grouped, standalone},
		Sections: []domain.DashboardSection{{ID: "orders", Title: "Orders", Dataset: "orders", Filters: []domain.DashboardFilter{
			{ID: "day001", Slot: domain.DashboardSlot{Field: "ordered_on"}, Kind: "date", Op: "range", Default: json.RawMessage(`"last7d"`)},
		}}},
	}
	if fields := check("Growth", &body); len(fields) > 0 {
		t.Fatalf("a well formed dashboard was refused: %v", fields)
	}
	if body.Grid.Columns == 0 || body.DatasetOf(grouped) != "orders" || body.DatasetOf(standalone) != "returns" {
		t.Fatalf("incorrect layout or source resolution: %+v", body)
	}
	for _, modify := range []func(*domain.DashboardPanel){
		func(p *domain.DashboardPanel) { p.Dataset = "returns" },
		func(p *domain.DashboardPanel) { p.TimeZone = "UTC" },
	} {
		changed := grouped
		modify(&changed)
		body.Panels[0] = changed
		if fields := check("Growth", &body); fields["body.panels[0]"] == "" {
			t.Fatalf("grouped panel overrode its source or time settings: %+v", changed)
		}
	}
}

func TestDashboardRejectsQuestionsWithOtherSources(t *testing.T) {
	for _, extra := range []string{
		`,"from":{"dataset":"returns"}`, `,"with":[{"name":"c","query":{}}]`,
		`,"joins":[{"source":{"dataset":"returns"}}]`, `,"unionAll":[{}]`,
		`,"order":[{"expr":{"kind":"call","fn":"x","args":[{"kind":"exists","query":{}}]}}]`,
		`,"where":[{"kind":"literal","type":"boolean","value":"true"}]`,
	} {
		p := panel("one", "orders")
		p.Question = json.RawMessage(strings.TrimSuffix(string(p.Question), "}") + extra + "}")
		if fields := check("Growth", &domain.DashboardBody{Panels: []domain.DashboardPanel{p}}); fields["body.panels[0].question"] == "" {
			t.Fatalf("unsupported question was accepted: %s", p.Question)
		}
	}
}

func TestPanelDefinitionUsesNestedInExpressions(t *testing.T) {
	raw := json.RawMessage(`{"select":[{"key":"amount","expr":{"kind":"binary","op":"add","args":[{"kind":"definition","name":"received"},{"kind":"literal","type":"number","value":"1"}]}}]}`)
	q, err := readPanelQuestion(raw)
	if err != nil || !q.usesDefinitions() {
		t.Fatalf("missing reference in a calculated metric: %v", err)
	}
	p := panel("sales", "orders")
	p.Question = raw
	if fields := check("Growth", &domain.DashboardBody{Panels: []domain.DashboardPanel{p}}); fields["body.panels[0].question"] == "" {
		t.Fatal("a nested named measure cannot round-trip through the board editor")
	}
	invalid := strings.Replace(string(raw), "received", "not a name", 1)
	if _, err := readPanelQuestion(json.RawMessage(invalid)); err == nil {
		t.Fatal("invalid nested definition was accepted")
	}
}

func TestDashboardSavesDefinitionsByName(t *testing.T) {
	p := panel("one", "orders")
	p.Question = json.RawMessage(`{
		"select":[{"expr":{"kind":"definition","name":"score","version":1},"key":"original_alias"}],
		"definitionFilters":[{"name":"valid_order","version":2}]
	}`)
	body := domain.DashboardBody{Panels: []domain.DashboardPanel{p}}
	if fields := check("Growth", &body); len(fields) > 0 {
		t.Fatalf("a legacy panel must remain editable: %v", fields)
	}
	if strings.Contains(string(body.Panels[0].Question), `"version"`) {
		t.Fatalf("saved panel still selects a revision: %s", body.Panels[0].Question)
	}
	if strings.Contains(string(body.Panels[0].Question), `"from"`) {
		t.Fatalf("saved panel question contains a source: %s", body.Panels[0].Question)
	}
	question, err := panelQuestion(structuredPanelQuery{Dataset: p.Dataset, Question: body.Panels[0].Question}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if question.Select[0].Key != "original_alias" || question.Select[0].Expr.Name != "score" ||
		len(question.Where) != 1 || question.Where[0].Name != "valid_order" {
		t.Fatalf("saved panel changed its references or output alias: %+v", question)
	}
}

func TestDashboardInheritedConditions(t *testing.T) {
	p := panel("one", "")
	p.Section = "group"
	p.Question = json.RawMessage(`{"select":[{"expr":{"kind":"definition","name":"revenue"},"key":"total"}],"definitionFilters":[{"name":"paid"},{"name":"domestic"}]}`)
	body := domain.DashboardBody{Panels: []domain.DashboardPanel{p}, Sections: []domain.DashboardSection{{
		ID: "group", Title: "Group", Dataset: "orders", DefinitionFilters: []domain.DataDefinitionRef{{Name: "paid", LegacyVersion: 4}, {Name: "shipped"}},
	}}}
	if fields := check("Revenue", &body); len(fields) > 0 {
		t.Fatal(fields)
	}
	refs := groupDefinitions(&body, "group")
	if refs[0].LegacyVersion != 0 || groupDefinitions(&body, "") != nil {
		t.Fatalf("unexpected section references: %+v", refs)
	}
	question, err := panelQuestion(structuredPanelQuery{Question: p.Question, Inherited: refs}, nil, nil)
	if err != nil || len(question.Where) != 3 || question.Where[0].Name != "paid" || question.Where[1].Name != "shipped" || question.Where[2].Name != "domestic" {
		t.Fatalf("expected distinct group and panel conditions, got %+v, %v", question.Where, err)
	}
	if strings.Contains(string(body.Panels[0].Question), "shipped") {
		t.Fatal("group references must not be copied into the panel")
	}
	refs[1].Name = "paid"
	if fields := check("Revenue", &body); fields["body.sections[0].definitionFilters[1]"] == "" {
		t.Fatalf("duplicate condition accepted: %v", fields)
	}
	refs[0].Name = "paid = true"
	if fields := check("Revenue", &body); fields["body.sections[0].definitionFilters[0]"] == "" {
		t.Fatalf("raw condition accepted: %v", fields)
	}
}

func TestDashboardValidatesLayoutAndGroupFilterDefinitions(t *testing.T) {
	badPlacement := panel("one", "orders")
	badPlacement.X = 8
	body := domain.DashboardBody{
		Panels: []domain.DashboardPanel{badPlacement, panel("one", "")},
		Sections: []domain.DashboardSection{{ID: "orders", Title: "Orders", Filters: []domain.DashboardFilter{
			{ID: "abcd", Kind: "number", Op: "contains"},
			{ID: "abcd", Kind: "text", Slot: domain.DashboardSlot{Field: "region"}},
		}}},
	}
	fields := check("Growth", &body)
	for _, path := range []string{"body.panels[0].x", "body.panels[1].id", "body.panels[1].dataset", "body.sections[0].dataset",
		"body.sections[0].filters[0].slot", "body.sections[0].filters[0].op", "body.sections[0].filters[1].id"} {
		if fields[path] == "" {
			t.Fatalf("expected %s validation error: %v", path, fields)
		}
	}
}

func TestABoardIsBounded(t *testing.T) {
	body := domain.DashboardBody{}
	for at := 0; at < dashboardPanelsLimit+1; at++ {
		body.Panels = append(body.Panels, panel("px", "orders"))
	}
	fields := check("Growth", &body)
	if fields["body.panels"] == "" {
		t.Fatalf("a dashboard with too many panels was accepted: %v", fields)
	}
	if fields := check("", &domain.DashboardBody{}); fields["name"] == "" {
		t.Fatalf("a dashboard with no name was accepted: %v", fields)
	}
}

// The domain offers three tools and says what they are for. A section without a heading is
// appended to the prompt as prose glued to whatever came before it, which is how a prompt becomes
// unreadable one paragraph at a time.
func TestListHomeDistinguishesOmittedPersonalAndGroup(t *testing.T) {
	for _, one := range []struct {
		query string
		want  *string
	}{
		{"", nil},
		{"?group=", stringPointer("")},
		{"?group=team", stringPointer("team")},
		{"?group=%20team%20", stringPointer("team")},
	} {
		request := httptest.NewRequest("GET", "/dashboards"+one.query, nil)
		got := listHome(request)
		if one.want == nil {
			if got != nil {
				t.Fatalf("omitted space should be nil, got %v", *got)
			}
		} else if got == nil || *got != *one.want {
			t.Fatalf("%s: incorrect space parsing: %v", one.query, got)
		}
	}
	for _, alias := range []string{"d", "f"} {
		clause := homeClause(alias, "$3")
		if !strings.Contains(clause, "$3::text IS NULL") || !strings.Contains(clause, "COALESCE("+alias+".group_id::text, '') = $3::text") {
			t.Fatalf("list and count must share the complete space predicate: %s", clause)
		}
	}
}

func stringPointer(value string) *string { return &value }

func TestCorruptDashboardBodyDoesNotBecomeAnEmptyBoard(t *testing.T) {
	if _, err := decodeDashboardBody([]byte(`{"panels":[{"x":"bad"}]}`)); err == nil {
		t.Fatal("corrupt JSON bodies must return an error")
	}
	if body, err := decodeDashboardBody([]byte(`{"panels":[]}`)); err != nil || body.Panels == nil {
		t.Fatalf("a valid blank dashboard should decode successfully: %v", err)
	}
}

func TestDashboardMoveKeepsTheOriginalSpace(t *testing.T) {
	for _, one := range []struct {
		a, b *string
		want bool
	}{
		{nil, nil, true}, {nil, stringPointer(""), true},
		{nil, stringPointer("team"), false},
		{stringPointer("team"), stringPointer("other"), false},
		{stringPointer("team"), stringPointer("team"), true},
	} {
		if got := sameHome(one.a, one.b); got != one.want {
			t.Fatalf("cross-space move check = %v, want %v", got, one.want)
		}
	}
}

func TestDashboardProviderOffersReadAndDraftTools(t *testing.T) {
	provider := DashboardProvider(nil)
	if got := provider.Name(); got != "dashboards" {
		t.Fatalf("provider named %q", got)
	}
	if !strings.HasPrefix(provider.Instructions(), "## Dashboards") {
		t.Fatalf("instructions do not start with a section heading: %q", provider.Instructions()[:40])
	}
	names := make([]string, 0, len(provider.Tools()))
	for _, one := range provider.Tools() {
		names = append(names, one.Name())
	}
	want := "dashboard_list,dashboard_read,dashboard_create,dashboard_update"
	if joined := strings.Join(names, ","); joined != want {
		t.Fatalf("tools %s, want %s", joined, want)
	}
	for _, tool := range provider.Tools()[2:] {
		properties := tool.Schema()["properties"].(map[string]any)
		panel := properties["panels"].(map[string]any)["items"].(map[string]any)
		required := panel["required"].([]string)
		seen := make(map[string]bool, len(required))
		for _, field := range required {
			if seen[field] {
				t.Fatalf("%s requires panel.%s more than once", tool.Name(), field)
			}
			seen[field] = true
		}
		if !seen["viz"] || !seen["id"] {
			t.Fatalf("%s must require a panel ID and visualization", tool.Name())
		}
	}
}

func TestDashboardPrometheusPanelUsesItsOwnSource(t *testing.T) {
	valid := domain.DashboardPanel{
		ID: "prom", W: 6, H: 8, Viz: json.RawMessage(`{"kind":"line"}`),
		Prometheus: &domain.DashboardPrometheusSource{
			ConnectionID: "ab793b6d-1f14-4562-ae35-54385ad2b66c",
			Expression:   " up ", RangeSeconds: 900,
		},
	}
	if fields := check("Monitoring", &domain.DashboardBody{Panels: []domain.DashboardPanel{valid}}); len(fields) != 0 {
		t.Fatalf("standalone Prometheus panel rejected: %v", fields)
	}
	if len(valid.Prometheus.Queries) != 1 || valid.Prometheus.Queries[0].Expression != "up" {
		t.Fatal("stored expression should be trimmed")
	}
	for _, mix := range []func(*domain.DashboardPanel){
		func(panel *domain.DashboardPanel) { panel.Dataset = "orders" },
		func(panel *domain.DashboardPanel) { panel.Question = json.RawMessage(`{}`) },
		func(panel *domain.DashboardPanel) { panel.Section = "orders" },
		func(panel *domain.DashboardPanel) { panel.Viz = json.RawMessage(`{"kind":"text"}`) },
	} {
		mixed := valid
		mix(&mixed)
		if fields := check("Monitoring", &domain.DashboardBody{Panels: []domain.DashboardPanel{mixed}}); fields["body.panels[0]"] == "" {
			t.Fatalf("invalid mixed source accepted: %+v", mixed)
		}
	}
}

func TestDashboardPrometheusQueriesValidateIndependently(t *testing.T) {
	source := domain.DashboardPrometheusSource{
		ConnectionID: "ab793b6d-1f14-4562-ae35-54385ad2b66c",
		RangeSeconds: 3600, StepSeconds: 15, Mode: "range",
		Queries: []domain.DashboardPrometheusQuery{
			{ID: "A", Expression: "sum(up)", Legend: "Alive"},
			{ID: "B", Expression: "count(up)", Legend: "Total"},
		},
	}
	makeBody := func(source domain.DashboardPrometheusSource, kind string) *domain.DashboardBody {
		return &domain.DashboardBody{Panels: []domain.DashboardPanel{{
			ID: "prom", W: 8, H: 8, Prometheus: &source,
			Viz: json.RawMessage(`{"kind":"` + kind + `"}`),
		}}}
	}
	if fields := check("Multiple metrics", makeBody(source, "line")); len(fields) != 0 {
		t.Fatalf("multiple PromQL expressions rejected: %v", fields)
	}
	duplicate := source
	duplicate.Queries = append([]domain.DashboardPrometheusQuery(nil), source.Queries...)
	duplicate.Queries[1].ID = "A"
	if fields := check("Multiple metrics", makeBody(duplicate, "line")); fields["body.panels[0].prometheus.queries[1]"] == "" {
		t.Fatalf("duplicate query IDs allowed: %v", fields)
	}
	source.Mode = "instant"
	if fields := check("Multiple metrics", makeBody(source, "table")); len(fields) != 0 {
		t.Fatalf("instant table rejected: %v", fields)
	}
	if fields := check("Multiple metrics", makeBody(source, "line")); fields["body.panels[0].prometheus"] == "" {
		t.Fatalf("instant line accepted: %v", fields)
	}
}
