package verification

import (
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
	"github.com/google/uuid"
)

func olapFixture() map[string]*domain.Dataset {
	number := func(name string) domain.DatasetColumn {
		return domain.DatasetColumn{Name: name, DataType: datasource.TypeNumber, Dimension: true, Filterable: true, Aggregatable: true}
	}
	text := func(name string) domain.DatasetColumn {
		return domain.DatasetColumn{Name: name, DataType: datasource.TypeText, Dimension: true, Filterable: true}
	}
	part := number("part")
	part.Temporal, part.Format = true, []byte(`{"kind":"layout","layout":"20060102"}`)
	legacy := text("legacy")
	legacy.Temporal, legacy.Format = true, []byte(`{"kind":"layout","layout":"02/01/2006"}`)
	return map[string]*domain.Dataset{
		"sales": {
			ID: "sales", Slug: "sales", Kind: domain.DatasetVirtual, DataSourceID: "one", DomainID: testquery.DomainID,
			Statement: "SELECT 1 AS id, 1 AS qty, 'east' AS region, 'paid' AS status, 20261109 AS part, '09/11/2026' AS legacy, 'x' AS private_value " +
				"UNION ALL SELECT 2, 1, 'east', 'open', 20261115, '15/11/2026', 'y' " +
				"UNION ALL SELECT 3, 2, 'west', 'paid', 20261116, '16/11/2026', 'z' " +
				"UNION ALL SELECT 4, 2, 'west', NULL, 20261201, '01/12/2026', 'z'",
			Columns: []domain.DatasetColumn{number("id"), number("qty"), text("region"), text("status"),
				part, legacy, {Name: "private_value", DataType: datasource.TypeText}},
		},
		"labels": {
			ID: "labels", Slug: "labels", Kind: domain.DatasetVirtual, DataSourceID: "one", DomainID: testquery.DomainID,
			Statement: "SELECT 1 AS id, 'one' AS label UNION ALL SELECT 1, 'one again' UNION ALL SELECT 2, 'two'",
			Columns:   []domain.DatasetColumn{number("id"), text("label")},
		},
	}
}

func TestOLAPRelationsAndExpressionsRetainPermissions(t *testing.T) {
	for _, one := range []struct{ sql, refusal string }{
		{"SELECT private_value AS v FROM sales UNION ALL SELECT status FROM sales", "not a dimension"},
		{"SELECT count_distinct(private_value) AS n FROM sales", "Use COUNT(DISTINCT value)"},
		{"SELECT count(DISTINCT upper(private_value)) AS n FROM sales", "does not allow a condition"},
		{"SELECT count(DISTINCT region) OVER (ORDER BY id) AS n FROM sales", "not supported as a window function"},
		{"SELECT id FROM sales UNION ALL SELECT label FROM labels", "incompatible types"},
		{"SELECT id, qty FROM sales UNION ALL SELECT id FROM labels", "same number of columns"},
		{"SELECT sum(qty) AS n FROM sales GROUP BY private_value", "not a dimension"},
		{"SELECT count(*) FILTER (WHERE private_value = 'x') AS n FROM sales", "does not allow a condition"},
		{"SELECT row_number() OVER (ORDER BY private_value) AS n FROM sales", "not a dimension"},
		{"SELECT lag(private_value) OVER (ORDER BY id) AS v FROM sales", "not a dimension"},
		{"SELECT arg_max(private_value, id) AS v FROM sales", "not a dimension"},
		{"SELECT CAST(private_value AS text) AS v FROM sales", "not a dimension"},
		{"SELECT l.label FROM sales s LEFT SEMI JOIN labels l ON s.id = l.id", "not a source"},
		{"SELECT id FROM sales WHERE legacy >= DATE '2026-11-15'", "time layout"},
		{"SELECT percentile(qty, 1.1) AS p FROM sales", "between 0 and 1"},
	} {
		t.Run(one.sql, func(t *testing.T) {
			got, fields := compileNested(t, datasource.StarRocks, one.sql, olapFixture())
			for _, message := range fields {
				if strings.Contains(message, one.refusal) {
					return
				}
			}
			t.Fatalf("missing refusal %q, got %q %v", one.refusal, got, fields)
		})
	}
	fixture := olapFixture()
	query, err := sqlparse.Parse("SELECT id FROM sales UNION ALL SELECT id FROM labels")
	if err != nil {
		t.Fatal(err)
	}
	bound, err := sqlparse.ToQuestion(query, fixture)
	if err != nil {
		t.Fatal(err)
	}
	if _, fields := testquery.ResolveInDomain(t, datasource.StarRocks, fixture, *bound, ""); !strings.Contains(fields["from.dataset"], "Select a data domain") {
		t.Fatalf("union branches dropped the domain check: %v", fields)
	}
	fixture["labels"].DataSourceID = "two"
	if _, fields := testquery.ResolveInDomain(t, datasource.StarRocks, fixture, *bound, testquery.DomainID); !strings.Contains(fields["from.dataset"], "another connection") {
		t.Fatalf("union branches dropped the connection check: %v", fields)
	}
	fixture["sales"].DomainID = ""
	if compiled, fields := compileNested(t, datasource.StarRocks, "SELECT a.id FROM sales a JOIN sales b ON a.id = b.id", fixture); len(fields) != 0 || compiled == "" {
		t.Fatalf("aliases of the same standalone dataset must remain allowed: %v", fields)
	}
}

