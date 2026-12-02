package verification

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func TestLiterals(t *testing.T) {
	where := func(value domain.Expr) domain.Question {
		return domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Where:  []domain.Expr{binary(domain.OpEq, column("status"), value)},
		}
	}
	cases := []struct{ name, kind, value, want string }{
		{"text", datasource.TypeText, "paid", "status = 'paid'"},
		{"an empty string", datasource.TypeText, "", "status = ''"},
		{"a quote inside", datasource.TypeText, "O'Brien", `status = 'O''Brien'`},
		{"a number", datasource.TypeNumber, "42", "status = 42"},
		{"a number with room around it", datasource.TypeNumber, " 42 ", "status = 42"},
		{"a fraction", datasource.TypeNumber, "-1.5", "status = -1.5"},
		{"true", datasource.TypeBoolean, "true", "status = true"},
		{"a date written out", datasource.TypeDate, "2026-10-01", "status = '2026-10-01'"},
		{"a moment written out", datasource.TypeDateTime, "2026-10-01T00:00:00Z",
			"status = '2026-10-01T00:00:00Z'"},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			got := statement(t, where(literal(one.kind, one.value)))
			if !strings.Contains(got, one.want) {
				t.Errorf("got %s\nwant it to hold %s", got, one.want)
			}
		})
	}

	t.Run("a kind nobody declared", func(t *testing.T) {
		expects(t, where(literal("money", "1")), "where[0].args[1]", `"money" is not a kind of value`)
	})

	t.Run("a number that is not one", func(t *testing.T) {
		// Not quoted into safety either: a constant that is not a number is refused.
		for _, value := range []string{"1; drop table orders", "NaN", "Inf", "", "0x1p-2"} {
			expects(t, where(literal(datasource.TypeNumber, value)), "where[0].args[1]", "is not a number")
		}
	})

	t.Run("a truth value that is not one", func(t *testing.T) {
		expects(t, where(literal(datasource.TypeBoolean, "yes")), "where[0].args[1]", `"yes" is not a boolean`)
	})
}

// --- functions --------------------------------------------------------------------------------

