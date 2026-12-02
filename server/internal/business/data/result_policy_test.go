package data

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestAggregateOnlyQueryResult(t *testing.T) {
	sets := olapFixture()
	sales := sets["sales"]
	sales.ResultMode = domain.DatasetResultAggregate
	sales.Columns = append(sales.Columns, domain.DatasetColumn{Name: "happened_at", DataType: datasource.TypeDateTime, Temporal: true, Dimension: true, Filterable: true})
	for i := range sales.Columns {
		if sales.Columns[i].Name == "id" {
			sales.Columns[i].Dimension = false
		}
	}
	sales.Measures = []domain.DatasetMeasure{{Name: "units", Expression: "sum(qty)"}}
	cases := []struct{ sql, error string }{
		{"SELECT id FROM labels", ""},
		{"SELECT region FROM sales", "Return an aggregate"},
		{"SELECT DISTINCT region FROM sales", "Return an aggregate"},
		{"SELECT region FROM sales GROUP BY region", "Return an aggregate"},
		{"SELECT region FROM sales GROUP BY region HAVING count(*) > 0", "Return an aggregate"},
		{"SELECT id, count(*) AS n FROM sales GROUP BY 1", "not a dimension"},
		{"SELECT count(*) AS n FROM sales GROUP BY id", "not a dimension"},
		{"SELECT count(*) AS n FROM sales GROUP BY ROLLUP (region, id)", "not a dimension"},
		{"SELECT count(*) AS n FROM sales GROUP BY ROLLUP (region)", ""},
		{"SELECT region, count(*) AS n FROM sales GROUP BY region", ""},
		{"SELECT region, units FROM sales GROUP BY region", ""},
		{"SELECT upper(region) AS normalized, count(*) AS n FROM sales GROUP BY normalized", ""},
		{"SELECT count(*) AS n FROM sales WHERE part >= DATE '2026-11-15'", ""},
		{"SELECT happened_at, count(*) AS n FROM sales GROUP BY happened_at", ""},
		{"SELECT date_trunc('day', happened_at) AS day, count(*) AS n FROM sales GROUP BY day", ""},
		{"SELECT date_trunc('month', happened_at) AS month, count(*) AS n FROM sales GROUP BY month", ""},
		{"SELECT count(*) AS n FROM (SELECT region AS renamed FROM sales) s GROUP BY s.renamed", ""},
		{"SELECT count(*) AS n FROM (SELECT id AS region FROM sales) s GROUP BY s.region", "not a dimension"},
		{"SELECT count(*) AS n FROM (SELECT date_trunc('day', happened_at) AS day FROM sales) s GROUP BY s.day", ""},
		{"SELECT count(*) AS n FROM (SELECT id FROM sales LIMIT 1) s", "Return an aggregate"},
		{"SELECT sum(qty) OVER (ORDER BY region) AS n FROM sales", "Return an aggregate"},
		{"SELECT arg_max(region, happened_at) AS r FROM sales", "before selecting a row"},
		{"WITH stats AS (SELECT region, count(*) AS n FROM sales GROUP BY region) SELECT region, n FROM stats WHERE n > 1 ORDER BY n", ""},
		{"WITH stats AS (SELECT region, count(*) AS n FROM sales GROUP BY region) SELECT region FROM stats", "Return an aggregate"},
		{"WITH stats AS (SELECT region, count(*) AS n FROM sales GROUP BY region) SELECT region, n, rank() OVER (ORDER BY n) AS ranking FROM stats", ""},
		{"SELECT count(*) AS n FROM sales UNION ALL SELECT id + 0 AS n FROM labels", "Return an aggregate"},
		{"SELECT count(*) AS n FROM sales UNION ALL SELECT count(*) AS other FROM labels", ""},
		{"SELECT s.region, count(*) AS n FROM sales s JOIN labels l ON s.id = l.id GROUP BY s.region", ""},
		{"SELECT l.label, count(*) AS n FROM sales s JOIN labels l ON s.id = l.id GROUP BY l.label", ""},
		{"WITH stats AS (SELECT region, count(*) AS n FROM sales GROUP BY region) SELECT s.n, l.label FROM stats s CROSS JOIN labels l", "Return an aggregate"},
		{"SELECT l.label FROM labels l LEFT SEMI JOIN sales s ON l.id = s.id", "Return an aggregate"},
		{"SELECT count(*) AS n FROM labels l LEFT SEMI JOIN sales s ON l.id = s.id", ""},
	}
	for _, tc := range cases {
		t.Run(tc.sql, func(t *testing.T) {
			statement, fields := compileNested(t, datasource.PostgreSQL, tc.sql, sets)
			if tc.error == "" && (statement == "" || len(fields) != 0) {
				t.Fatalf("valid question: %s %v", statement, fields)
			}
			if tc.error != "" && (statement != "" || !strings.Contains(strings.Join(mapValues(fields), " "), tc.error)) {
				t.Fatalf("expected %q, got %s %v", tc.error, statement, fields)
			}
		})
	}
}

