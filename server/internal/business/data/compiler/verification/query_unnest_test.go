package verification

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func expandedDatasetFixture() map[string]*domain.Dataset {
	items := &domain.DatasetColumn{DataType: "struct", Fields: []domain.DatasetColumn{
		{Name: "sku", DataType: "number", Dimension: true, Filterable: true, Aggregatable: true},
		{Name: "cost", DataType: "number"},
		{Name: "internal_values", DataType: "array", Element: &domain.DatasetColumn{DataType: "number"}},
	}}
	return map[string]*domain.Dataset{"orders": {
		ID: "orders", Slug: "orders", Kind: domain.DatasetVirtual,
		Statement: "SELECT 1 AS id, [named_struct('sku',1,'cost',9),named_struct('sku',2,'cost',8)] AS items, [10,11,12] AS payments",
		Columns: []domain.DatasetColumn{
			{Name: "id", DataType: "number", Dimension: true, Filterable: true},
			{Name: "items", DataType: "array", Element: items},
			{Name: "payments", DataType: "array",
				Element: &domain.DatasetColumn{DataType: "number", Dimension: true, Filterable: true, Aggregatable: true}},
		},
	}}
}

func TestDatasetArrayExpansionPreservesFieldPermissions(t *testing.T) {
	datasets := expandedDatasetFixture()
	const join = " FROM orders AS o CROSS JOIN UNNEST(o.items) AS i(item)"
	const two = join + " CROSS JOIN UNNEST(o.payments) AS p(payment)"
	for _, engine := range []datasource.Engine{datasource.StarRocks, datasource.PostgreSQL} {
		for _, query := range []string{
			"SELECT count(*) AS n" + join,
			"SELECT count(i.item.cost) AS n" + join,
			"SELECT count(distinct i.item.cost) AS n" + join,
			"SELECT i.item.sku, count(i.item.sku) AS n" + join + " GROUP BY 1",
			"SELECT i.item.sku" + join + " INNER JOIN orders AS other ON other.id = i.item.sku",
			"SELECT i.item.sku, p.payment" + two + " WHERE p.payment > 10 ORDER BY 1, 2",
			"SELECT p.*" + two,
			"WITH a AS (SELECT items AS items FROM orders) SELECT i.item.sku FROM a CROSS JOIN UNNEST(a.items) AS i(item)",
			"WITH a AS (SELECT i.item AS line" + join + ") SELECT a.line.sku FROM a",
			"WITH a AS (SELECT i.item.cost AS c" + join + ") SELECT count(distinct a.c) AS n FROM a",
			"WITH a AS (SELECT i.item AS line" + join + ") SELECT count(a.line.cost) AS n FROM a",
			"SELECT count(*) AS n" + join + " CROSS JOIN UNNEST(i.item.internal_values) AS v(value)",
		} {
			t.Run(string(engine)+"/"+query, func(t *testing.T) {
				if statement, fields := compileNested(t, engine, query, datasets); statement == "" || len(fields) != 0 {
					t.Fatalf("authorized array expansion refused: %v", fields)
				}
			})
		}
	}
	for _, query := range []string{
		"SELECT i.item" + join,
		"SELECT i.*" + join,
		"SELECT i.item.cost" + join,
		"SELECT i.item.unpublished" + join,
		"SELECT count(*) AS n" + join + " WHERE i.item.cost = 9",
		"SELECT count(CASE WHEN i.item.cost = 9 THEN 1 END) AS n" + join,
		"SELECT sum(i.item.cost) AS n" + join,
		"SELECT o.id" + join + " ORDER BY i.item.cost",
		"SELECT o.id" + join + " INNER JOIN orders AS other ON other.id = i.item.cost",
		"WITH a AS (SELECT i.item.cost AS c" + join + ") SELECT count(*) AS n FROM a INNER JOIN orders AS o ON o.id = a.c",
		"SELECT count(*) AS n FROM orders AS o CROSS JOIN UNNEST(coalesce(o.items, o.items)) AS i(item)",
		"SELECT count(*) AS n FROM orders AS o CROSS JOIN UNNEST(p.payments) AS i(item) CROSS JOIN orders AS p",
	} {
		t.Run(query, func(t *testing.T) {
			if statement, fields := compileNested(t, datasource.StarRocks, query, datasets); statement != "" || len(fields) == 0 {
				t.Fatalf("unauthorized array use compiled: %s", statement)
			}
		})
	}
	if statement, fields := compileNested(t, datasource.MySQL, "SELECT count(*) AS n"+join, datasets); statement != "" || !strings.Contains(fmt.Sprint(fields), "does not support dataset array expansion") {
		t.Fatalf("unsupported dialect did not refuse the operation: %s %v", statement, fields)
	}
}

