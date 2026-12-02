package verification

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/business/data/sources"

	"github.com/facetivo/facetivo/server/internal/business/data/schema"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func nestedQueryFixture() map[string]*domain.Dataset {
	fields := []domain.DatasetColumn{
		{Name: "city", DataType: "text", Dimension: true, Filterable: true},
		{Name: "phone", DataType: "text"},
		{Name: "spending", DataType: "struct", Fields: []domain.DatasetColumn{
			{Name: "total", DataType: "number", Aggregatable: true},
			{Name: "last_at", DataType: "datetime", Temporal: true, Dimension: true, Filterable: true},
		}},
	}
	return map[string]*domain.Dataset{"customers": {
		ID: "customers", Slug: "customers", DomainID: testquery.DomainID, Kind: domain.DatasetVirtual,
		Statement: "SELECT named_struct('city','foobarbaz','phone','foobarbaz','spending',named_struct('total',7,'last_at',cast('2026-11-19' as datetime))) AS profile, [named_struct('amount',3),named_struct('amount',4)] AS orders, map{'vip':named_struct('amount',5)} AS metrics, 'vip' AS selector, 'vip' AS secret_key",
		Columns: []domain.DatasetColumn{
			{Name: "profile", DataType: "struct", Fields: fields},
			{Name: "orders", DataType: "array", Element: &domain.DatasetColumn{DataType: "struct", Fields: []domain.DatasetColumn{
				{Name: "amount", DataType: "number", Dimension: true, Filterable: true, Aggregatable: true},
			}}},
			{Name: "metrics", DataType: "map", Key: &domain.DatasetColumn{DataType: "text"}, Value: &domain.DatasetColumn{DataType: "struct", Fields: []domain.DatasetColumn{
				{Name: "amount", DataType: "number", Dimension: true, Filterable: true, Aggregatable: true},
			}}},
			{Name: "selector", DataType: "text", Filterable: true},
			{Name: "secret_key", DataType: "text"},
		},
	}}
}

func compileNested(t *testing.T, engine datasource.Engine, text string, datasets map[string]*domain.Dataset) (string, map[string]string) {
	t.Helper()
	parsed, err := sqlparse.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	question, err := sqlparse.ToQuestion(parsed, datasets)
	if err != nil {
		return "", map[string]string{"parse": err.Error()}
	}
	return testquery.Resolve(t, engine, datasets, *question)
}

func TestNestedFieldQuery(t *testing.T) {
	for _, text := range []string{
		"SELECT profile.city FROM customers",
		"SELECT c.profile.city FROM customers c",
		"SELECT profile.city, sum(profile.spending.total) AS total FROM customers GROUP BY profile.city",
		"SELECT orders[1].amount FROM customers",
		"SELECT metrics['vip'].amount FROM customers",
		"SELECT element_at(metrics, 'vip').amount FROM customers",
		"SELECT element_at(orders, 1).amount FROM customers",
		"SELECT metrics[selector].amount AS selected FROM customers",
		"SELECT date_trunc('day', profile.spending.last_at) AS day FROM customers",
		"SELECT p.carried.city FROM (SELECT profile AS carried FROM customers) p",
		"WITH p AS (SELECT profile AS carried FROM customers) SELECT p.carried.city FROM p",
		"SELECT p.carried FROM (SELECT profile.city AS carried FROM customers) p",
		"SELECT profile.city FROM customers WHERE profile.city = 'foobarbaz' ORDER BY profile.city",
	} {
		t.Run(text, func(t *testing.T) {
			sql, fields := compileNested(t, datasource.StarRocks, text, nestedQueryFixture())
			if len(fields) != 0 {
				t.Fatalf("refused: %v", fields)
			}
			if !strings.Contains(sql, "SELECT") {
				t.Fatal(sql)
			}
		})
	}
}

