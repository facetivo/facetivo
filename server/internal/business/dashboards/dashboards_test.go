package dashboards

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// A dashboard is checked for its shape and nothing else: which columns exist, whether a statement can be
// answered and who may ask it are decided where the answer is. These cases are the shape.

func panel(id, sql string) domain.DashboardPanel {
	return domain.DashboardPanel{
		ID: id, X: 0, Y: 0, W: 6, H: 8,
		SQL: sql,
		Viz: json.RawMessage(`{"type":"table"}`),
	}
}

func check(name string, body *domain.DashboardBody) map[string]string {
	fields := map[string]string{}
	checkDashboard(fields, name, "", body)
	return fields
}

func TestADashboardIsAPageOfStatements(t *testing.T) {
	body := domain.DashboardBody{
		Panels: []domain.DashboardPanel{
			panel("revenue", `select region as region, sum(amount) as revenue from orders group by region`),
			panel("cohorts", `select c.cohort as cohort, count(*) as buyers
				from orders o join cohorts c on o.id = c.user_id group by c.cohort`),
		},
		Filters: []domain.DashboardFilter{
			{ID: "abc123", Slot: domain.DashboardSlot{Field: "region"}, Kind: "text", Op: "eq"},
		},
		Links: []domain.DashboardLink{
			{From: domain.DashboardLinkFrom{Panel: "revenue", Field: "region"},
				To: domain.DashboardLinkTo{Filter: "abc123"}},
		},
	}
	if fields := check("Growth", &body); len(fields) > 0 {
		t.Fatalf("a well formed dashboard was refused: %v", fields)
	}
	// Filled in rather than left nil, so a reader never has to ask whether nil means "none".
	if body.Grid.Columns == 0 || body.Panels == nil || body.FilterRows == nil || body.Links == nil {
		t.Fatalf("the body was not normalized: %+v", body)
	}
}

func TestAPanelAsksOneWayOrTheOther(t *testing.T) {
	for _, sql := range []string{"", "   "} {
		fields := check("Growth", &domain.DashboardBody{Panels: []domain.DashboardPanel{panel("one", sql)}})
		if fields["body.panels[0].dataset"] == "" {
			t.Fatalf("a panel with %q and no dataset was accepted: %v", sql, fields)
		}
	}

	// Both is two answers in one card: nothing would say which one is drawn.
	both := panel("one", "select 1 as a")
	both.Dataset = "orders"
	both.Question = json.RawMessage(`{"select":[{"expr":{"kind":"column","name":"id"},"key":"id"}]}`)
	fields := check("Growth", &domain.DashboardBody{Panels: []domain.DashboardPanel{both}})
	if fields["body.panels[0].sql"] == "" {
		t.Fatalf("a panel with both was accepted: %v", fields)
	}

	// A dataset with nothing selected is a question nobody asked.
	empty := panel("one", "")
	empty.Dataset = "orders"
	fields = check("Growth", &domain.DashboardBody{Panels: []domain.DashboardPanel{empty}})
	if fields["body.panels[0].question"] == "" {
		t.Fatalf("a dataset panel with no question was accepted: %v", fields)
	}
}

