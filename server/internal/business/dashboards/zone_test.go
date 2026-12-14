package dashboards

import (
	"reflect"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func zonedColumn(dataType string) domain.DatasetColumn {
	return domain.DatasetColumn{
		Name: "ordered_on", DataType: dataType, Temporal: true, Filterable: true,
		Format: []byte(`{"tz":"UTC"}`),
	}
}

// A panel in Shanghai means Shanghai midnight, and a reading written in UTC has to say so: the
// constant — never the column, which would throw the index away — is respelled in the clock the
// column was written in. Nothing else has a clock to be moved into.
func TestDateBoundsAndMultipleConditionsOnOneColumnSurvive(t *testing.T) {
	decl := &domain.Dataset{Slug: "orders", SourceEngine: string(datasource.PostgreSQL),
		Columns: []domain.DatasetColumn{zonedColumn(datasource.TypeDateTime)}}
	conditions := []panelCondition{
		{Field: "ordered_on", Op: "gte", Values: []string{"2026-11-03"}},
		{Field: "ordered_on", Op: "lt", Values: []string{"2026-11-04"}},
	}
	where, _ := panelPredicates(structuredPanelQuery{}, conditions, decl, nil)
	if len(where) != 2 || where[0].Op != domain.OpGte || where[1].Op != domain.OpLt {
		t.Fatalf("both date bounds must apply: %v", where)
	}
	duplicate := append(conditions, conditions[0])
	where, _ = panelPredicates(structuredPanelQuery{}, duplicate, decl, nil)
	if len(where) != 2 {
		t.Fatalf("only exactly duplicate conditions should be removed: %v", where)
	}
}

func TestPanelZoneMovesTheFilterConstant(t *testing.T) {
	cases := []struct {
		dataType string
		value    string
		want     string
	}{
		{datasource.TypeDateTime, "2026-11-03", "2026-11-02 16:00:00"},
		{datasource.TypeDateTime, "2026-11-03 08:30:00", "2026-11-03 00:30:00"},
		{datasource.TypeDateTime, "US", "US"}, // not a moment: left alone
		{datasource.TypeInstant, "2026-11-03", "2026-11-03T00:00:00+08:00"},
		// Native dates and ordinary text retain their date or text value.
		{datasource.TypeDate, "2026-11-03", "2026-11-03"},
		{datasource.TypeText, "2026-11-03", "2026-11-03"},
	}
	for _, one := range cases {
		got := inPanelZone(one.value, zonedColumn(one.dataType), "Asia/Shanghai")
		if got != one.want {
			t.Errorf("%s %q: got %q, want %q", one.dataType, one.value, got, one.want)
		}
	}
	// A reading nobody placed keeps the statement it always had: only a person can say which clock
	// wrote the value down.
	bare := domain.DatasetColumn{Name: "ordered_on", DataType: datasource.TypeDateTime,
		NativeType: "timestamp without time zone", Temporal: true}
	if got := inPanelZone("2026-11-03", bare, "Asia/Shanghai"); got != "2026-11-03 00:00:00" {
		t.Errorf("an undeclared column was moved: %q", got)
	}
}

// A grained dimension is bucketed in the panel's zone, not the column's.
func TestPanelZoneBucketsADimension(t *testing.T) {
	panel := structuredPanelQuery{TimeZone: "Asia/Shanghai", Question: []byte(`{
		"select":[{"key":"day","expr":{"kind":"column","name":"ordered_on","grain":"day"}}],
		"order":[{"expr":{"kind":"column","name":"ordered_on","grain":"day"}}]}`)}
	query, err := panelQuestion(panel, nil, nil)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if query.Select[0].Expr.Zone != panel.TimeZone || query.Order[0].Expr.Zone != panel.TimeZone {
		t.Fatalf("time zone was lost: %+v", query)
	}
}

// The panel's zone reaches the filter through the same path a board's filter does.
func TestPanelZoneReachesConditions(t *testing.T) {
	decl := &domain.Dataset{Slug: "orders", SourceEngine: string(datasource.PostgreSQL),
		Columns: []domain.DatasetColumn{zonedColumn(datasource.TypeDateTime)}}
	panel := structuredPanelQuery{TimeZone: "Asia/Shanghai"}
	conditions := []panelCondition{
		{Field: "ordered_on", Op: domain.OpGte, Values: []string{"2026-11-03"}},
	}
	where, _ := panelPredicates(panel, conditions, decl, nil)
	if len(where) != 1 || where[0].Args[1].Value != "2026-11-02 16:00:00" {
		t.Fatalf("the boundary did not move: %v", where)
	}
}

func TestStructFilterUsesTheLeafTypeAndPermissions(t *testing.T) {
	decl := &domain.Dataset{Columns: []domain.DatasetColumn{
		{Name: "delivery", DataType: datasource.TypeStruct, Filterable: true, Fields: []domain.DatasetColumn{
			zonedColumn(datasource.TypeDateTime),
			{Name: "private", DataType: datasource.TypeText},
			{Name: "items", DataType: datasource.TypeArray, Element: &domain.DatasetColumn{
				DataType: datasource.TypeStruct, Fields: []domain.DatasetColumn{zonedColumn(datasource.TypeDateTime)},
			}},
		}},
	}}
	panel := structuredPanelQuery{TimeZone: "Asia/Shanghai"}
	condition := panelCondition{Field: "delivery.ordered_on", Op: domain.OpGte, Values: []string{"2026-11-03"}}
	where, err := panelPredicates(panel, []panelCondition{condition}, decl, nil)
	if err != nil || len(where) != 1 || where[0].Args[0].Kind != domain.ExprField ||
		where[0].Args[0].OutputName() != condition.Field || where[0].Args[1].Value != "2026-11-02 16:00:00" {
		t.Fatalf("the filter did not resolve the leaf in its own timezone: %+v, %v", where, err)
	}
	for _, path := range []string{"delivery.private", "delivery.unknown", "delivery.items.ordered_on"} {
		condition.Field = path
		if _, err := panelPredicates(panel, []panelCondition{condition}, decl, nil); err == nil {
			t.Fatalf("accepted unsupported field %q", path)
		}
	}
}

// A boundary that moves stays a step back from now inside the statement, and says the same thing
// every time it is written. The answer is cached against the statement, so a boundary worked out
// into a timestamp would be a different question every minute — a cache that never hits.
func TestAMovingBoundaryStaysTheSameWords(t *testing.T) {
	decl := &domain.Dataset{Slug: "orders", SourceEngine: string(datasource.PostgreSQL),
		Columns: []domain.DatasetColumn{zonedColumn(datasource.TypeDateTime)}}
	for _, span := range []string{"now-1h", "now-24h", "now-7d", "now-4w", "now-3m", "now-12m"} {
		panel := structuredPanelQuery{}
		conditions := []panelCondition{
			{Field: "ordered_on", Op: "last", Values: []string{span}},
		}
		where, _ := panelPredicates(panel, conditions, decl, nil)
		if len(where) != 2 || where[0].Op != domain.OpGte || where[0].Args[1].Fn != "date_sub" ||
			where[0].Args[1].Args[2].Fn != "now" || where[1].Op != domain.OpLte || where[1].Args[1].Fn != "now" {
			t.Fatalf("%s: produced %+v", span, where)
		}
		again, _ := panelPredicates(panel, conditions, decl, nil)
		if !reflect.DeepEqual(again, where) {
			t.Fatalf("%s: the predicate changed: %+v and %+v", span, where, again)
		}
	}
}

// A span nobody offered, and a date somebody typed, are not steps back from now.
func TestOnlyASpanIsAStepBack(t *testing.T) {
	for _, one := range []string{"2026-11-03", "now-", "now-7x", "now-0d", "someday"} {
		if unit, count, ok := movedBy(one); ok {
			t.Fatalf("%q was read as %d %s back", one, count, unit)
		}
	}
	for one, want := range map[string]string{"now-7d": "day", "now-4w": "week", "now-12m": "month", "now-2q": "quarter", "now-1y": "year"} {
		if unit, _, ok := movedBy(one); !ok || unit != want {
			t.Fatalf("%q was read as %q", one, unit)
		}
	}
}