func TestNestedFieldAuthorization(t *testing.T) {
	for _, text := range []string{
		"SELECT profile.phone FROM customers",
		"SELECT profile.spending.total FROM customers",
		"SELECT profile FROM customers",
		"SELECT profile.spending FROM customers",
		"SELECT profile.city FROM customers WHERE profile.phone = 'foobarbaz'",
		"SELECT sum(profile.phone) AS value FROM customers",
		"SELECT profile.missing FROM customers",
		"SELECT count(profile.missing) AS n FROM customers",
		"SELECT p.carried.phone FROM (SELECT profile AS carried FROM customers) p",
		"SELECT p.carried FROM (SELECT profile.phone AS carried FROM customers) p",
		"SELECT metrics[secret_key].amount AS selected FROM customers",
		"SELECT count(metrics[secret_key].amount) AS n FROM customers",
		"SELECT orders[0].amount FROM customers",
		"SELECT orders[-1].amount FROM customers",
		"SELECT orders[1.5].amount FROM customers",
		"SELECT orders[selector].amount AS value FROM customers",
		"SELECT metrics[1].amount FROM customers",
		"SELECT map_keys(metrics) AS keys FROM customers",
		"SELECT date_add('day', profile.spending.total, profile.spending.last_at) AS moved FROM customers",
		"SELECT date_diff('day', profile.spending.last_at, CASE WHEN profile.phone = 'foobarbaz' THEN profile.spending.last_at ELSE profile.spending.last_at END) AS n FROM customers",
	} {
		t.Run(text, func(t *testing.T) {
			sql, fields := compileNested(t, datasource.StarRocks, text, nestedQueryFixture())
			if len(fields) == 0 {
				t.Fatalf("unauthorized query compiled: %s", sql)
			}
		})
	}
}

func TestNestedUndeclaredFieldsRejectedAtEveryUse(t *testing.T) {
	paths := []string{
		"profile.unreported",
		"profile.spending.unreported",
		"orders[1].unreported",
		"metrics['vip'].unreported",
		"mixed['vip'][1].unreported",
		"element_at(metrics, 'vip').unreported",
		"element_at(mixed, 'vip')[1].unreported",
	}
	uses := []struct{ name, query, location string }{
		{"select", "SELECT %s AS value FROM customers", "select[0]"},
		{"count", "SELECT count(%s) AS n FROM customers", "select[0]"},
		{"statistic", "SELECT sum(%s) AS total FROM customers", "select[0]"},
		{"where", "SELECT count(*) AS n FROM customers WHERE %s = 1", "where[0]"},
		{"group", "SELECT %s AS value, count(*) AS n FROM customers GROUP BY 1", "select[0]"},
		{"having", "SELECT count(*) AS n FROM customers HAVING count(%s) > 0", "having[0]"},
		{"order", "SELECT profile.city FROM customers ORDER BY %s", "order[0]"},
		{"join", "SELECT count(*) AS n FROM customers c JOIN customers d ON %s = d.profile.city", "joins"},
	}
	for _, path := range paths {
		for _, use := range uses {
			t.Run(path+"/"+use.name, func(t *testing.T) {
				text := fmt.Sprintf(use.query, path)
				sql, fields := compileNested(t, datasource.StarRocks, text, mixedQueryFixture())
				if sql != "" || len(fields) == 0 {
					t.Fatalf("undeclared field reached SQL generation: %s", sql)
				}
				matched := false
				for location, reason := range fields {
					if strings.HasPrefix(location, use.location) && strings.Contains(reason, `no declared field "unreported"`) {
						matched = true
					}
				}
				if !matched {
					t.Fatalf("expected undeclared-field refusal at %s, got %v", use.location, fields)
				}
			})
		}
	}
}