func TestABoardRefusesWhatItCannotDraw(t *testing.T) {
	cases := []struct {
		name  string
		body  domain.DashboardBody
		field string
	}{
		{
			name:  "two panels sharing an id",
			body:  domain.DashboardBody{Panels: []domain.DashboardPanel{panel("one", "select 1 as a"), panel("one", "select 1 as a")}},
			field: "body.panels[1].id",
		},
		{
			name: "a panel wider than the grid",
			body: domain.DashboardBody{Panels: []domain.DashboardPanel{
				{ID: "one", W: 13, H: 4, SQL: "select 1 as a"},
			}},
			field: "body.panels[0].w",
		},
		{
			name: "a panel that hangs off the grid",
			body: domain.DashboardBody{Panels: []domain.DashboardPanel{
				{ID: "one", X: 8, W: 6, H: 4, SQL: "select 1 as a"},
			}},
			field: "body.panels[0].x",
		},
		{
			name: "a condition with no column",
			body: domain.DashboardBody{
				Panels:  []domain.DashboardPanel{panel("one", "select 1 as a")},
				Filters: []domain.DashboardFilter{{ID: "abc123", Kind: "text", Op: "eq"}},
			},
			field: "body.filters[0].slot",
		},
		{
			name: "a condition this build cannot write",
			body: domain.DashboardBody{
				Panels: []domain.DashboardPanel{panel("one", "select 1 as a")},
				Filters: []domain.DashboardFilter{{
					ID: "abc123", Slot: domain.DashboardSlot{Field: "a"}, Kind: "text", Op: "sounds_like",
				}},
			},
			field: "body.filters[0].op",
		},
		{
			name: "a link out of a panel this dashboard does not have",
			body: domain.DashboardBody{
				Panels:  []domain.DashboardPanel{panel("one", "select 1 as a")},
				Filters: []domain.DashboardFilter{{ID: "abc123", Slot: domain.DashboardSlot{Field: "a"}, Kind: "text"}},
				Links: []domain.DashboardLink{
					{From: domain.DashboardLinkFrom{Panel: "gone", Field: "a"},
						To: domain.DashboardLinkTo{Filter: "abc123"}},
				},
			},
			field: "body.links[0].from.panel",
		},
		{
			name: "a link into a filter this dashboard does not have",
			body: domain.DashboardBody{
				Panels: []domain.DashboardPanel{panel("one", "select 1 as a")},
				Links: []domain.DashboardLink{
					{From: domain.DashboardLinkFrom{Panel: "one", Field: "a"},
						To: domain.DashboardLinkTo{Filter: "gone001"}},
				},
			},
			field: "body.links[0].to.filter",
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			fields := check("Growth", &one.body)
			if fields[one.field] == "" {
				t.Fatalf("expected a complaint at %s, got %v", one.field, fields)
			}
		})
	}
}

func TestADateFilterCarriesItsTwoEnds(t *testing.T) {
	// A date filter names its operator `range`; the condition is written as `gte` and `lt` when the
	// panel runs. Refusing the word here would make every date filter unsavable.
	body := domain.DashboardBody{
		Panels: []domain.DashboardPanel{panel("one", "select 1 as a")},
		Filters: []domain.DashboardFilter{{
			ID: "day001", Slot: domain.DashboardSlot{Field: "ordered_on"}, Kind: "date", Op: "range",
			Default: json.RawMessage(`"last7d"`),
		}},
	}
	if fields := check("Growth", &body); len(fields) > 0 {
		t.Fatalf("a date filter was refused: %v", fields)
	}
}

func TestABoardIsBounded(t *testing.T) {
	body := domain.DashboardBody{}
	for at := 0; at < dashboardPanelsLimit+1; at++ {
		body.Panels = append(body.Panels, panel("p"+strings.Repeat("x", 1), "select 1 as a"))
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

func TestDashboardAcceptsNumericFilters(t *testing.T) {
	body := domain.DashboardBody{
		Panels:  []domain.DashboardPanel{panel("one", "select 1 as amount")},
		Filters: []domain.DashboardFilter{{ID: "abcd", Slot: domain.DashboardSlot{Field: "amount"}, Kind: "number", Op: "gte"}},
	}
	if fields := check("Numbers", &body); len(fields) > 0 {
		t.Fatalf("numeric conditions must not be rejected by save validation: %v", fields)
	}
}

func TestDashboardProviderOffersThreeToolsUnderAHeading(t *testing.T) {
	provider := DashboardProvider(nil)
	if got := provider.Name(); got != "dashboards" {
		t.Fatalf("provider named %q", got)
	}
	if !strings.HasPrefix(provider.Instructions(), "## Dashboards") {
		t.Fatalf("instructions do not start with a section heading: %q", provider.Instructions()[:40])
	}
	names := make([]string, 0, 3)
	for _, one := range provider.Tools() {
		names = append(names, one.Name())
	}
	want := "dashboard_list,dashboard_read,dashboard_create"
	if joined := strings.Join(names, ","); joined != want {
		t.Fatalf("tools %s, want %s", joined, want)
	}
}
