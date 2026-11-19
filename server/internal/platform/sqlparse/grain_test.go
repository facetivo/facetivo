package sqlparse

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// `date_trunc` is how a statement says "read this column by the day". The tree it produces is a
// column with a grain rather than a call, which is what puts it on the same path as every other
// grain: one set of permission checks, one per-engine translation (`Dialect.Round`).
func TestDateTruncReadsAColumnByItsGrain(t *testing.T) {
	cases := []struct {
		sql   string
		name  string
		from  string
		grain string
	}{
		{"select date_trunc('day', ordered_on) as day from orders", "ordered_on", "", domain.GrainDay},
		{"select date_trunc('month', o.ordered_on) as month from orders o", "ordered_on", "o", domain.GrainMonth},
		{"select date_trunc('quarter', ordered_on) as q from orders where is_paid", "ordered_on", "", domain.GrainQuarter},
	}
	for _, one := range cases {
		t.Run(one.grain, func(t *testing.T) {
			query, err := Parse(one.sql)
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			converted, err := ToQuestion(query, declared())
			if err != nil {
				t.Fatalf("conversion failed: %v", err)
			}
			expr := converted.Select[0].Expr
			if expr.Kind != domain.ExprColumn || expr.Name != one.name || expr.From != one.from {
				t.Fatalf("read as %+v, want the column %s.%s", expr, one.from, one.name)
			}
			if expr.Grain != one.grain {
				t.Fatalf("grain is %q, want %q", expr.Grain, one.grain)
			}
		})
	}
}

// `date_trunc` is not a function the tree carries: a statement that used it where a value is
// expected would be a call nothing downstream knows how to write.
func TestDateTruncIsNotAFunctionCall(t *testing.T) {
	query, err := Parse("select date_trunc('day', ordered_on) as day from orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if query.Select[0].Expr.Kind == domain.ExprCall {
		t.Fatal("it was kept as a call")
	}
}

// A bucket around something that is not a column stays a call: the compiler turns it into the
// engine's word for the bucket, because there is no declaration to carry the grain on.
func TestDateTruncAroundAValueStaysACall(t *testing.T) {
	query, err := Parse("select date_trunc('day', now()) as bucket from orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	expr := query.Select[0].Expr
	if expr.Kind != domain.ExprCall || expr.Fn != "date_trunc" || len(expr.Args) != 2 {
		t.Fatalf("read as %+v, want a date_trunc call", expr)
	}
	if expr.Args[1].Kind != domain.ExprCall || expr.Args[1].Fn != "now" {
		t.Fatalf("the clock was not read: %+v", expr.Args[1])
	}
}

func TestNestedDateTruncStaysACall(t *testing.T) {
	for _, sql := range []string{
		`select date_trunc('day', profile.created_at) as day from records`,
		`select date_trunc('day', r.orders[1].created_at) as day from records r`,
	} {
		q := parsed(t, sql)
		got, err := ToQuestion(q, nestedDeclared())
		if err != nil {
			t.Fatal(err)
		}
		e := got.Select[0].Expr
		if e.Kind != domain.ExprCall || e.Fn != "date_trunc" || e.Args[1].Kind != domain.ExprField {
			t.Fatalf("nested time access must remain a call: %+v", e)
		}
	}
	q := parsed(t, `select date_trunc('day', date_trunc('month', r.ordered_on)) as day from orders r`)
	if _, err := ToQuestion(q, declared()); err == nil || !strings.Contains(err.Error(), "already read by the month") {
		t.Fatalf("duplicate grains on a qualified column must be refused: %v", err)
	}
}

func TestRefusesDateTrunc(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want string
	}{
		{
			name: "one argument",
			sql:  "select date_trunc('day') as day from orders",
			want: "takes a grain and a column",
		},
		{
			name: "a grain it does not have",
			sql:  "select date_trunc('fortnight', ordered_on) as day from orders",
			want: "the first argument of `date_trunc` is a grain",
		},
		{
			name: "a column where the grain should be",
			sql:  "select date_trunc(ordered_on, ordered_on) as day from orders",
			want: "the first argument of `date_trunc` is a grain",
		},
		{
			name: "two grains",
			sql:  "select date_trunc('day', date_trunc('month', ordered_on)) as day from orders",
			want: "already read by the month",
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
