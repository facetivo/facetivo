package dashboards

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
)

func zonedColumn(dataType string) domain.DatasetColumn {
	return domain.DatasetColumn{
		Name: "ordered_on", DataType: dataType, Temporal: true,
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
	where, _ := whereAndHaving(domain.DashboardPanel{}, conditions, decl, map[string]bool{})
	if len(where) != 2 || !strings.Contains(where[0], ">=") || !strings.Contains(where[1], " < ") {
		t.Fatalf("both date bounds must apply: %v", where)
	}
	duplicate := append(conditions, conditions[0])
	where, _ = whereAndHaving(domain.DashboardPanel{}, duplicate, decl, map[string]bool{})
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
		// An instant carries its own zone in the value, a day has no hours to shift, and a slice of
		// text is not a moment at all. Whatever is declared for them is not a clock to move into.
		{datasource.TypeInstant, "2026-11-03", "2026-11-03"},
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
	if got := inPanelZone("2026-11-03", bare, "Asia/Shanghai"); got != "2026-11-03" {
		t.Errorf("an undeclared column was moved: %q", got)
	}
}

// A grained dimension is bucketed in the panel's zone, not the column's.
func TestPanelZoneBucketsADimension(t *testing.T) {
	written, ok := dialect.For(datasource.PostgreSQL)
	if !ok {
		t.Fatal("no postgres dialect")
	}
	decl := &domain.Dataset{Slug: "orders", Columns: []domain.DatasetColumn{zonedColumn(datasource.TypeDateTime)}}
	expr := domain.Expr{Kind: domain.ExprColumn, Name: "ordered_on", Grain: domain.GrainDay, Zone: "Asia/Shanghai"}
	got, err := exprSQL(expr, decl, written)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(got, `date_trunc('day', at_time_zone('Asia/Shanghai', "ordered_on"))`) {
		t.Fatalf("the panel did not write a platform statement: %s", got)
	}
}

// The panel's zone reaches the filter through the same path a board's filter does.
func TestPanelZoneReachesConditions(t *testing.T) {
	decl := &domain.Dataset{Slug: "orders", SourceEngine: string(datasource.PostgreSQL),
		Columns: []domain.DatasetColumn{zonedColumn(datasource.TypeDateTime)}}
	panel := domain.DashboardPanel{TimeZone: "Asia/Shanghai", Filters: []domain.DashboardPanelFilter{
		{Field: "ordered_on", Op: domain.OpGte, Values: []string{"2026-11-03"}},
	}}
	where, _ := whereAndHaving(panel, nil, decl, map[string]bool{})
	if len(where) != 1 || !strings.Contains(where[0], "2026-11-02 16:00:00") {
		t.Fatalf("the boundary did not move: %v", where)
	}
}

// A boundary that moves stays a step back from now inside the statement, and says the same thing
// every time it is written. The answer is cached against the statement, so a boundary worked out
// into a timestamp would be a different question every minute — a cache that never hits.
func TestAMovingBoundaryStaysTheSameWords(t *testing.T) {
	decl := &domain.Dataset{Slug: "orders", SourceEngine: string(datasource.PostgreSQL),
		Columns: []domain.DatasetColumn{zonedColumn(datasource.TypeDateTime)}}
	cases := []struct{ span, want string }{
		{`now-1h`, `"ordered_on" >= date_sub('hour', 1, now())`},
		{`now-24h`, `"ordered_on" >= date_sub('hour', 24, now())`},
		{`now-7d`, `"ordered_on" >= date_sub('day', 7, now())`},
		{`now-4w`, `"ordered_on" >= date_sub('week', 4, now())`},
		{`now-3m`, `"ordered_on" >= date_sub('month', 3, now())`},
		{`now-12m`, `"ordered_on" >= date_sub('month', 12, now())`},
	}
	for _, one := range cases {
		panel := domain.DashboardPanel{Filters: []domain.DashboardPanelFilter{
			{Field: "ordered_on", Op: "last", Values: []string{one.span}},
		}}
		where, _ := whereAndHaving(panel, nil, decl, map[string]bool{})
		if len(where) != 1 || where[0] != one.want {
			t.Fatalf("%s: wrote %v", one.span, where)
		}
		// The same panel again, a moment later: the statement has to be the same one.
		again, _ := whereAndHaving(panel, nil, decl, map[string]bool{})
		if len(again) != 1 || again[0] != where[0] {
			t.Fatalf("%s: the same panel wrote %v and then %v", one.span, where, again)
		}
	}
}

// A span nobody offered, and a date somebody typed, are not steps back from now.
func TestOnlyASpanIsAStepBack(t *testing.T) {
	for _, one := range []string{"2026-11-03", "now-", "now-7y", "now-0d", "someday"} {
		if unit, count, ok := movedBy(one); ok {
			t.Fatalf("%q was read as %d %s back", one, count, unit)
		}
	}
	for one, want := range map[string]string{"now-7d": "day", "now-4w": "week", "now-12m": "month"} {
		if unit, _, ok := movedBy(one); !ok || unit != want {
			t.Fatalf("%q was read as %q", one, unit)
		}
	}
}
