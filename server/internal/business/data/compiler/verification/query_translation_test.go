package verification

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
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