func TestNestedUndeclaredFieldsStayRejectedAcrossTransport(t *testing.T) {
	cases := []struct{ name, query string }{
		{"struct_alias", "SELECT q.carried.unreported FROM (SELECT profile AS carried FROM customers) q"},
		{"array_alias", "SELECT q.carried[1].unreported FROM (SELECT orders AS carried FROM customers) q"},
		{"map_alias", "SELECT q.carried['vip'].unreported FROM (SELECT metrics AS carried FROM customers) q"},
		{"mixed_alias", "SELECT q.carried['vip'][1].unreported FROM (SELECT mixed AS carried FROM customers) q"},
		{"struct_cte", "WITH q AS (SELECT profile AS carried FROM customers) SELECT q.carried.unreported FROM q"},
		{"array_cte", "WITH q AS (SELECT orders AS carried FROM customers) SELECT q.carried[1].unreported FROM q"},
		{"map_cte", "WITH q AS (SELECT metrics AS carried FROM customers) SELECT q.carried['vip'].unreported FROM q"},
		{"mixed_cte", "WITH q AS (SELECT mixed AS carried FROM customers) SELECT q.carried['vip'][1].unreported FROM q"},
		{"multiple_aliases", "SELECT b.second.unreported FROM (SELECT a.first AS second FROM (SELECT profile AS first FROM customers) a) b"},
		{"internal_count", "SELECT q.n FROM (SELECT count(profile.unreported) AS n FROM customers) q"},
		{"internal_projection", "SELECT count(*) AS n FROM (SELECT profile.unreported AS value FROM customers) q"},
		{"case", "SELECT CASE WHEN profile.city = 'foobarbaz' THEN profile.unreported ELSE profile.city END AS value FROM customers"},
		{"coalesce", "SELECT coalesce(profile.unreported, profile.city) AS value FROM customers"},
		{"output_alias", "SELECT profile.unreported AS city FROM customers"},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			sql, fields := compileNested(t, datasource.StarRocks, one.query, mixedQueryFixture())
			if sql != "" || len(fields) == 0 || !strings.Contains(fmt.Sprint(fields), `no declared field "unreported"`) {
				t.Fatalf("transport or wrapper bypassed field declarations: SQL=%s, fields=%v", sql, fields)
			}
		})
	}
}

func TestNestedFieldIdentityIsNotBorrowedFromAnotherPath(t *testing.T) {
	for _, text := range []string{
		"SELECT profile.amount FROM customers",
		"SELECT profile.spending.city FROM customers",
		"SELECT orders[1].city FROM customers",
		"SELECT metrics['vip'].city FROM customers",
		"SELECT mixed['vip'][1].city FROM customers",
	} {
		t.Run(text, func(t *testing.T) {
			sql, fields := compileNested(t, datasource.StarRocks, text, mixedQueryFixture())
			if sql != "" || !strings.Contains(fmt.Sprint(fields), "no declared field") {
				t.Fatalf("a sibling declaration authorized another path: %s, %v", sql, fields)
			}
		})
	}
}

func TestNestedFieldIdentityIsNotBorrowedFromAnotherDataset(t *testing.T) {
	datasets := nestedQueryFixture()
	other := *nestedQueryFixture()["customers"]
	other.ID, other.Slug = "other", "other"
	other.Columns[0].Fields = append(other.Columns[0].Fields, domain.DatasetColumn{
		Name: "unreported", DataType: "text", Dimension: true, Filterable: true,
	})
	datasets["other"] = &other
	allowed := "SELECT d.profile.unreported FROM customers c JOIN other d ON c.profile.city = d.profile.city"
	if _, fields := compileNested(t, datasource.StarRocks, allowed, datasets); len(fields) != 0 {
		t.Fatalf("positive control refused the explicitly declared field: %v", fields)
	}
	denied := "SELECT c.profile.unreported FROM customers c JOIN other d ON c.profile.city = d.profile.city"
	if sql, fields := compileNested(t, datasource.StarRocks, denied, datasets); sql != "" || !strings.Contains(fmt.Sprint(fields), `no declared field "unreported"`) {
		t.Fatalf("a joined dataset authorized the local undeclared field: %s, %v", sql, fields)
	}
}