func TestFunctions(t *testing.T) {
	t.Run("a name nobody declared", func(t *testing.T) {
		expects(t, over("orders", call("nope", column("id")), "x"), "select[0]",
			`"nope" is not a function this build knows`)
	})

	t.Run("the wrong number of arguments", func(t *testing.T) {
		expects(t, over("orders", call("substr", column("day"), literal(datasource.TypeNumber, "1")), "x"),
			"select[0]", `"substr" takes 3 arguments, not 2`)
	})

	t.Run("count with nothing in it", func(t *testing.T) {
		got := statement(t, over("orders", call("count"), "n"))
		if !strings.Contains(got, "count(*) AS n") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("count of a column", func(t *testing.T) {
		got := statement(t, over("orders", call("count", column("status")), "n"))
		if !strings.Contains(got, "count(status) AS n") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("distinct count", func(t *testing.T) {
		got := statement(t, over("orders", distinctCount(column("id")), "n"))
		if !strings.Contains(got, "count(distinct id) AS n") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a variadic function", func(t *testing.T) {
		got := statement(t, over("orders", call("concat", column("status"), literal(datasource.TypeText, "-"),
			column("id")), "joined"))
		if !strings.Contains(got, "concat(status, '-', id) AS joined") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("an aggregate inside an aggregate", func(t *testing.T) {
		// `sum(count(*))` is not a number twice over: it is a question with nothing left to add.
		expects(t, over("orders", call("sum", call("count")), "x"), "select[0].args[0]",
			`"count" folds rows, and it may not sit inside another aggregate`)
	})

	t.Run("a measure inside an aggregate", func(t *testing.T) {
		expects(t, over("orders", call("sum", measure("revenue")), "x"), "select[0].args[0]",
			"is already a measure")
	})

	t.Run("a scalar function around an aggregate is not nesting", func(t *testing.T) {
		got := statement(t, over("orders", call("round", call("sum", column("amount")),
			literal(datasource.TypeNumber, "0")), "revenue"))
		if !strings.Contains(got, "round(CAST(sum(amount) AS numeric), CAST(0 AS integer))") {
			t.Errorf("got %s", got)
		}
	})
}

// --- operators --------------------------------------------------------------------------------

func TestOperators(t *testing.T) {
	where := func(expression domain.Expr) domain.Question {
		return domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Where:  []domain.Expr{expression},
		}
	}
	s := func(value string) domain.Expr { return literal(datasource.TypeText, value) }

	written := []struct {
		name       string
		expression domain.Expr
		want       string
	}{
		{"add", binary(domain.OpAdd, column("amount"), literal(datasource.TypeNumber, "1")), "amount + 1"},
		{"subtract", binary(domain.OpSub, column("amount"), literal(datasource.TypeNumber, "1")), "amount - 1"},
		{"multiply", binary(domain.OpMul, column("amount"), literal(datasource.TypeNumber, "2")), "amount * 2"},
		{"divide", binary(domain.OpDiv, column("amount"), literal(datasource.TypeNumber, "2")), "CAST(amount AS numeric) / 2"},
		{"remainder", binary(domain.OpMod, column("amount"), literal(datasource.TypeNumber, "2")), "amount % 2"},
		{"equals", binary(domain.OpEq, column("status"), s("a")), "status = 'a'"},
		{"not equals", binary(domain.OpNe, column("status"), s("a")), "status <> 'a'"},
		{"greater", binary(domain.OpGt, column("amount"), literal(datasource.TypeNumber, "1")), "amount > 1"},
		{"greater or equal", binary(domain.OpGte, column("amount"), literal(datasource.TypeNumber, "1")), "amount >= 1"},
		{"less", binary(domain.OpLt, column("amount"), literal(datasource.TypeNumber, "1")), "amount < 1"},
		{"less or equal", binary(domain.OpLte, column("amount"), literal(datasource.TypeNumber, "1")), "amount <= 1"},
		{"in", binary(domain.OpIn, column("status"), list(s("a"), s("b"))), "status IN ('a', 'b')"},
		{"not in", binary(domain.OpNotIn, column("status"), list(s("a"))), "status NOT IN ('a')"},
		{"like", binary(domain.OpLike, column("status"), s("%a%")), "status LIKE '%a%'"},
		{"is null", unary(domain.OpIsNull, column("status")), "status IS NULL"},
		{"is not null", unary(domain.OpIsNotNull, column("status")), "status IS NOT NULL"},
		{"not", unary(domain.OpNot, binary(domain.OpEq, column("status"), s("a"))), "NOT (status = 'a')"},
	}
	for _, one := range written {
		t.Run(one.name, func(t *testing.T) {
			expression, want := one.expression, one.want
			switch expression.Op {
			case domain.OpAdd, domain.OpSub, domain.OpMul, domain.OpDiv, domain.OpMod:
				// Arithmetic values need an explicit comparison in WHERE.
				expression = binary(domain.OpGt, expression, literal(datasource.TypeNumber, "0"))
				want += " > 0"
			}
			got := statement(t, where(expression))
			if !strings.Contains(got, "WHERE "+want) {
				t.Errorf("got %s\nwant it to hold WHERE %s", got, one.want)
			}
		})
	}

	t.Run("and inside or says which it means", func(t *testing.T) {
		// `a OR b AND c` is two different conditions depending on who reads it; the tree means one.
		got := statement(t, domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Where: []domain.Expr{
				binary(domain.OpOr,
					binary(domain.OpAnd,
						binary(domain.OpEq, column("status"), s("paid")),
						binary(domain.OpNe, column("status"), s("void"))),
					binary(domain.OpEq, column("status"), s("refunded"))),
				binary(domain.OpEq, column("id"), s("x")),
			},
		})
		want := "WHERE ((status = 'paid' AND status <> 'void') OR status = 'refunded') AND id = 'x'"
		if !strings.Contains(got, want) {
			t.Errorf("got %s\nwant it to hold %s", got, want)
		}
	})

	t.Run("an operator nobody declared", func(t *testing.T) {
		expects(t, where(binary("between", column("amount"), literal(datasource.TypeNumber, "1"))), "where[0]",
			`"between" is not an operator this build knows`)
	})

	t.Run("a two-sided operator with one side", func(t *testing.T) {
		expects(t, where(unary(domain.OpEq, column("amount"))), "where[0]",
			`"eq" is not an operator that takes one side`)
	})

	t.Run("a one-sided operator with two", func(t *testing.T) {
		expects(t, where(unary(domain.OpIsNull, column("status"), column("id"))), "where[0]",
			`"is_null" takes one side`)
	})

	t.Run("a list is written by the operator that takes it", func(t *testing.T) {
		// It only means anything as the right side of `in`, and the operator writes the brackets.
		got := statement(t, where(binary(domain.OpIn, column("status"), list(s("a"), s("b"), s("c")))))
		if !strings.Contains(got, "status IN ('a', 'b', 'c')") {
			t.Errorf("got %s", got)
		}
	})
}

// --- the clauses that narrow ------------------------------------------------------------------

func TestWhereAndHaving(t *testing.T) {
	t.Run("where narrows rows and having narrows groups", func(t *testing.T) {
		got := statement(t, domain.Question{
			Select: []domain.Select{
				{Expr: column("status"), Key: "status"},
				{Expr: measure("revenue"), Key: "revenue"},
			},
			From:  domain.Source{Dataset: "orders"},
			Group: []int{1},
			Where: []domain.Expr{binary(domain.OpEq, column("status"), literal(datasource.TypeText, "paid"))},
			Having: []domain.Expr{
				binary(domain.OpGt, measure("revenue"), literal(datasource.TypeNumber, "100")),
			},
		})
		want := "WHERE status = 'paid' GROUP BY 1 HAVING (sum(amount)) > 100"
		if !strings.Contains(got, want) {
			t.Errorf("got %s\nwant it to hold %s", got, want)
		}
	})

	t.Run("an aggregate in where", func(t *testing.T) {
		// What has not been aggregated cannot be compared as if it had.
		expects(t, domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Where:  []domain.Expr{binary(domain.OpGt, measure("revenue"), literal(datasource.TypeNumber, "1"))},
		}, "where[0]", "runs before anything is aggregated")
	})

	t.Run("several conditions are joined with and", func(t *testing.T) {
		got := statement(t, domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Where: []domain.Expr{
				binary(domain.OpEq, column("status"), literal(datasource.TypeText, "a")),
				binary(domain.OpNe, column("status"), literal(datasource.TypeText, "b")),
			},
		})
		if !strings.Contains(got, "WHERE status = 'a' AND status <> 'b'") {
			t.Errorf("got %s", got)
		}
	})
}

func TestOrder(t *testing.T) {
	t.Run("an order names the answer it sorted by", func(t *testing.T) {
		// The selection is `substr(…) AS month`; the order says `month` rather than recomputing it.
		got := statement(t, domain.Question{
			Select: []domain.Select{
				{Expr: by("day", "month"), Key: "month"},
				{Expr: measure("revenue"), Key: "revenue"},
			},
			From:  domain.Source{Dataset: "orders"},
			Group: []int{1},
			Order: []domain.Sort{{Expr: column("month")}, {Expr: measure("revenue"), Desc: true}},
		})
		if !strings.Contains(got, "ORDER BY month, revenue DESC") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("an order that is an expression", func(t *testing.T) {
		got := statement(t, domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Order:  []domain.Sort{{Expr: call("sum", column("amount")), Desc: true}},
		})
		if !strings.Contains(got, "ORDER BY sum(amount) DESC") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("an order by a name nobody declared", func(t *testing.T) {
		expects(t, domain.Question{
			Select: selectOne(column("status"), "status"),
			From:   domain.Source{Dataset: "orders"},
			Order:  []domain.Sort{{Expr: column("nope")}},
		}, "order[0]", `no column or measure named "nope"`)
	})

	t.Run("a selected name wins over a column of the same name", func(t *testing.T) {
		// An engine reads an output name before an input one, and so does this.
		got := statement(t, domain.Question{
			Select: []domain.Select{
				{Expr: literal(datasource.TypeNumber, "1"), Key: "status"},
				{Expr: measure("revenue"), Key: "revenue"},
			},
			From:  domain.Source{Dataset: "orders"},
			Group: []int{1},
			Order: []domain.Sort{{Expr: column("status")}},
		})
		if !strings.Contains(got, "ORDER BY status") {
			t.Errorf("got %s", got)
		}
	})
}

func TestWindow(t *testing.T) {
	withWindow := func(limit, offset int) domain.Question {
		return domain.Question{
			Select: selectOne(column("status"), "status"),
			From:   domain.Source{Dataset: "orders"},
			Limit:  limit,
			Offset: offset,
		}
	}
	cases := []struct {
		name          string
		limit, offset int
		want          string
	}{
		{"none named", 0, 0, "LIMIT 1000"},
		{"as asked", 5, 0, "LIMIT 5"},
		{"more than the ceiling", 999999, 0, "LIMIT 20000"},
		{"a negative", -3, 0, "LIMIT 1000"},
		{"with an offset", 5, 10, "LIMIT 5 OFFSET 10"},
		{"a negative offset", 5, -5, "LIMIT 5"},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			got := statement(t, withWindow(one.limit, one.offset))
			if !strings.HasSuffix(got, one.want) {
				t.Errorf("got %s\nwant it to end with %s", got, one.want)
			}
		})
	}

	t.Run("a nested question can limit its own rows", func(t *testing.T) {
		inner := withWindow(5, 0)
		got := statement(t, domain.Question{
			Select: selectOne(column("status"), "status"),
			From:   domain.Source{Query: &inner},
		})
		if !strings.Contains(got, "LIMIT 5)") || !strings.HasSuffix(got, "LIMIT 1000") {
			t.Fatalf("nested and top-level limits must be independent: %s", got)
		}
	})
}
