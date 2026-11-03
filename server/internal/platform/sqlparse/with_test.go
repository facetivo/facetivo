package sqlparse

import (
	"strings"
	"testing"
)

// A `with` is translated away before anything else sees the statement, so what these cases assert
// is the shape that translation leaves behind: a source that is a question in brackets instead of a
// dataset name, and no trace of the name it was read under.

func TestWithBecomesASource(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		// want is the flattened tree: a source written `(…)` is a question standing where a dataset
		// would, which is exactly how a derived table reads.
		want string
	}{
		{
			name: "one name, read once",
			sql:  "with recent as (select id, amount from orders) select id, amount from recent",
			want: "select id, amount from (select id, amount from orders) recent",
		},
		{
			name: "a chain: each name reads the one before it",
			sql: "with a as (select id from orders), b as (select id from a) " +
				"select id from b",
			want: "select id from (select id from (select id from orders) a) b",
		},
		{
			name: "the name is the alias when the statement gives none",
			sql:  "with recent as (select id from orders) select r.id from recent r",
			want: "select r.id from (select id from orders) r",
		},
		{
			name: "joined to a dataset, like any other source",
			sql: "with recent as (select id from orders) " +
				"select o.id, r.id from orders o join recent r on o.id = r.id",
			want: "select o.id, r.id from orders o inner join (select id from orders) r on (o.id = r.id)",
		},
		{
			// SQL says the name in the statement wins. This is also what keeps a statement from
			// reading a dataset nobody meant it to read.
			name: "a name shadows a dataset called the same",
			sql:  "with orders as (select id from paid) select id from orders",
			want: "select id from (select id from paid) orders",
		},
		{
			name: "a `with` inside a question in brackets",
			sql:  "select s.id from (with x as (select id from orders) select id from x) s",
			want: "select s.id from (select id from (select id from orders) x) s",
		},
		{
			name: "a name read twice is written twice",
			sql: "with b as (select id from orders) " +
				"select l.id from b l join b r on l.id = r.id",
			want: "select l.id from (select id from orders) l inner join (select id from orders) r on (l.id = r.id)",
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			query, err := Parse(one.sql)
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if got := shape(query); got != one.want {
				t.Fatalf("read as\n  %s\nwant\n  %s", got, one.want)
			}
			if leaves := datasetsOf(query); len(leaves) == 0 {
				t.Fatal("no dataset survived the translation: the statement would touch nothing")
			}
		})
	}
}

// A name read twice is one question, read twice: the body is written into the `with` clause once and
// the engine decides whether to keep the rows. Two copies would answer the same rows and quietly take
// that decision away.
func TestWithIsNamedOnceAndReadTwice(t *testing.T) {
	query, err := Parse("with b as (select id from orders) select l.id from b l join b r on l.id = r.id")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if len(query.With) != 1 {
		t.Fatalf("the statement named %d questions, want 1", len(query.With))
	}
	if query.With[0].Name != "b" || query.With[0].Query == nil {
		t.Fatalf("the name or body was lost: %+v", query.With[0])
	}
	for at, rel := range query.From {
		if rel.CTE != "b" {
			t.Fatalf("source %d reads %q, want it read by the name the statement gave", at, rel.CTE)
		}
		if rel.Query != query.With[0].Query {
			t.Fatalf("source %d carries its own copy of the body", at)
		}
	}
}

// A name read twice must not grow the statement: the body is one question, whatever the engine does
// with it.
func TestWithDoesNotDuplicate(t *testing.T) {
	query, err := Parse("with a as (select id from orders), b as (select id from a) " +
		"select l.id from b l cross join b r")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if len(query.With) != 2 {
		t.Fatalf("named %d questions, want 2", len(query.With))
	}
	if query.With[1].Query.From[0].Query != query.With[0].Query {
		t.Fatal("the second name copied the first instead of reading it")
	}
}

func TestRefusesWith(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want string
	}{
		{
			name: "recursive",
			sql:  "with recursive t as (select 1 as n from orders) select n from t",
			want: "a recursive `with` is not read here",
		},
		{
			name: "a column list",
			sql:  "with t (a) as (select id from orders) select a from t",
			want: "a column list on a `with` is not read here",
		},
		{
			name: "materialized",
			sql:  "with t as materialized (select id from orders) select id from t",
			want: "`materialized` is not read here",
		},
		{
			name: "not materialized",
			sql:  "with t as not materialized (select id from orders) select id from t",
			want: "`materialized` is not read here",
		},
		{
			name: "the name read from its own body",
			sql:  "with t as (select id from t) select id from t",
			want: "cannot read itself",
		},
		{
			name: "one name twice",
			sql:  "with t as (select id from orders), t as (select id from paid) select id from t",
			want: "is named twice in one `with`",
		},
		{
			name: "a question that never ends",
			sql:  "with t as (select id from orders) select id from t where",
			want: "expected",
		},
		{
			name: "nothing after the name",
			sql:  "with t select id from orders",
			want: "expected `as`",
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			_, err := Parse(one.sql)
			if err == nil {
				t.Fatalf("read: %s", one.sql)
			}
			if !strings.Contains(err.Error(), one.want) {
				t.Fatalf("refused with %q, want it to say %q", err.Error(), one.want)
			}
		})
	}
}

// A `with` may name at most withMaxCTEs questions.
func TestRefusesTooManyNames(t *testing.T) {
	var b strings.Builder
	b.WriteString("with ")
	for i := 0; i < withMaxCTEs+1; i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("t")
		b.WriteString(string(rune('a' + i)))
		b.WriteString(" as (select id from orders)")
	}
	b.WriteString(" select id from ta")
	_, err := Parse(b.String())
	if err == nil || !strings.Contains(err.Error(), "more than 12") {
		t.Fatalf("want a refusal about the count, got %v", err)
	}
}

// datasetsOf is every dataset the translated statement would read — what the walk downstream uses
// to decide what this statement touches. A translation that lost one would be a statement nobody
// could authorize.
func datasetsOf(q *Query) []string {
	var out []string
	for _, rel := range q.From {
		if rel.Query != nil {
			out = append(out, datasetsOf(rel.Query)...)
			continue
		}
		if rel.Dataset != "" {
			out = append(out, rel.Dataset)
		}
	}
	return out
}