func TestNestedAccessIRRejectsUnexpectedFields(t *testing.T) {
	field := domain.Expr{Kind: domain.ExprField, Field: "city", Args: []domain.Expr{column("profile")}}
	index := domain.Expr{Kind: domain.ExprIndex, Args: []domain.Expr{column("orders"), literal(datasource.TypeNumber, "1")}}
	cases := []struct {
		name string
		edit func(*domain.Expr)
	}{
		{"name", func(e *domain.Expr) { e.Name = "foobarbaz" }},
		{"from", func(e *domain.Expr) { e.From = "foobarbaz" }},
		{"function", func(e *domain.Expr) { e.Fn = "foobarbaz" }},
		{"operator", func(e *domain.Expr) { e.Op = domain.OpEq }},
		{"grain", func(e *domain.Expr) { e.Grain = "day" }},
		{"zone", func(e *domain.Expr) { e.Zone = "UTC" }},
		{"literal_type", func(e *domain.Expr) { e.Type = datasource.TypeText }},
		{"literal_value", func(e *domain.Expr) { e.Value = "foobarbaz" }},
		{"case_arms", func(e *domain.Expr) {
			e.Whens = []domain.When{{Cond: literal("boolean", "true"), Then: column("profile")}}
		}},
		{"case_else", func(e *domain.Expr) { value := column("profile"); e.Else = &value }},
		{"query", func(e *domain.Expr) { e.Query = &domain.Question{From: domain.Source{Dataset: "customers"}} }},
		{"missing_operands", func(e *domain.Expr) { e.Args = nil }},
		{"extra_operand", func(e *domain.Expr) { e.Args = append(append([]domain.Expr(nil), e.Args...), column("secret_key")) }},
		{"query_in_base", func(e *domain.Expr) {
			e.Args = append([]domain.Expr(nil), e.Args...)
			e.Args[0].Query = &domain.Question{From: domain.Source{Dataset: "customers"}}
		}},
	}
	for _, base := range []domain.Expr{field, index} {
		for _, one := range cases {
			t.Run(base.Kind+"/"+one.name, func(t *testing.T) {
				expr := base
				one.edit(&expr)
				sql, fields := testquery.Resolve(t, datasource.StarRocks, nestedQueryFixture(), over("customers", expr, "value"))
				if sql != "" || len(fields) == 0 {
					t.Fatalf("unexpected IR fields were ignored: %+v, SQL=%s", expr, sql)
				}
			})
		}
	}
	for _, name := range []string{"", "city.phone", "city`", "city; SELECT secret_key", "*"} {
		t.Run("field/name_"+name, func(t *testing.T) {
			expr := field
			expr.Field = name
			if sql, fields := testquery.Resolve(t, datasource.StarRocks, nestedQueryFixture(), over("customers", expr, "value")); sql != "" || len(fields) == 0 {
				t.Fatalf("invalid field identifier accepted: %q, %s", name, sql)
			}
		})
	}
	t.Run("index/field_name", func(t *testing.T) {
		expr := index
		expr.Field = "amount"
		if sql, fields := testquery.Resolve(t, datasource.StarRocks, nestedQueryFixture(), over("customers", expr, "value")); sql != "" || len(fields) == 0 {
			t.Fatalf("an index ignored its unexpected field name: %s", sql)
		}
	})
}

func TestNestedFieldReturnedContainersCheckChildren(t *testing.T) {
	datasets := nestedQueryFixture()
	datasets["customers"].Columns[0].Dimension = true
	if sql, fields := compileNested(t, datasource.StarRocks, "SELECT profile FROM customers", datasets); len(fields) == 0 {
		t.Fatalf("parent permission released phone: %s", sql)
	}
	orders := &datasets["customers"].Columns[1]
	orders.Dimension, orders.Element.Dimension = true, true
	if sql, fields := compileNested(t, datasource.StarRocks, "SELECT orders FROM customers", datasets); len(fields) == 0 {
		t.Fatalf("raw struct elements may contain undeclared physical fields: %s", sql)
	}
	orders.Element.Fields[0].Dimension = false
	if sql, fields := compileNested(t, datasource.StarRocks, "SELECT orders FROM customers", datasets); len(fields) == 0 {
		t.Fatalf("array released blocked element field: %s", sql)
	}
}

func TestNestedFieldDefaultsPreservePaths(t *testing.T) {
	for _, entry := range []string{"profile.city", "orders[1].amount", "metrics['vip'].amount"} {
		sql, fields := compileNested(t, datasource.StarRocks, "SELECT "+entry+" FROM customers", nestedQueryFixture())
		if len(fields) != 0 || !strings.Contains(sql, " AS `"+entry+"`") {
			t.Fatalf("default output path lost: %s, %v", sql, fields)
		}
	}
}

func TestNestedFieldUnsupportedDialect(t *testing.T) {
	for _, engine := range []datasource.Engine{datasource.MySQL, datasource.Doris} {
		if sql, fields := compileNested(t, engine, "SELECT profile.city FROM customers", nestedQueryFixture()); len(fields) == 0 {
			t.Fatalf("unverified dialect %s emitted %s", engine, sql)
		}
	}
}