func TestDatasetArrayExpansionWithoutElementDeclaration(t *testing.T) {
	datasets := expandedDatasetFixture()
	datasets["orders"].Columns[1].Element = nil
	const join = " FROM orders AS o CROSS JOIN UNNEST(o.items) AS i(item)"
	for _, query := range []string{
		"SELECT count(*) AS n" + join,
		"SELECT o.id" + join,
		"WITH a AS (SELECT items AS items FROM orders) SELECT count(*) AS n FROM a CROSS JOIN UNNEST(a.items) AS i(item)",
	} {
		if statement, fields := compileNested(t, datasource.StarRocks, query, datasets); statement == "" || len(fields) != 0 {
			t.Fatalf("expanding a legacy array was refused: %v", fields)
		}
	}
	for _, query := range []string{
		"SELECT i.item" + join,
		"SELECT i.item.sku" + join,
		"SELECT count(*) AS n" + join + " WHERE i.item IS NULL",
		"WITH a AS (SELECT i.item AS line" + join + ") SELECT a.line FROM a",
	} {
		if statement, fields := compileNested(t, datasource.StarRocks, query, datasets); statement != "" || len(fields) == 0 {
			t.Fatalf("an undeclared value became usable: %s", statement)
		}
	}
}

func TestDatasetArrayExpansionRejectsOtherShapes(t *testing.T) {
	for _, query := range []string{
		"SELECT count(*) AS n FROM UNNEST(items) AS i(item)",
		"SELECT count(*) AS n FROM orders AS o JOIN UNNEST(o.items) AS i(item) ON true",
		"SELECT count(*) AS n FROM orders AS o CROSS JOIN UNNEST(o.items, o.payments) AS i(item)",
		"SELECT count(*) AS n FROM orders AS o CROSS JOIN UNNEST(o.items) AS i(item) WITH ORDINALITY",
	} {
		if _, err := sqlparse.Parse(query); err == nil {
			t.Errorf("unsupported array expansion parsed: %s", query)
		}
	}
}

func TestDorisArrayExpansion(t *testing.T) {
	datasets := expandedDatasetFixture()
	const from = " FROM orders AS o CROSS JOIN UNNEST(o.payments) AS p(payment)"
	statement, fields := compileNested(t, datasource.Doris,
		"SELECT p.payment, count(*) AS n"+from+" WHERE p.payment > 10 GROUP BY 1 ORDER BY 1", datasets)
	if len(fields) != 0 || !strings.Contains(statement, "`p`.`payment` AS `payment`") ||
		!strings.Contains(statement, "LATERAL VIEW EXPLODE(`o`.`payments`) `p` AS `payment`") ||
		!strings.Contains(statement, "WHERE `p`.`payment` > 10") {
		t.Fatalf("Doris array expansion did not bind its element column: %s %v", statement, fields)
	}
	statement, fields = compileNested(t, datasource.Doris,
		"SELECT count(*) AS n"+from+" CROSS JOIN UNNEST(o.items) AS i(item)", datasets)
	if len(fields) != 0 || !strings.Contains(statement, "`p` AS `payment` LATERAL VIEW EXPLODE(`o`.`items`) `i` AS `item`") {
		t.Fatalf("Doris did not emit independent expansions: %s %v", statement, fields)
	}
	*datasets["orders"].Columns[2].Element = domain.DatasetColumn{DataType: datasource.TypeNumber}
	for _, query := range []string{
		"SELECT p.payment" + from,
		"SELECT sum(p.payment) AS n" + from,
		"SELECT count(*) AS n" + from + " WHERE p.payment = 10",
	} {
		if sql, fields := compileNested(t, datasource.Doris, query, datasets); sql != "" || len(fields) == 0 {
			t.Fatalf("Doris allowed a use not declared for its element: %s %v", sql, fields)
		}
	}
}