func TestCTEReferencesBindEachDefinitionOnce(t *testing.T) {
	statement := "WITH a AS (SELECT id FROM sales), b AS (SELECT l.id FROM a l JOIN a r ON l.id=r.id), " +
		"c AS (SELECT l.id FROM b l JOIN b r ON l.id=r.id) SELECT l.id FROM c l JOIN c r ON l.id=r.id"
	parsed, err := sqlparse.Parse(statement)
	if err != nil {
		t.Fatal(err)
	}
	question, err := sqlparse.ToQuestion(parsed, olapFixture())
	if err != nil {
		t.Fatal(err)
	}
	if len(question.With) != 3 || question.From.Query != nil || question.Joins[0].Source.Query != nil {
		t.Fatalf("CTE definitions were copied into the reference tree: %+v", question)
	}
	for i, one := range question.With {
		if i > 0 && (one.Query.From.Query != nil || one.Query.Joins[0].Source.Query != nil) {
			t.Fatalf("definition %s repeated an earlier CTE body", one.Name)
		}
	}
}

func TestNativeOLAPQuerySemantics(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with local datasource test containers running")
	}
	type nativeCase struct{ title, sql, want string }
	for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.StarRocks, datasource.ClickHouse, datasource.MySQL} {
		t.Run(string(engine), func(t *testing.T) {
			sets := olapFixture()
			queries := []nativeCase{
				{"distinct", "SELECT DISTINCT region FROM sales ORDER BY region", "east\nwest"},
				{"distinct count", "SELECT count(DISTINCT status) AS n, count(DISTINCT region) FILTER (WHERE status = 'paid') AS paid_regions FROM sales", "2|2"},
				{"set ordering", "SELECT id AS ref FROM sales UNION ALL SELECT id FROM labels ORDER BY ref DESC LIMIT 3", "4\n3\n2"},
				{"set null inference", "WITH values_per_row AS (SELECT NULL AS value FROM sales WHERE id = 1 UNION ALL SELECT NULL AS other_value FROM sales WHERE id = 2 UNION ALL SELECT id FROM sales WHERE id = 3) SELECT coalesce(value, 0) AS shown FROM values_per_row ORDER BY shown DESC", "3\n0\n0"},
				{"group by hidden key", "SELECT sum(qty) AS total FROM sales GROUP BY region ORDER BY total", "2\n4"},
				{"having alias", "SELECT region, sum(qty) AS total FROM sales GROUP BY region HAVING total > 2", "west|4"},
				{"aggregate filter", "SELECT count(*) FILTER (WHERE status = 'paid') AS paid, count(*) AS all_count FROM sales", "2|4"},
				{"null branch", "SELECT count(CASE WHEN status = 'paid' THEN id ELSE NULL END) AS n FROM sales", "2"},
				{"null-safe comparison", "SELECT id FROM sales WHERE status IS DISTINCT FROM 'paid' ORDER BY id", "2\n4"},
				{"null ordering", "SELECT id FROM sales ORDER BY status DESC NULLS FIRST, id", "4\n1\n3\n2"},
				{"top within subquery", "SELECT top_sales.id FROM (SELECT id FROM sales ORDER BY qty DESC, id LIMIT 1) top_sales", "3"},
				{"zero limit", "SELECT id FROM sales LIMIT 0", ""},
				{"partition literal", "SELECT id FROM sales WHERE part >= DATE '2026-11-15' AND part < DATE '2026-12-01' ORDER BY id", "2\n3"},
				{"non-sorted equality", "SELECT id FROM sales WHERE legacy = DATE '2026-12-01'", "4"},
				{"semi join", "SELECT s.id FROM sales s LEFT SEMI JOIN labels l ON s.id = l.id ORDER BY s.id", "1\n2"},
				{"anti join", "SELECT s.id FROM sales s LEFT ANTI JOIN labels l ON s.id = l.id ORDER BY s.id", "3\n4"},
				{"outer null", "SELECT count(l.id) AS matched, count(*) AS total FROM sales s LEFT JOIN labels l ON s.id = l.id", "3|5"},
				{"rank per region", "WITH ranks AS (SELECT id, row_number() OVER (PARTITION BY region ORDER BY qty DESC, id) AS rank_value FROM sales) SELECT id FROM ranks WHERE rank_value=1 ORDER BY id", "1\n3"},
				{"rolling sum", "SELECT sum(qty) OVER (ORDER BY id ROWS BETWEEN 1 PRECEDING AND CURRENT ROW) AS rolling FROM sales ORDER BY id", "1\n2\n3\n4"},
				{"lag", "SELECT coalesce(lag(qty) OVER (ORDER BY id), 0) AS prev FROM sales ORDER BY id", "0\n1\n1\n2"},
				{"length semantics", "SELECT length('上海') AS chars FROM sales LIMIT 1", "2"},
				{"cast", "SELECT CAST('17' AS integer) AS n FROM sales LIMIT 1", "17"},
				{"rollup", "SELECT grouping(region) AS g, sum(qty) AS total FROM sales GROUP BY ROLLUP (region) ORDER BY g, total", "0|2\n0|4\n1|6"},
			}
			if engine != datasource.MySQL {
				queries = append(queries, nativeCase{"arg_max", "SELECT arg_max(status, id) AS latest FROM sales", "paid"})
			}
			for _, one := range queries {
				t.Run(one.title, func(t *testing.T) {
					compiled, fields := compileNested(t, engine, one.sql, sets)
					if len(fields) != 0 {
						t.Fatal(fields)
					}
					got := strings.ReplaceAll(nativeSQL(t, engine, compiled+";"), "\t", "|")
					if got != one.want {
						t.Fatalf("got %q, want %q\n%s", got, one.want, compiled)
					}
				})
			}
			t.Run("fractional division", func(t *testing.T) {
				compiled, fields := compileNested(t, engine, "SELECT sum(qty) / nullif(count(*), 0) AS ratio FROM sales", sets)
				if len(fields) != 0 {
					t.Fatal(fields)
				}
				got, err := strconv.ParseFloat(nativeSQL(t, engine, compiled+";"), 64)
				if err != nil || math.Abs(got-1.5) > 0.00001 {
					t.Fatalf("ratio = %v, %v\n%s", got, err, compiled)
				}
			})
		})
	}
}