func mixedQueryFixture() map[string]*domain.Dataset {
	datasets := nestedQueryFixture()
	item := datasets["customers"]
	item.Statement += ", map{'vip':[named_struct('amount',9)]} AS mixed"
	item.Columns = append(item.Columns, domain.DatasetColumn{Name: "mixed", DataType: "map",
		Key: &domain.DatasetColumn{DataType: "text"}, Value: &domain.DatasetColumn{DataType: "array",
			Element: &domain.DatasetColumn{DataType: "struct", Fields: []domain.DatasetColumn{
				{Name: "amount", DataType: "number", Dimension: true, Filterable: true, Aggregatable: true},
			}},
		},
	})
	return datasets
}

func TestNestedFieldMixedContainersAndTime(t *testing.T) {
	datasets := mixedQueryFixture()
	profile := &datasets["customers"].Columns[0]
	profile.Fields = append(profile.Fields,
		domain.DatasetColumn{Name: "epoch", DataType: "number", Temporal: true, Dimension: true,
			Format: []byte(`{"kind":"epoch","unit":"s"}`)},
		domain.DatasetColumn{Name: "stamp", DataType: "text", Temporal: true, Dimension: true,
			Format: []byte(`{"kind":"layout","layout":"2006-01-02"}`)},
	)
	for _, text := range []string{
		"SELECT mixed['vip'][1].amount FROM customers",
		"SELECT sum(mixed['vip'][1].amount) AS total FROM customers",
		"SELECT m.items[1].amount FROM (SELECT mixed['vip'] AS items FROM customers) m",
		"SELECT date_trunc('day', profile.epoch) AS day FROM customers",
		"SELECT date_trunc('month', profile.stamp) AS month FROM customers",
	} {
		if _, fields := compileNested(t, datasource.StarRocks, text, datasets); len(fields) != 0 {
			t.Fatalf("%s: %v", text, fields)
		}
	}
	datasets["customers"].Columns[5].AllowMapKeys = true
	if _, fields := compileNested(t, datasource.StarRocks, "SELECT map_keys(mixed) AS keys FROM customers", datasets); len(fields) != 0 {
		t.Fatal(fields)
	}
	datasets["customers"].Columns[5].Value.Element.Fields[0].Dimension = false
	if sql, fields := compileNested(t, datasource.StarRocks, "SELECT m.items[1].amount FROM (SELECT mixed['vip'] AS items FROM customers) m", datasets); len(fields) == 0 {
		t.Fatalf("mixed container transport released a restricted leaf: %s", sql)
	}
}

func TestNestedRawContainersNeverReleaseOpaqueChildren(t *testing.T) {
	datasets := nestedQueryFixture()
	profile := &datasets["customers"].Columns[0]
	profile.Dimension = true
	profile.Fields = []domain.DatasetColumn{{Name: "lookup", DataType: "map", Dimension: true,
		Key: &domain.DatasetColumn{DataType: "text"}, Value: &domain.DatasetColumn{DataType: "text", Dimension: true}}}
	for _, text := range []string{
		"SELECT profile FROM customers",
		"SELECT profile.lookup FROM customers",
		"SELECT map_keys(profile.lookup) AS keys FROM customers",
	} {
		if sql, fields := compileNested(t, datasource.StarRocks, text, datasets); len(fields) == 0 {
			t.Fatalf("nested map keys leaked: %s", sql)
		}
	}
	profile.Fields[0].AllowMapKeys = true
	if _, fields := compileNested(t, datasource.StarRocks, "SELECT map_keys(profile.lookup) AS keys FROM customers", datasets); len(fields) != 0 {
		t.Fatal(fields)
	}
}

