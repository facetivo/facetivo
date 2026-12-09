package verification

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func TestSelection(t *testing.T) {
	t.Run("a value", func(t *testing.T) {
		want := "SELECT status AS status FROM public.orders LIMIT 1000"
		if got := statement(t, over("orders", column("status"), "status")); got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("a value and a number", func(t *testing.T) {
		want := "SELECT status AS status, sum(amount) AS revenue FROM public.orders GROUP BY 1 LIMIT 1000"
		got := statement(t, domain.Question{
			Select: []domain.Select{
				{Expr: column("status"), Key: "status"},
				{Expr: measure("revenue"), Key: "revenue"},
			},
			From:  domain.Source{Dataset: "orders"},
			Group: []int{1},
		})
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("several values need no group", func(t *testing.T) {
		// With no number in the answer every row is already its own answer; grouping it would only
		// collapse equal rows, which is not what was asked.
		want := "SELECT id AS id, status AS status FROM public.orders LIMIT 1000"
		got := statement(t, domain.Question{
			Select: []domain.Select{
				{Expr: column("id"), Key: "id"},
				{Expr: column("status"), Key: "status"},
			},
			From: domain.Source{Dataset: "orders"},
		})
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("an expression that does not aggregate is a value", func(t *testing.T) {
		got := statement(t, over("orders",
			call("substr", column("day"), literal(datasource.TypeNumber, "1"),
				literal(datasource.TypeNumber, "7")), "day_month"))
		if !strings.Contains(got, "substr(to_char(created_at, 'YYYY-MM-DD'), 1, 7) AS day_month") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("an expression that aggregates is a number", func(t *testing.T) {
		got := statement(t, over("orders",
			call("sum", binary(domain.OpMul, column("amount"), literal(datasource.TypeNumber, "2"))), "double"))
		if !strings.Contains(got, "sum(amount * 2) AS double") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a number under a scalar function is still a number", func(t *testing.T) {
		// The role is read off the tree, not off the outermost name: `round` folds nothing, `sum`
		// under it folds everything, so the selection is a number and needs no group.
		want := "SELECT round(CAST(sum(amount) AS numeric), CAST(2 AS integer)) AS revenue FROM public.orders LIMIT 1000"
		if got := statement(t, over("orders", call("round", measure("revenue"),
			literal(datasource.TypeNumber, "2")), "revenue")); got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("a case is one expression", func(t *testing.T) {
		got := statement(t, over("orders", whens(domain.When{
			Cond: binary(domain.OpEq, column("status"), literal(datasource.TypeText, "paid")),
			Then: literal(datasource.TypeNumber, "1"),
		}), "is_paid"))
		if !strings.Contains(got, "CASE WHEN status = 'paid' THEN 1 END AS is_paid") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a case may end in an else", func(t *testing.T) {
		otherwise := literal(datasource.TypeNumber, "0")
		expression := whens(domain.When{
			Cond: binary(domain.OpEq, column("status"), literal(datasource.TypeText, "paid")),
			Then: literal(datasource.TypeNumber, "1"),
		})
		expression.Else = &otherwise
		got := statement(t, over("orders", expression, "is_paid"))
		if !strings.Contains(got, "CASE WHEN status = 'paid' THEN 1 ELSE 0 END") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a constant may be selected", func(t *testing.T) {
		want := "SELECT 1 AS one FROM public.orders LIMIT 1000"
		if got := statement(t, over("orders", literal(datasource.TypeNumber, "1"), "one")); got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("a virtual dataset is read as a subquery", func(t *testing.T) {
		want := "SELECT id AS id FROM (SELECT id, title FROM conversations) AS data LIMIT 1000"
		if got := statement(t, over("threads", column("id"), "id")); got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})
}

func TestSelectionRefusals(t *testing.T) {
	t.Run("nothing selected", func(t *testing.T) {
		expects(t, domain.Question{From: domain.Source{Dataset: "orders"}}, "select",
			"selects nothing")
	})

	t.Run("a name an answer cannot carry", func(t *testing.T) {
		// A space is a name now — "订单 数量" is a label somebody reads — so what is refused here is a
		// name that begins with a digit, which reads as a number wherever it is written.
		expects(t, over("orders", column("status"), "1 status"), "select[0].key",
			"is not a name an answer can carry")
	})

	t.Run("a column selected under no key at all", func(t *testing.T) {
		// A column's own name is the key, so leaving it out is not an omission — it is the ordinary
		// case, and the answer carries the name the question wrote.
		got := statement(t, over("orders", column("status"), ""))
		if got != "SELECT status AS status FROM public.orders LIMIT 1000" {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a value with no name of its own", func(t *testing.T) {
		// `sum(amount)` is not a column: there is nothing to default the key to, and an invented
		// one (`expr_1`) would be a name nothing could refer back to.
		expects(t, over("orders", call("sum", column("amount")), ""), "select[0].key",
			"has no name of its own")
	})

	t.Run("the old spelling of a key", func(t *testing.T) {
		// A question written before keys existed is still read: `as` is what the field was called,
		// and a note or a reply holding one keeps meaning what it meant.
		want := "SELECT sum(amount) AS revenue FROM public.orders LIMIT 1000"
		got := statement(t, domain.Question{
			Select: []domain.Select{{Expr: call("sum", column("amount")), As: "revenue"}},
			From:   domain.Source{Dataset: "orders"},
		})
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("a key wins over the old spelling", func(t *testing.T) {
		want := "SELECT sum(amount) AS revenue FROM public.orders LIMIT 1000"
		got := statement(t, domain.Question{
			Select: []domain.Select{{Expr: call("sum", column("amount")), Key: "revenue", As: "total"}},
			From:   domain.Source{Dataset: "orders"},
		})
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("two selections under one key", func(t *testing.T) {
		// Legal SQL, unreadable answer: the key is how a group position, an order and a drawing each
		// point at one of them.
		expects(t, domain.Question{
			Select: []domain.Select{
				{Expr: column("id"), Key: "same"},
				{Expr: column("status"), Key: "same"},
			},
			From: domain.Source{Dataset: "orders"},
		}, "select[1].key", "names more than one selection")
	})

	t.Run("a value that is not grouped", func(t *testing.T) {
		expects(t, domain.Question{
			Select: []domain.Select{
				{Expr: column("status"), Key: "status"},
				{Expr: measure("revenue"), Key: "revenue"},
			},
			From: domain.Source{Dataset: "orders"},
		}, "select", "not grouped by")
	})

	t.Run("a group position that is not a selection", func(t *testing.T) {
		expects(t, domain.Question{
			Select: selectOne(column("status"), "status"),
			From:   domain.Source{Dataset: "orders"},
			Group:  []int{2},
		}, "select", "group 2 is not one of the selections")
	})

	t.Run("a group position that is a number", func(t *testing.T) {
		expects(t, domain.Question{
			Select: []domain.Select{
				{Expr: column("status"), Key: "status"},
				{Expr: measure("revenue"), Key: "revenue"},
			},
			From:  domain.Source{Dataset: "orders"},
			Group: []int{2},
		}, "select", "group 2 is a measure")
	})

	t.Run("a group position of zero", func(t *testing.T) {
		expects(t, domain.Question{
			Select: selectOne(column("status"), "status"),
			From:   domain.Source{Dataset: "orders"},
			Group:  []int{0},
		}, "select", "group 0 is not one of the selections")
	})
}

// --- what a name means ------------------------------------------------------------------------

func TestNames(t *testing.T) {
	t.Run("a bare name is this question's own source", func(t *testing.T) {
		want := "SELECT status AS status FROM public.orders LIMIT 1000"
		if got := statement(t, over("orders", column("status"), "status")); got != want {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a named source is written under its name", func(t *testing.T) {
		want := "SELECT o.status AS status FROM public.orders AS o LIMIT 1000"
		got := statement(t, domain.Question{
			Select: selectOne(column("status"), "status"),
			From:   domain.Source{Dataset: "orders", As: "o"},
		})
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("a name is looked up in the source it claims", func(t *testing.T) {
		got := statement(t, domain.Question{
			Select: selectOne(on("o", "status"), "status"),
			From:   domain.Source{Dataset: "orders", As: "o"},
		})
		if !strings.Contains(got, "SELECT o.status AS status") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a source nobody declared", func(t *testing.T) {
		expects(t, over("orders", on("x", "status"), "status"), "select[0]",
			`"x" is not a source of this question`)
	})

	t.Run("a column nobody declared", func(t *testing.T) {
		expects(t, over("orders", column("nope"), "nope"), "select[0]",
			`no column or measure named "nope"`)
	})

	t.Run("a source name that is not a name", func(t *testing.T) {
		expects(t, domain.Question{
			Select: selectOne(column("status"), "status"),
			From:   domain.Source{Dataset: "orders", As: "o."},
		}, "from.as", "is not a name")
	})

	t.Run("a dataset nobody declared", func(t *testing.T) {
		expects(t, over("nope", column("id"), "id"), "from.dataset", `no authorized dataset named "nope"`)
	})
}

// --- the flags, by the clause the column sits in ----------------------------------------------

func TestColumnFlags(t *testing.T) {
	t.Run("a column the dataset says nothing about may not be shown", func(t *testing.T) {
		expects(t, over("orders", column("secret"), "secret"), "select[0]", "not a dimension")
	})

	t.Run("nor sorted by", func(t *testing.T) {
		// Sorting is reading: a hidden column's order is its contents in a different order.
		expects(t, domain.Question{
			Select: selectOne(column("status"), "status"),
			From:   domain.Source{Dataset: "orders"},
			Order:  []domain.Sort{{Expr: column("secret")}},
		}, "order[0]", "not a dimension")
	})

	t.Run("a column that may not be compared", func(t *testing.T) {
		expects(t, domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Where:  []domain.Expr{binary(domain.OpGt, column("secret"), literal(datasource.TypeNumber, "1"))},
		}, "where[0]", "does not allow a condition on it")
	})

	t.Run("a column that may not be compared in having either", func(t *testing.T) {
		// One guess at a time is still a way to read a column nobody may see.
		expects(t, domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Having: []domain.Expr{binary(domain.OpEq, column("secret"), literal(datasource.TypeText, "x"))},
		}, "having[0]", "not a dimension")
	})

	t.Run("a quantity may be compared even though it may not be shown", func(t *testing.T) {
		// This is the whole point of two flags: `amount` is summed and filtered, never printed.
		got := statement(t, domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Where:  []domain.Expr{binary(domain.OpGt, column("amount"), literal(datasource.TypeNumber, "10"))},
		})
		if !strings.Contains(got, "WHERE amount > 10") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("but a quantity may not appear in the result", func(t *testing.T) {
		expects(t, over("orders", column("amount"), "amount"), "select[0]", "not a dimension")
	})

	t.Run("a value that may be filtered may not be printed", func(t *testing.T) {
		got := statement(t, domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Where:  []domain.Expr{binary(domain.OpEq, column("whisper"), literal(datasource.TypeText, "x"))},
		})
		if !strings.Contains(got, "WHERE whisper = 'x'") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a number that may be aggregated may not be compared", func(t *testing.T) {
		expects(t, domain.Question{
			Select: selectOne(call("sum", column("tally")), "total"),
			From:   domain.Source{Dataset: "orders"},
			Where:  []domain.Expr{binary(domain.OpGt, column("tally"), literal(datasource.TypeNumber, "1"))},
		}, "where[0]", "does not allow a condition on it")
	})

	t.Run("a column that may not be aggregated", func(t *testing.T) {
		expects(t, over("orders", call("sum", column("id")), "ids"), "select[0]", "may not be aggregated")
	})

	t.Run("a column that may be aggregated", func(t *testing.T) {
		got := statement(t, over("orders", call("sum", column("tally")), "total"))
		if !strings.Contains(got, "sum(tally) AS total") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a group position is a result, so it is held to the same flag", func(t *testing.T) {
		got := statement(t, domain.Question{
			Select: []domain.Select{
				{Expr: column("status"), Key: "status"},
				{Expr: measure("revenue"), Key: "revenue"},
			},
			From:  domain.Source{Dataset: "orders"},
			Group: []int{1},
		})
		if !strings.Contains(got, "GROUP BY 1") {
			t.Errorf("got %s", got)
		}
	})
}

// --- moments ----------------------------------------------------------------------------------

func TestMoments(t *testing.T) {
	moment := func(name, grain string) domain.Question {
		return over("orders", by(name, grain), "bucket")
	}
	cases := []struct{ name, column, grain, want string }{
		{"second", "created_at", "second", "date_trunc('second', created_at)"},
		{"minute", "created_at", "minute", "date_trunc('minute', created_at)"},
		{"hour", "created_at", "hour", "date_trunc('hour', created_at)"},
		{"day", "created_at", "day", "date_trunc('day', created_at)"},
		{"week", "created_at", "week", "date_trunc('week', created_at)"},
		{"month", "created_at", "month", "date_trunc('month', created_at)"},
		{"quarter", "created_at", "quarter", "date_trunc('quarter', created_at)"},
		{"year", "created_at", "year", "date_trunc('year', created_at)"},
		// A moment written out in text is a slice of the string, and a slice is the column's own
		// expression rather than its name.
		{"text day", "day", "day", "substr(to_char(created_at, 'YYYY-MM-DD'), 1, 10)"},
		{"text month", "day", "month", "substr(to_char(created_at, 'YYYY-MM-DD'), 1, 7)"},
		{"text year", "day", "year", "substr(to_char(created_at, 'YYYY-MM-DD'), 1, 4)"},
		// An instant is a number until it is read as a time, and the unit is the column's.
		{"epoch month", "epoch", "month", "date_trunc('month', to_timestamp((CAST(epoch AS numeric) - mod(mod(CAST(epoch AS numeric), 1000) + 1000, 1000)) / 1000))"},
		{"epoch hour", "epoch", "hour", "date_trunc('hour', to_timestamp((CAST(epoch AS numeric) - mod(mod(CAST(epoch AS numeric), 1000) + 1000, 1000)) / 1000))"},
		// A date and a time of day are moments with part of the calendar already missing.
		{"date month", "born_on", "month", "date_trunc('month', born_on)"},
		{"date quarter", "born_on", "quarter", "date_trunc('quarter', born_on)"},
		{"time hour", "at_time", "hour", "date_trunc('hour', at_time)"},
		{"time second", "at_time", "second", "date_trunc('second', at_time)"},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			got := statement(t, moment(one.column, one.grain))
			if !strings.Contains(got, one.want+" AS bucket") {
				t.Errorf("got %s\nwant it to hold %s", got, one.want)
			}
		})
	}

	t.Run("a grain a string cannot hold", func(t *testing.T) {
		// A week and a quarter are not substrings of anything: `2026-10-22` has no week in it.
		for _, grain := range []string{"week", "quarter", "hour"} {
			expects(t, moment("day", grain), "select[0]",
				`"day" is a text: it is read by day, month, year`)
		}
	})

	t.Run("a date has no hours in it", func(t *testing.T) {
		for _, grain := range []string{"hour", "minute", "second"} {
			expects(t, moment("born_on", grain), "select[0]",
				`"born_on" is a date: it is read by day, week, month, quarter, year`)
		}
	})

	t.Run("a time of day has no days in it", func(t *testing.T) {
		for _, grain := range []string{"day", "week", "month", "quarter", "year"} {
			expects(t, moment("at_time", grain), "select[0]",
				`"at_time" is a time: it is read by second, minute, hour`)
		}
	})

	t.Run("an instant with no unit", func(t *testing.T) {
		expects(t, moment("stamp", "month"), "select[0]",
			`this database cannot read "stamp" by the month`)
	})

	t.Run("a grain nobody declared", func(t *testing.T) {
		expects(t, moment("created_at", "fortnight"), "select[0]", "not by the fortnight")
	})

	t.Run("a grain on something that is not a time", func(t *testing.T) {
		expects(t, moment("status", "day"), "select[0]", `"status" is not a time`)
	})

	t.Run("a grain on a measure", func(t *testing.T) {
		expects(t, moment("revenue", "day"), "select[0]", "is not a column of this dataset")
	})
}