func TestNativeOlapClickHouseArrayExpansion(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with a local ClickHouse test container running")
	}
	sets := expandedDatasetFixture()
	sets["orders"].Statement = "SELECT 1 AS id, CAST([(1,9),(2,8)], 'Array(Tuple(sku Int32, cost Int32))') AS items, [10,11,12] AS payments"
	query := `WITH rows AS (
		SELECT i.item AS line, p.payment FROM orders o
		CROSS JOIN UNNEST(o.items) AS i(item) CROSS JOIN UNNEST(o.payments) AS p(payment)
	) SELECT r.line.sku, sum(r.payment) AS total, count(*) AS n FROM rows r GROUP BY 1 ORDER BY 1`
	compiled, fields := compileNested(t, datasource.ClickHouse, query, sets)
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	if got := nativeSQL(t, datasource.ClickHouse, compiled+";"); got != "1\t33\t3\n2\t33\t3" {
		t.Fatalf("expansion lost array elements or changed multiplicity: %q", got)
	}
}

func TestNativeStarRocksPrunesStoredDatePartitions(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with local StarRocks running")
	}
	engine := datasource.StarRocks
	schema := "olap_plan_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	nativeSQL(t, engine, "CREATE DATABASE "+schema+";")
	t.Cleanup(func() { nativeSQL(t, engine, "DROP DATABASE "+schema+";") })
	nativeSQL(t, engine, "CREATE TABLE "+schema+`.sales (part INT, id INT)
		DUPLICATE KEY (part) PARTITION BY RANGE (part) (
			PARTITION p_oct VALUES LESS THAN ("20261101"),
			PARTITION p_nov VALUES LESS THAN ("20261201"),
			PARTITION p_dec VALUES LESS THAN ("20270101")
		) DISTRIBUTED BY HASH(part) BUCKETS 1 PROPERTIES ("replication_num"="1");`)
	nativeSQL(t, engine, "INSERT INTO "+schema+".sales VALUES (20261010,1),(20261116,2),(20261205,3);")
	sets := olapFixture()
	item := sets["sales"]
	item.Kind, item.Statement, item.Schema, item.Table = domain.DatasetPhysical, "", schema, "sales"
	sql := "SELECT id FROM sales WHERE part >= DATE '2026-11-15' AND part < DATE '2026-12-01'"
	compiled, fields := compileNested(t, engine, sql, sets)
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	plan := nativeSQL(t, engine, "EXPLAIN "+compiled+";")
	if !strings.Contains(plan, "partitions=1/3") || !strings.Contains(compiled, "`part` >= 20261115") {
		t.Fatalf("partition constant did not prune the scan:\n%s\n%s", compiled, plan)
	}
	if got := nativeSQL(t, engine, compiled+";"); got != "2" {
		t.Fatalf("unexpected partition result %q", got)
	}
}
