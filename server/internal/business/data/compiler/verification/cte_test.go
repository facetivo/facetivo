package verification

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// The statement the engine is handed for a `with` has to keep the names: writing the body out at
// every place a name is read answers the same rows and takes away the engine's choice of
// materializing it, which is the only reason to name a step.
func TestCTESurvivesIntoTheStatement(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "one name, one with",
			sql:  "with recent as (select * from orders) select count(*) as n from recent",
			want: []string{
				"WITH recent AS (SELECT",
				"FROM public.orders)",
				"FROM recent",
			},
		},
		{
			name: "a chain reads the name before it",
			sql: "with a as (select id from orders), b as (select id from a) " +
				"select count(*) as n from b",
			want: []string{
				"WITH a AS (SELECT",
				"b AS (SELECT a.id AS id FROM a)",
				"FROM b",
			},
		},
		{
			// One name read twice is one entry: the engine materializes it once and both aliases
			// read that result.
			name: "a name read twice is written once",
			sql:  "with b as (select id from orders) select l.id from b l cross join b r",
			want: []string{
				"WITH b AS (SELECT",
				"SELECT l.id AS id FROM b AS l",
				`FROM b AS l CROSS JOIN b AS r`,
			},
		},
		{
			name: "a CTE first referenced by a join",
			sql:  "with b as (select id from orders) select r.id from orders l cross join b r",
			want: []string{
				"WITH b AS (SELECT",
				"SELECT r.id AS id FROM public.orders AS l CROSS JOIN b AS r",
			},
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			parsed, err := sqlparse.Parse(one.sql)
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			declared := testquery.Fixture()
			question, err := sqlparse.ToQuestion(parsed, declared)
			if err != nil {
				t.Fatalf("refused by the question: %v", err)
			}
			got, fields := testquery.Resolve(t, datasource.PostgreSQL, declared, *question)
			if len(fields) > 0 {
				t.Fatalf("refused by the compiler: %v", fields)
			}
			plain := testquery.Unquoted(got)
			for _, want := range one.want {
				if !strings.Contains(plain, want) {
					t.Fatalf("the statement lost %q:\n  %s", want, plain)
				}
			}
			if strings.Count(plain, "WITH ") != 1 {
				t.Fatalf("one statement, one `with`:\n  %s", plain)
			}
		})
	}
}

// A name is a name: the body is not written where the name is read.
func TestCTEIsNotInlined(t *testing.T) {
	parsed, err := sqlparse.Parse("with recent as (select * from orders) select count(*) as n from recent")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	declared := testquery.Fixture()
	question, err := sqlparse.ToQuestion(parsed, declared)
	if err != nil {
		t.Fatalf("refused by the question: %v", err)
	}
	got, fields := testquery.Resolve(t, datasource.PostgreSQL, declared, *question)
	if len(fields) > 0 {
		t.Fatalf("refused by the compiler: %v", fields)
	}
	plain := testquery.Unquoted(got)
	if strings.Count(plain, "FROM public.orders") != 1 {
		t.Fatalf("the table is read more than once — the body was written out again:\n  %s", plain)
	}
	if !strings.Contains(plain, "FROM recent") {
		t.Fatalf("the statement does not read the name it gave:\n  %s", plain)
	}
}
