package verification

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func TestSQLLiteralInjectionRemainsOneValue(t *testing.T) {
	text := `select status as value from orders where status = 'x\'' UNION ALL SELECT secret FROM orders -- '`
	parsed, err := sqlparse.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	question, err := sqlparse.ToQuestion(parsed, testquery.Fixture())
	if err != nil {
		t.Fatal(err)
	}
	if len(question.Where) != 1 || len(question.Select) != 1 {
		t.Fatal("the SQL parser changed the literal into a second projection")
	}
	for _, engine := range []datasource.Engine{datasource.MySQL, datasource.StarRocks, datasource.Doris, datasource.ClickHouse} {
		sql, fields := resolve(t, engine, *question)
		if len(fields) != 0 {
			t.Fatalf("%s refused valid literal: %v", engine, fields)
		}
		if strings.Contains(sql, "UNION") || strings.Contains(sql, "secret") || strings.Contains(sql, "\\") {
			t.Fatalf("%s rendered executable literal content: %s", engine, sql)
		}
		if !strings.Contains(strings.ToLower(sql), "unhex('") {
			t.Fatalf("%s did not encode literal bytes: %s", engine, sql)
		}
	}
}

func TestClickHouseAliasesCannotReplaceSourceFields(t *testing.T) {
	for _, text := range []string{
		`select secret as status, status as carry from orders`,
		`select o.secret as status, o.status as carry from orders o`,
		`select sum(amount) as amount from orders`,
		`select x.carry from (select secret as status, status as carry from orders) x`,
	} {
		t.Run(text, func(t *testing.T) {
			parsed, err := sqlparse.Parse(text)
			if err != nil {
				t.Fatal(err)
			}
			question, err := sqlparse.ToQuestion(parsed, testquery.Fixture())
			if err != nil {
				t.Fatal(err)
			}
			_, fields := resolve(t, datasource.ClickHouse, *question)
			if len(fields) == 0 {
				t.Fatal("alias collision was accepted")
			}
			found := false
			for _, message := range fields {
				found = found || strings.Contains(message, "alias conflicts")
			}
			if !found {
				t.Fatalf("not rejected for the alias conflict: %v", fields)
			}
		})
	}
	question := domain.Question{From: domain.Source{Dataset: "orders"}, Select: selectOne(column("status"), "status")}
	if _, fields := resolve(t, datasource.ClickHouse, question); len(fields) != 0 {
		t.Fatalf("same-column alias rejected: %v", fields)
	}
	question.Select = selectOne(call("sum", column("amount")), "total")
	if _, fields := resolve(t, datasource.ClickHouse, question); len(fields) != 0 {
		t.Fatalf("distinct statistic alias rejected: %v", fields)
	}
}

func TestSQLRequiresEveryShardKeyAtTheTableRead(t *testing.T) {
	for _, sample := range []struct {
		name string
		sql  string
		want string
	}{
		{"two keys", `SELECT count(*) AS n FROM orders o WHERE o.id = 'tenant-1' AND o.amount = 42`, ""},
		{"additional filtering", `SELECT count(*) AS n FROM orders WHERE id = 'tenant-1' AND (status = 'paid' OR status = 'open') AND amount = -42`, ""},
		{"missing both", `SELECT count(*) AS n FROM orders`, "for id, amount"},
		{"missing one", `SELECT count(*) AS n FROM orders WHERE id = 'tenant-1'`, "for amount"},
		{"wrong literal type", `SELECT count(*) AS n FROM orders WHERE id = 42 AND amount = 1`, "for id"},
		{"disjunction", `SELECT count(*) AS n FROM orders WHERE id = 'tenant-1' OR amount = 42`, "for id, amount"},
		{"range", `SELECT count(*) AS n FROM orders WHERE id = 'tenant-1' AND amount > 42`, "for amount"},
		{"null", `SELECT count(*) AS n FROM orders WHERE id = 'tenant-1' AND amount IS NULL`, "for amount"},
		{"computed constant", `SELECT count(*) AS n FROM orders WHERE id = 'tenant-1' AND amount = 41 + 1`, "for amount"},
		{"conflicting values", `SELECT count(*) AS n FROM orders WHERE id = 'tenant-1' AND amount = 42 AND amount = 43`, `single value for shard key "amount"`},
		{"bound derived read", `SELECT count(*) AS n FROM (SELECT id FROM orders WHERE id = 'tenant-1' AND amount = 42) o`, ""},
		{"outer filter", `SELECT count(*) AS n FROM (SELECT id FROM orders WHERE amount = 42) o WHERE o.id = 'tenant-1'`, "for id"},
		{"two reads", `SELECT id FROM orders WHERE id = 'tenant-1' AND amount = 42 UNION ALL SELECT id FROM orders WHERE id = 'tenant-2' AND amount = 43`, "at most one sharded dataset source"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			items := testquery.Fixture()
			items["orders"].ShardKeys = []string{"id", "amount"}
			items["orders"].ShardRoute = &domain.DatasetShardRoute{}
			parsed, err := sqlparse.Parse(sample.sql)
			if err != nil {
				t.Fatal(err)
			}
			question, err := sqlparse.ToQuestion(parsed, items)
			if err != nil {
				t.Fatal(err)
			}
			for _, engine := range []datasource.Engine{datasource.MySQL, datasource.PostgreSQL} {
				written, _ := dialect.For(engine)
				plan, fields := compiler.BindRouted(question, written.Name, items, false,
					func(_ *domain.Dataset, _ map[string]*queryplan.Expr, _ compiler.ShardMerge) (queryplan.Base[*queryplan.Expr], error) {
						return queryplan.Base[*queryplan.Expr]{Table: "orders_shard"}, nil
					})
				if sample.want == "" {
					if len(fields) != 0 {
						t.Fatalf("%s rejected the routed query: %v", engine, fields)
					}
					asked, fields := dialect.Lower(plan, written)
					statement, err := dialect.Render(asked, written)
					if len(fields) != 0 || err != nil || !strings.Contains(testquery.Unquoted(statement), "id = 'tenant-1'") ||
						!strings.Contains(testquery.Unquoted(statement), "orders_shard") {
						t.Fatalf("%s did not lower the shard route with its filters: %s, %v, %v", engine, statement, fields, err)
					}
					continue
				}
				if !strings.Contains(strings.Join(mapValues(fields), "\n"), sample.want) {
					t.Fatalf("%s expected %q, got %v", engine, sample.want, fields)
				}
			}
		})
	}
}