func TestAggregateOnlyLocalTableGroupsCount(t *testing.T) {
	dataset := &domain.Dataset{ID: "table", Slug: "regions", Kind: domain.DatasetTable,
		ResultMode: domain.DatasetResultAggregate,
		Rows:       [][]any{{"east"}, {"east"}, {"west"}},
		Columns:    []domain.DatasetColumn{{Name: "region", DataType: datasource.TypeText, Dimension: true, Filterable: true}},
	}
	declared := map[string]*domain.Dataset{dataset.Slug: dataset}
	query, err := sqlparse.Parse("SELECT region, count(*) AS n FROM regions GROUP BY region ORDER BY region")
	if err != nil {
		t.Fatal(err)
	}
	question, err := sqlparse.ToQuestion(query, declared)
	if err != nil {
		t.Fatal(err)
	}
	scope, fields := bindQuestion(question, declared)
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	if _, fields := compileQuestion(question, dialect.Local(), 1, scope); len(fields) != 0 {
		t.Fatal(fields)
	}
	names, rows, err := answerFrameQuestion(dataset, *question)
	if err != nil || !reflect.DeepEqual(names, []string{"region", "n"}) ||
		!reflect.DeepEqual(rows, [][]any{{"east", float64(2)}, {"west", float64(1)}}) {
		t.Fatalf("grouped local result = %v %v %v", names, rows, err)
	}
}

func TestAgentDatasetToolsApplyPublishedResultPolicy(t *testing.T) {
	service, state := newDatasetGroupService(t)
	dataset := state.items["orders"]
	dataset.ResultMode = domain.DatasetResultAggregate
	ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{
		Actor: &domain.User{ID: "reader", Role: domain.RoleMember}, GroupID: "team",
	})
	described, err := NewDatasetDescribeTool(service).Invoke(ctx, json.RawMessage(`{"dataset":"orders"}`))
	if err != nil {
		t.Fatal(err)
	}
	shape := described.(datasetShape)
	if shape.ResultMode != dataset.ResultMode {
		t.Fatalf("agent shape omitted the result policy: %+v", shape)
	}
	_, err = NewDatasetAskTool(service).Invoke(ctx, json.RawMessage(`{"sql":"SELECT id FROM orders"}`))
	if err == nil || state.reads["cache"] != 0 {
		t.Fatalf("agent detail request reached the result cache: %v %v", err, state.reads)
	}
}

func TestValueEnumerationUsesExistingFieldPermissions(t *testing.T) {
	region := domain.DatasetColumn{Name: "region", DataType: datasource.TypeText, Dimension: true, Filterable: true}
	if !enumerableColumn(region) {
		t.Fatal("a filterable dimension must be enumerable")
	}
	region.Dimension = false
	if enumerableColumn(region) {
		t.Fatal("filter permission must not expose values of a hidden field")
	}
	region.Dimension, region.Filterable = true, false
	if enumerableColumn(region) {
		t.Fatal("a dimension still needs filter permission to be enumerated")
	}
}

func TestNativeAggregateOnlyResults(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with native engine fixtures")
	}
	for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks, datasource.ClickHouse} {
		t.Run(string(engine), func(t *testing.T) {
			sets := olapFixture()
			sets["sales"].ResultMode = domain.DatasetResultAggregate
			sql := "WITH summary AS (SELECT region, count(*) AS n FROM sales GROUP BY region) SELECT region, n FROM summary ORDER BY region"
			compiled, fields := compileNested(t, engine, sql, sets)
			if len(fields) != 0 {
				t.Fatal(fields)
			}
			if got := strings.ReplaceAll(nativeSQL(t, engine, compiled+";"), "\t", "|"); got != "east|2\nwest|2" {
				t.Fatalf("aggregate result = %q, SQL = %s", got, compiled)
			}
		})
	}
}

func TestNativeAggregateOnlyTimeDimension(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with a PostgreSQL fixture")
	}
	events := &domain.Dataset{ID: "events", Slug: "events", Kind: domain.DatasetVirtual,
		DataSourceID: "one", ResultMode: domain.DatasetResultAggregate,
		Statement: "SELECT timestamp '2026-11-15 01:00:00' AS occurred_at UNION ALL " +
			"SELECT timestamp '2026-11-15 14:00:00'",
		Columns: []domain.DatasetColumn{{Name: "occurred_at", DataType: datasource.TypeDateTime,
			Temporal: true, Dimension: true, Filterable: true}},
	}
	for _, tc := range []struct{ key, want string }{
		{"occurred_at", "1\n1"},
		{"date_trunc('hour', occurred_at)", "1\n1"},
		{"date_trunc('day', occurred_at)", "2"},
	} {
		sql := "SELECT count(*) AS n FROM events GROUP BY " + tc.key + " ORDER BY n"
		compiled, fields := compileNested(t, datasource.PostgreSQL, sql, map[string]*domain.Dataset{"events": events})
		if len(fields) != 0 {
			t.Fatal(fields)
		}
		if got := nativeSQL(t, datasource.PostgreSQL, compiled+";"); got != tc.want {
			t.Fatalf("%s returned %q, want %q", tc.key, got, tc.want)
		}
	}
}