func TestNativeDorisArrayExpansion(t *testing.T) {
	dsn := os.Getenv("FACETIVO_NATIVE_SQL_DORIS_DSN")
	if dsn == "" {
		t.Skip("set FACETIVO_NATIVE_SQL_DORIS_DSN to a local Doris instance")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	datasets := expandedDatasetFixture()
	datasets["orders"].Statement = "SELECT [1, CAST(NULL AS INT), 2] AS payments, [named_struct('sku', 10), named_struct('sku', 11)] AS items " +
		"UNION ALL SELECT CAST(NULL AS ARRAY<INT>), [named_struct('sku', 12)] " +
		"UNION ALL SELECT CAST([] AS ARRAY<INT>), [named_struct('sku', 13)]"
	datasets["orders"].Columns[1].Element.Fields = datasets["orders"].Columns[1].Element.Fields[:1]
	statement, fields := compileNested(t, datasource.Doris,
		"SELECT count(*) AS n, count(p.payment) AS nonnull, sum(p.payment) AS total FROM orders AS o "+
			"CROSS JOIN UNNEST(o.payments) AS p(payment) CROSS JOIN UNNEST(o.items) AS i(item)", datasets)
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	var rows, nonnull, total int
	if err := db.QueryRowContext(t.Context(), statement).Scan(&rows, &nonnull, &total); err != nil {
		t.Fatalf("Doris could not run array expansion: %v\n%s", err, statement)
	}
	if rows != 6 || nonnull != 4 || total != 6 {
		t.Fatalf("expanded rows = %d, non-null values = %d, sum = %d", rows, nonnull, total)
	}
}

func TestNativeDatasetArrayExpansion(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with local datasource test containers running")
	}
	for _, engine := range []datasource.Engine{datasource.StarRocks, datasource.PostgreSQL} {
		t.Run(string(engine), func(t *testing.T) {
			datasets := expandedDatasetFixture()
			var setup string
			separator := "\t"
			if engine == datasource.PostgreSQL {
				separator = "|"
				setup = "CREATE TEMP TABLE array_test (x int); CREATE TYPE pg_temp.line AS (sku integer, cost integer); "
				datasets["orders"].Statement = "SELECT 1 AS id, ARRAY[ROW(1,9)::pg_temp.line,ROW(2,8)::pg_temp.line] AS items, ARRAY[10,11,12] AS payments"
			}
			query := "WITH rows AS (SELECT i.item AS line, p.payment FROM orders AS o " +
				"CROSS JOIN UNNEST(o.items) AS i(item) CROSS JOIN UNNEST(o.payments) AS p(payment)) " +
				"SELECT r.line.sku, sum(r.payment) AS total, count(*) AS n, count(distinct r.line.cost) AS cost_count " +
				"FROM rows AS r GROUP BY 1 ORDER BY 1"
			statement, fields := compileNested(t, engine, query, datasets)
			if len(fields) != 0 {
				t.Fatal(fields)
			}
			if got := nativeSQL(t, engine, setup+statement+";"); got != strings.ReplaceAll("1\t33\t3\t1\n2\t33\t3\t1", "\t", separator) {
				t.Fatalf("array expansion did not preserve the expected rows: %q", got)
			}
			if engine == datasource.PostgreSQL {
				datasets["orders"].Statement = "SELECT ARRAY[1,NULL,2] AS payments UNION ALL SELECT NULL::int[] UNION ALL SELECT ARRAY[]::int[]"
			} else {
				datasets["orders"].Statement = "SELECT [1, CAST(NULL AS INT), 2] AS payments UNION ALL SELECT CAST(NULL AS ARRAY<INT>) UNION ALL SELECT CAST([] AS ARRAY<INT>)"
			}
			datasets["orders"].Columns = datasets["orders"].Columns[2:]
			datasets["orders"].Columns[0].Element = nil
			statement, fields = compileNested(t, engine, "SELECT count(*) AS n, count(p.payment) AS counted FROM orders AS o CROSS JOIN UNNEST(o.payments) AS p(payment)", datasets)
			if len(fields) != 0 {
				t.Fatal(fields)
			}
			if got := nativeSQL(t, engine, statement+";"); got != "3"+separator+"2" {
				t.Fatalf("unexpected behavior for null and empty arrays or null elements: %q", got)
			}
		})
	}
}