func TestNativeNestedFieldPhysicalDiscovery(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with local test containers running")
	}
	pool := datasource.NewPool(time.Minute, 1)
	t.Cleanup(pool.Close)
	db, err := pool.Open("nested-physical", datasource.Config{Engine: datasource.StarRocks,
		Host: "127.0.0.1", Port: 59030, Username: "root", Database: "analytics"})
	if err != nil {
		t.Fatal(err)
	}
	name := "test_nested_" + strings.ReplaceAll(platformdb.NewID(), "-", "")
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	ddl := "CREATE TABLE `" + name + "` (id BIGINT, profile STRUCT<city STRING, spending STRUCT<total DOUBLE>>, orders ARRAY<STRUCT<amount INT>>, mixed MAP<STRING,ARRAY<STRUCT<amount INT>>>) DUPLICATE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 1 PROPERTIES ('replication_num'='1')"
	if _, err := db.ExecContext(ctx, ddl); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := db.ExecContext(cleanup, "DROP TABLE `"+name+"`"); err != nil {
			t.Errorf("cleanup exact test table %s: %v", name, err)
		}
	})
	catalogue, err := datasource.SchemaStatement(datasource.StarRocks, "analytics", name)
	if err != nil {
		t.Fatal(err)
	}
	result, err := datasource.Query(ctx, db, catalogue, datasource.Limits{MaxRows: 10, Timeout: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := sources.DecodeTableColumns(datasource.StarRocks, result.Rows)
	if err != nil {
		t.Fatal(err)
	}
	columns, err := schema.Suggest(metadata)
	if err != nil {
		t.Fatal(err)
	}
	columns, err = schema.Normalize(columns)
	if err != nil {
		t.Fatal(err)
	}
	if len(columns) != 4 || columns[1].Fields[1].Fields[0].Name != "total" || columns[2].Element.Fields[0].Name != "amount" || columns[3].Value.Element.Fields[0].Name != "amount" {
		t.Fatalf("physical catalogue lost nested structure: %+v", columns)
	}
	insert := "INSERT INTO `" + name + "` VALUES (1, named_struct('city','foobarbaz','spending',named_struct('total',7)), [named_struct('amount',3)], map{'vip':[named_struct('amount',9)]})"
	if _, err := db.ExecContext(ctx, insert); err != nil {
		t.Fatal(err)
	}
	datasets := map[string]*domain.Dataset{"customers": {ID: name, Slug: "customers", Kind: domain.DatasetPhysical,
		Schema: "analytics", Table: name, Columns: columns}}
	statement, fields := compileNested(t, datasource.StarRocks,
		"SELECT profile.city, sum(profile.spending.total) AS total, sum(orders[1].amount) AS first, sum(mixed['vip'][1].amount) AS mixed_total FROM customers GROUP BY profile.city", datasets)
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	answer, err := datasource.Query(ctx, db, statement, datasource.Limits{MaxRows: 10, Timeout: 15 * time.Second})
	if err != nil || len(answer.Rows) != 1 || answer.Rows[0][0] != "foobarbaz" {
		t.Fatalf("physical discovery to ask failed: %+v, %v", answer, err)
	}
	t.Logf("physical discovery and ask result: %+v", answer.Rows)
}

func TestNativeNestedFieldDriverAndMetadata(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with local test containers running")
	}
	pool := datasource.NewPool(time.Minute, 1)
	defer pool.Close()
	db, err := pool.Open("nested-fixture", datasource.Config{Engine: datasource.StarRocks,
		Host: "127.0.0.1", Port: 59030, Username: "root"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	datasets := mixedQueryFixture()
	statement, fields := compileNested(t, datasource.StarRocks,
		"SELECT profile.city, orders[1].amount, metrics['vip'].amount, mixed['vip'][1].amount FROM customers", datasets)
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	result, err := datasource.Query(ctx, db, statement, datasource.Limits{MaxRows: 10, Timeout: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"profile.city", "orders[1].amount", "metrics['vip'].amount", "mixed['vip'][1].amount"}
	if !reflect.DeepEqual(result.Columns, want) || len(result.Rows) != 1 || result.Rows[0][0] != "foobarbaz" {
		t.Fatalf("driver lost paths or values: %+v", result)
	}
	metadata, err := datasource.Describe(ctx, datasource.StarRocks, db, datasets["customers"].Statement, 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	suggestions, err := schema.Suggest(metadata)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := schema.Normalize(suggestions); err != nil {
		t.Fatalf("actual wire metadata produced unsavable declarations: %+v, %v", metadata, err)
	}
	for _, column := range metadata {
		t.Logf("driver column %s: native=%s classification=%s", column.Name, column.Type, column.DataType)
	}
}

func TestNativeNestedUndeclaredPhysicalFieldsAreRejected(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with local test containers running")
	}
	datasets := mixedQueryFixture()
	item := datasets["customers"]
	item.Statement = "SELECT named_struct('city','foobarbaz','phone','foobarbaz','spending',named_struct('total',7,'last_at',cast('2026-11-19' as datetime),'unreported',9),'unreported',9) AS profile, " +
		"[named_struct('amount',3,'unreported',9)] AS orders, " +
		"map{'vip':named_struct('amount',5,'unreported',9)} AS metrics, " +
		"'vip' AS selector, 'vip' AS secret_key, " +
		"map{'vip':[named_struct('amount',9,'unreported',9)]} AS mixed"
	paths := []string{"profile.unreported", "profile.spending.unreported", "orders[1].unreported", "metrics['vip'].unreported", "mixed['vip'][1].unreported"}
	// Verify that the engine really has these fields; rejection must come from declarations, not missing physical data.
	raw := "SELECT " + strings.Join(paths, ", ") + " FROM (" + item.Statement + ") AS physical_source;"
	if got := nativeSQL(t, datasource.StarRocks, raw); got != "9\t9\t9\t9\t9" {
		t.Fatalf("physical control did not contain the undeclared fields: %q", got)
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			for _, template := range []string{
				"SELECT %s AS value FROM customers",
				"SELECT count(%s) AS n FROM customers",
				"SELECT sum(%s) AS total FROM customers",
				"SELECT profile.city FROM customers WHERE %s = 9",
				"SELECT q.carried FROM (SELECT %s AS carried FROM customers) q",
			} {
				text := fmt.Sprintf(template, path)
				if sql, fields := compileNested(t, datasource.StarRocks, text, datasets); sql != "" || !strings.Contains(fmt.Sprint(fields), `no declared field "unreported"`) {
					t.Fatalf("an existing physical field bypassed its missing declaration: %s, %v", sql, fields)
				}
			}
		})
	}
	statement, fields := compileNested(t, datasource.StarRocks,
		"SELECT profile.city, orders[1].amount, metrics['vip'].amount, mixed['vip'][1].amount FROM customers", datasets)
	if len(fields) != 0 {
		t.Fatalf("positive control refused declared fields: %v", fields)
	}
	if got := nativeSQL(t, datasource.StarRocks, statement+";"); got != "foobarbaz\t3\t5\t9" {
		t.Fatalf("positive control did not preserve declared values: %q", got)
	}
}

func TestNativeNestedFieldQuery(t *testing.T) {
	if os.Getenv("FACETIVO_NATIVE_SQL_TEST") != "1" {
		t.Skip("set FACETIVO_NATIVE_SQL_TEST=1 with local test containers running")
	}
	for _, tc := range []struct{ text, want string }{
		{"SELECT profile.city FROM customers", "foobarbaz"},
		{"SELECT sum(profile.spending.total) AS total FROM customers", "7"},
		{"SELECT orders[1].amount FROM customers", "3"},
		{"SELECT orders[2].amount FROM customers", "4"},
		{"SELECT metrics['vip'].amount FROM customers", "5"},
		{"SELECT metrics['missing'].amount FROM customers", "NULL"},
		{"SELECT orders[3].amount FROM customers", "NULL"},
		{"SELECT p.carried.city FROM (SELECT profile AS carried FROM customers) p", "foobarbaz"},
		{"WITH p AS (SELECT profile AS carried FROM customers) SELECT p.carried.city FROM p", "foobarbaz"},
		{"SELECT mixed['vip'][1].amount FROM customers", "9"},
		{"SELECT sum(mixed['vip'][1].amount) AS total FROM customers", "9"},
		{"SELECT m.items[1].amount FROM (SELECT mixed['vip'] AS items FROM customers) m", "9"},
		{"SELECT mixed['missing'][1].amount FROM customers", "NULL"},
	} {
		t.Run(tc.text, func(t *testing.T) {
			sql, fields := compileNested(t, datasource.StarRocks, tc.text, mixedQueryFixture())
			if len(fields) != 0 {
				t.Fatal(fields)
			}
			if got := strings.TrimSpace(nativeSQL(t, datasource.StarRocks, sql+";")); got != tc.want {
				t.Fatalf("got %q want %q\n%s", got, tc.want, sql)
			}
		})
	}
}
