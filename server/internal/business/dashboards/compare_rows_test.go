package dashboards

import (
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/business/data/testquery"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

func TestRankedComparisonReadsTheCurrentGroupsAtTheirEarlierRank(t *testing.T) {
	decl := testquery.Fixture()
	// The actor may display this dimension but cannot add a row predicate on it.
	decl["orders"].Columns[0].Filterable = false
	panel := structuredPanelQuery{Dataset: "orders", Question: []byte(`{
		"select":[{"key":"client","expr":{"kind":"column","name":"id"}},{"key":"n","expr":{"kind":"call","fn":"count"}}],
		"group":[1],"order":[{"expr":{"kind":"column","name":"n"},"desc":true}],"limit":1,"offset":3
	}`)}
	bounds := []panelCondition{{Field: "born_on", Op: "range", Values: []string{"2026-11-01", "2026-11-30"}}, {Field: "status", Op: "eq", Values: []string{"paid"}}}
	spec := compareSpec{TimeField: "born_on", Keys: []string{"client"}, Kinds: []string{comparePrevious, compareYoY}}
	got, err := comparePeriods(spec, "", bounds, day("2026-12-01"), queryplan.Moment{}, func(period *span, lookup *comparisonRows) (*domain.QueryResult, error) {
		conditions := bounds
		if lookup != nil {
			conditions = append(withoutTime(bounds, spec.TimeField), spanConditions(spec.TimeField, *period)...)
		}
		panel.baseline = lookup
		q, err := panelQuestion(panel, conditions, decl["orders"])
		if err != nil {
			t.Fatal(err)
		}
		q.From.Dataset = "orders"
		for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.StarRocks, datasource.ClickHouse} {
			sql, fields := testquery.Resolve(t, engine, decl, q)
			sql = testquery.Unquoted(sql)
			if len(fields) > 0 || !strings.Contains(sql, "status = 'paid'") || !strings.Contains(sql, "LIMIT 1") || !strings.Contains(sql, period.period().From) {
				t.Fatalf("%s changed the panel: %s %v", engine, sql, fields)
			}
			if lookup == nil {
				if !strings.Contains(sql, "OFFSET 3") || strings.Contains(sql, "HAVING") {
					t.Fatalf("current ranking changed: %s", sql)
				}
			} else if !strings.Contains(sql, "HAVING id = 'west'") || strings.Contains(sql, "OFFSET") {
				t.Fatalf("earlier query ranked unrelated groups: %s", sql)
			}
		}
		count := 43
		if lookup != nil {
			count = 37
		}
		return &domain.QueryResult{Columns: []string{"client", "n"}, Rows: [][]any{{"west", count}}}, nil
	})
	if err != nil || got.Current.Rows[0][1] != 43 || got.Previous[comparePrevious][0][1] != 37 || got.Previous[compareYoY][0][1] != 37 {
		t.Fatalf("comparison: %+v, %v", got, err)
	}
}

func TestRankedComparisonKeepsWholeTuplesAndNulls(t *testing.T) {
	decl := testquery.Fixture()
	d := testquery.Column("born_on")
	d.Grain = domain.GrainDay
	q := domain.Question{From: domain.Source{Dataset: "orders"}, Select: []domain.Select{
		{Expr: testquery.Column("status"), Key: "region"}, {Expr: d, Key: "period"}, {Expr: testquery.Call("count"), Key: "n"},
	}, Group: []int{1, 2}, Limit: 2}
	m := comparisonRows{keys: []string{"region"}, timeKey: "period", loc: time.UTC, storage: queryplan.Moment{DataType: datasource.TypeDate},
		back:    func(d time.Time) time.Time { return shiftGrain(d, "month", -1) },
		current: &domain.QueryResult{Columns: []string{"region", "period", "n"}, Rows: [][]any{{"O'Brien", "2026-03-27", 2}, {nil, "2026-03-30", 6}}}}
	m.matchGroups(&q, decl["orders"])
	if len(q.Having) != 1 || q.Having[0].Op != domain.OpOr || q.Having[0].Args[0].Op != domain.OpAnd || q.Having[0].Args[1].Op != domain.OpAnd {
		t.Fatalf("expected two complete tuples: %+v", q.Having)
	}
	for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.StarRocks, datasource.ClickHouse} {
		sql, fields := testquery.Resolve(t, engine, decl, q)
		if len(fields) > 0 || !strings.Contains(sql, "IS NULL") || !strings.Contains(sql, "2026-02-27") || !strings.Contains(sql, "2026-02-28") {
			t.Fatalf("lost a key: %s %v", sql, fields)
		}
	}
	before := &domain.QueryResult{Columns: m.current.Columns, Rows: [][]any{{"<nil>", "2026-02-28", 8}, {nil, "2026-02-28", 12}}}
	if rows := align(m.current, before, m.keys, m.timeKey, m.back, m.loc, m.storage); rows[0] != nil || rows[1][2] != 12 {
		t.Fatalf("ambiguous null: %v", rows)
	}
}

func TestLargeOrWindowedBaselineIsNeverReportedAsAnEmptyMatch(t *testing.T) {
	q := domain.Question{Select: []domain.Select{{Expr: testquery.Column("status")}, {Expr: domain.Expr{Kind: domain.ExprCall, Fn: "rank", Window: &domain.Window{}}}}, Group: []int{1}, Limit: 1, Offset: 7}
	m := comparisonRows{current: &domain.QueryResult{Columns: []string{"status", "rank"}, Rows: [][]any{{"west", 8}}}, keys: []string{"status"}}
	m.matchGroups(&q, testquery.Fixture()["orders"])
	if len(q.Having) != 0 || q.Limit != compiler.MaxRows || q.Offset != 0 {
		t.Fatalf("changed the set over which a window runs: %+v", q)
	}
	previous := &domain.QueryResult{Rows: make([][]any, compiler.MaxRows)}
	if !m.incomplete(previous, [][]any{nil}) || m.incomplete(previous, [][]any{{"west", 2}}) {
		t.Fatal("lost the distinction between a match and an inconclusive read")
	}
	previous.Rows = previous.Rows[:1]
	if m.incomplete(previous, [][]any{nil}) {
		t.Fatal("a missing row on a complete read is a true empty match")
	}
	previous.Truncated = true
	if !m.incomplete(previous, [][]any{nil}) {
		t.Fatal("unresolved result on a truncated read")
	}
}
