package sqlparse

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// declared is a dataset as the platform knows it: the columns, the order, and the flags that decide
// what may be done with each one. `internal_note` is here on purpose — it is a column nobody may
// show, and the point of these cases is that expanding `*` does not quietly leave it out.
func declared() map[string]*domain.Dataset {
	return map[string]*domain.Dataset{
		"orders": {Slug: "orders", Columns: []domain.DatasetColumn{
			{Name: "order_id", Dimension: true, Filterable: true},
			{Name: "region", Dimension: true, Filterable: true},
			{Name: "amount", Dimension: true, Filterable: true, Aggregatable: true},
			{Name: "internal_note", Filterable: true},
		}},
		"cohorts": {Slug: "cohorts", Columns: []domain.DatasetColumn{
			{Name: "user_id", Dimension: true, Filterable: true},
			{Name: "cohort", Dimension: true, Filterable: true},
		}},
	}
}

func TestExpandStar(t *testing.T) {
	t.Run("one source, in the order it declares", func(t *testing.T) {
		q := parsed(t, "select *, sum(amount) from orders where region = 'x'")
		got, err := Expand(q, declared())
		if err != nil {
			t.Fatalf("%v", err)
		}
		want := "select order_id, region, amount, internal_note, sum(amount) from orders where (region = 'x')"
		if line := shape(got); line != want {
			t.Errorf("got\n  %s\nwant\n  %s", line, want)
		}
	})

	// The column a reader may not see is still in the list. Leaving it out would be this layer
	// deciding what a reader sees; the check that refuses it belongs to the semantic layer, and it
	// has a message that says which column and why.
	t.Run("a column that may not appear is kept, not dropped", func(t *testing.T) {
		q := parsed(t, "select * from orders")
		got, err := Expand(q, declared())
		if err != nil {
			t.Fatalf("%v", err)
		}
		if !strings.Contains(shape(got), "internal_note") {
			t.Errorf("the column was dropped: %s", shape(got))
		}
	})

	t.Run("the input is left as it was", func(t *testing.T) {
		q := parsed(t, "select * from orders")
		if _, err := Expand(q, declared()); err != nil {
			t.Fatalf("%v", err)
		}
		if !q.Select[0].Star {
			t.Error("expanding rewrote the statement it was given")
		}
	})

	t.Run("two sources need to be told which", func(t *testing.T) {
		q := parsed(t, `select * from "orders" o join "cohorts" c on o.order_id = c.user_id`)
		_, err := Expand(q, declared())
		if err == nil {
			t.Fatal("expanded a `*` that could mean either side")
		}
		if !strings.Contains(err.Error(), "write `name.*`") {
			t.Errorf("got %q", err)
		}
		if refusal, ok := err.(*Error); !ok || refusal.Line != 1 || refusal.Column != 8 {
			t.Errorf("no position: %v", err)
		}
	})

	t.Run("the side a star names", func(t *testing.T) {
		q := parsed(t, `select c.* from "orders" o join "cohorts" c on o.order_id = c.user_id`)
		got, err := Expand(q, declared())
		if err != nil {
			t.Fatalf("%v", err)
		}
		if line := shape(got); !strings.HasPrefix(line, "select c.user_id, c.cohort from") {
			t.Errorf("got %s", line)
		}
	})

	t.Run("a side that is not read", func(t *testing.T) {
		q := parsed(t, "select x.* from orders")
		if _, err := Expand(q, declared()); err == nil ||
			!strings.Contains(err.Error(), "is not a source of this statement") {
			t.Errorf("got %v", err)
		}
	})

	t.Run("mixed-case alias stars resolve their source", func(t *testing.T) {
		q := parsed(t, `SELECT C.* FROM Orders O JOIN Cohorts C ON O.Order_ID = C.User_ID`)
		got, err := Expand(q, declared())
		if err != nil {
			t.Fatal(err)
		}
		want := "select c.user_id, c.cohort from orders o inner join cohorts c on (o.order_id = c.user_id)"
		if line := shape(got); line != want {
			t.Errorf("got %s, want %s", line, want)
		}
	})

	t.Run("quoted sources and stars preserve case", func(t *testing.T) {
		q := parsed(t, `select "C".* from orders "O" join "Cohorts" "C" on "O".order_id = "C"."User_ID"`)
		got, err := Expand(q, map[string]*domain.Dataset{
			"Cohorts": {Slug: "Cohorts", Columns: []domain.DatasetColumn{{Name: "User_ID"}, {Name: "Cohort"}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		want := "select C.User_ID, C.Cohort from orders O inner join Cohorts C on (O.order_id = C.User_ID)"
		if line := shape(got); line != want {
			t.Errorf("got %s, want %s", line, want)
		}
	})

	t.Run("quoted sources do not match bare names with different case", func(t *testing.T) {
		q := parsed(t, `select c.* from orders o join cohorts "C" on o.order_id = "C".user_id`)
		_, err := Expand(q, declared())
		if err == nil || !strings.Contains(err.Error(), "is not a source of this statement") {
			t.Errorf("got %v", err)
		}
	})

	// A question in brackets has no declaration of its own, so `*` over it stands for the names it
	// projects — and only for names: a star there, or an expression nobody named, leaves nothing to
	// stand for, and guessing would be this layer deciding the shape of an answer.
	t.Run("a derived table, by the names it projects", func(t *testing.T) {
		q := parsed(t, `select x.* from (select order_id, region from "orders") x`)
		got, err := Expand(q, declared())
		if err != nil {
			t.Fatalf("%v", err)
		}
		// One source needs no qualification, even when it was written `x.*`: the pair of names it
		// stands for is unambiguous, and adding `x.` would be writing something nobody wrote.
		want := "select order_id, region from (select order_id, region from orders) x"
		if line := shape(got); line != want {
			t.Errorf("got\n  %s\nwant\n  %s", line, want)
		}
	})

	t.Run("a derived table that projects a star", func(t *testing.T) {
		q := parsed(t, `select * from (select * from "orders") x`)
		_, err := Expand(q, declared())
		if err == nil || !strings.Contains(err.Error(), "selects `*` too") {
			t.Errorf("got %v", err)
		}
	})

	t.Run("a derived table with a name nobody wrote", func(t *testing.T) {
		q := parsed(t, `select * from (select order_id + 1 from "orders") x`)
		_, err := Expand(q, declared())
		if err == nil || !strings.Contains(err.Error(), "needs a name before `*`") {
			t.Errorf("got %v", err)
		}
	})

	t.Run("a source nothing declared", func(t *testing.T) {
		q := parsed(t, `select * from "unknown"`)
		_, err := Expand(q, declared())
		if err == nil || !strings.Contains(err.Error(), "no declaration for `unknown`") {
			t.Errorf("got %v", err)
		}
	})
}

// parsed is one statement read, failing the case if it does not read.
func parsed(t *testing.T, sql string) *Query {
	t.Helper()
	q, err := Parse(sql)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return q
}
