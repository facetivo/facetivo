package data

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
)

// The tree is where a wrong answer is cheapest to catch: a question that resolves is a statement, and
// a statement can be read. These go from a question to the text, one rule each, and they are grouped
// by the question they answer rather than by the file they touch.

// fixture is the datasets every case asks. `orders` carries one column of every shape the platform
// distinguishes, so a rule stated about a flag has a column that shows it:
//
//	id        shown and compared, not aggregated     (a key)
//	amount    compared and aggregated, not shown     (a quantity)
//	whisper   compared only                        (a value you may filter on and not print)
//	tally     aggregated only                        (a number with no filter)
//	secret    nothing                              (a column the dataset says nothing about)
//	status    shown and compared
//	created_at, day, epoch, stamp: four ways of holding a moment
//	tags, people, profile: a set, a bitmap, a document
func fixture() map[string]*domain.Dataset {
	orders := &domain.Dataset{
		Slug: "orders", Kind: domain.DatasetPhysical, Schema: "public", Table: "orders",
		Columns: []domain.DatasetColumn{
			{Name: "id", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "amount", DataType: datasource.TypeNumber, Filterable: true, Aggregatable: true},
			{Name: "whisper", DataType: datasource.TypeText, Filterable: true},
			{Name: "tally", DataType: datasource.TypeNumber, Aggregatable: true},
			{Name: "secret", DataType: datasource.TypeText},
			{Name: "status", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "created_at", DataType: datasource.TypeDateTime, Temporal: true,
				Dimension: true, Filterable: true, Aggregatable: true},
			{Name: "day", DataType: datasource.TypeText, Temporal: true,
				Expression: "to_char(created_at, 'YYYY-MM-DD')",
				Dimension:  true, Filterable: true,
				Format: []byte(`{"kind":"layout","layout":"2006-01-02"}`)},
			{Name: "epoch", DataType: datasource.TypeNumber, Temporal: true,
				Dimension: true, Filterable: true,
				Format: []byte(`{"kind":"epoch","unit":"ms"}`)},
			{Name: "stamp", DataType: datasource.TypeNumber, Temporal: true,
				Dimension: true, Filterable: true},
			{Name: "born_on", DataType: datasource.TypeDate, Temporal: true,
				Dimension: true, Filterable: true},
			{Name: "at_time", DataType: datasource.TypeTime, Temporal: true,
				Dimension: true, Filterable: true},
			{Name: "tags", DataType: datasource.TypeArray, Dimension: true, Filterable: true},
			{Name: "people", DataType: datasource.TypeBitmap, Dimension: true, Filterable: true},
			{Name: "profile", DataType: datasource.TypeJSON, Dimension: true, Filterable: true},
			{Name: "metrics", DataType: "map<text,number>", Filterable: true, Aggregatable: true},
			{Name: "labels", DataType: "map<text,text>", Filterable: true, Dimension: true, AllowMapKeys: true},
		},
		Measures: []domain.DatasetMeasure{
			{Name: "revenue", Expression: "sum(amount)"},
			{Name: "buyers", Expression: "count_distinct(id)"},
		},
	}
	cohorts := &domain.Dataset{
		Slug: "cohorts", Kind: domain.DatasetPhysical, Schema: "public", Table: "cohorts",
		Columns: []domain.DatasetColumn{
			{Name: "user_id", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "cohort", DataType: datasource.TypeText, Dimension: true, Filterable: true},
		},
	}
	// A virtual dataset, so the FROM clause of a statement is exercised as well as a table's.
	threads := &domain.Dataset{
		Slug: "threads", Kind: domain.DatasetVirtual,
		Statement: "SELECT id, title FROM conversations",
		Columns: []domain.DatasetColumn{
			{Name: "id", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "title", DataType: datasource.TypeText, Dimension: true, Filterable: true},
		},
	}
	return map[string]*domain.Dataset{"orders": orders, "cohorts": cohorts, "threads": threads}
}

// resolve is one question turned into a statement, or into the reasons it was refused.
//
// The datasets are answered from a map rather than a database: resolving a join or a subquery reads a
// second dataset, and a rule about names should not need a connection to be checked.
func resolve(t *testing.T, engine datasource.Engine, q domain.Question) (string, map[string]string) {
	t.Helper()
	return resolveWith(t, engine, fixture(), q)
}

// resolveWith is the same over a given set of datasets, for the cases that need a column of their own.
func resolveWith(t *testing.T, engine datasource.Engine, byslug map[string]*domain.Dataset,
	q domain.Question) (string, map[string]string) {
	t.Helper()
	// Every pair is related unless a test says otherwise: these tests ask about types, flags and
	// SQL, and the relation a join needs has its own tests below.
	return resolveRelated(t, engine, byslug, q, func(string, string) bool { return true })
}

func resolveRelated(t *testing.T, engine datasource.Engine, byslug map[string]*domain.Dataset,
	q domain.Question, related func(a, b string) bool) (string, map[string]string) {
	t.Helper()
	written, ok := dialect.For(engine)
	if !ok {
		t.Fatalf("no dialect for %s", engine)
	}
	found := &DatasetService{}
	found.reach = func(_ context.Context, _ *domain.User, slug string) (*domain.Dataset, error) {
		if one, ok := byslug[slug]; ok {
			return one, nil
		}
		return nil, fmt.Errorf("no dataset named %q", slug)
	}
	found.related = func(_ context.Context, _ *domain.User, a, b string) (bool, error) {
		return related(a, b), nil
	}
	asked, fields := found.resolveQuestion(context.Background(), &domain.User{}, &q, nil, written, 1,
		nil, newScope())
	if len(fields) > 0 {
		return "", fields
	}
	statement, err := dialect.Render(asked, written)
	if err != nil {
		return "", map[string]string{"": err.Error()}
	}
	return statement, nil
}

// statement is the statement a question becomes on Postgres, which is the reference dialect.
//
// Identifier quotes are stripped first: these cases are about the shape of a statement, and quoting
// is one uniform layer over all of it. What a quote has to be is pinned by TestIdentifiersAreQuoted,
// which is the test that would notice a missing pair; comparing every statement twice would only
// make the shapes harder to read.
func statement(t *testing.T, q domain.Question) string {
	t.Helper()
	statement, fields := resolve(t, datasource.PostgreSQL, q)
	if len(fields) > 0 {
		t.Fatalf("refused: %v", fields)
	}
	return unquoted(statement)
}

// unquoted drops the two ways this build says "this is a name".
func unquoted(statement string) string {
	return strings.NewReplacer(`"`, "", "`", "").Replace(statement)
}

// statementOn is the same on one named engine.
func statementOn(t *testing.T, engine datasource.Engine, q domain.Question) string {
	t.Helper()
	statement, fields := resolve(t, engine, q)
	if len(fields) > 0 {
		t.Fatalf("refused on %s: %v", engine, fields)
	}
	return unquoted(statement)
}

// refusal is the reasons a question was not answered, and fails the case if it was answered.
func refusal(t *testing.T, q domain.Question) map[string]string {
	t.Helper()
	statement, fields := resolve(t, datasource.PostgreSQL, q)
	if len(fields) == 0 {
		t.Fatalf("answered, want a refusal: %s", statement)
	}
	return fields
}

// expects is the one-field refusal most cases below are written as: somewhere a question was refused
// for one reason, and the reason names where.
func expects(t *testing.T, q domain.Question, path, fragment string) {
	t.Helper()
	fields := refusal(t, q)
	if message, ok := fields[path]; ok {
		if !strings.Contains(message, fragment) {
			t.Errorf("%s: got %q, want it to mention %q", path, message, fragment)
		}
		return
	}
	t.Errorf("want a refusal at %q mentioning %q, got %v", path, fragment, fields)
}

// --- the shapes a question is built from ------------------------------------------------------

func column(name string) domain.Expr {
	return domain.Expr{Kind: domain.ExprColumn, Name: name}
}

// on is a column of a named source: the name a join makes load-bearing.
func on(source, name string) domain.Expr {
	return domain.Expr{Kind: domain.ExprColumn, Name: name, From: source}
}

// by is a column read at a grain.
func by(name, grain string) domain.Expr {
	return domain.Expr{Kind: domain.ExprColumn, Name: name, Grain: grain}
}

func measure(name string) domain.Expr { return column(name) }

func literal(kind, value string) domain.Expr {
	return domain.Expr{Kind: domain.ExprLiteral, Type: kind, Value: value}
}

func call(fn string, args ...domain.Expr) domain.Expr {
	return domain.Expr{Kind: domain.ExprCall, Fn: fn, Args: args}
}

func binary(op string, left, right domain.Expr) domain.Expr {
	return domain.Expr{Kind: domain.ExprBinary, Op: op, Args: []domain.Expr{left, right}}
}

func unary(op string, args ...domain.Expr) domain.Expr {
	return domain.Expr{Kind: domain.ExprUnary, Op: op, Args: args}
}

func list(values ...domain.Expr) domain.Expr {
	return domain.Expr{Kind: domain.ExprList, Args: values}
}

func exists(query domain.Question) domain.Expr {
	return domain.Expr{Kind: domain.ExprExists, Query: &query}
}

func whens(arms ...domain.When) domain.Expr {
	return domain.Expr{Kind: domain.ExprCase, Whens: arms}
}

// selectOne is the smallest answer: one expression under one key.
func selectOne(expr domain.Expr, key string) []domain.Select {
	return []domain.Select{{Expr: expr, Key: key}}
}

// over is a question with one source and one selection.
func over(dataset string, expr domain.Expr, key string) domain.Question {
	return domain.Question{Select: selectOne(expr, key), From: domain.Source{Dataset: dataset}}
}

// joined is a join onto `cohorts`, named `as` and matched on the key both sides hold. It carries the
// group keys a question is likely to reach for.
func joined(as string) domain.Join {
	return domain.Join{
		As: as,
		Source: domain.Source{Query: &domain.Question{
			Select: []domain.Select{
				{Expr: column("user_id"), Key: "user_id"},
				{Expr: column("cohort"), Key: "cohort"},
			},
			From:  domain.Source{Dataset: "cohorts"},
			Group: []int{1, 2},
		}},
		On: binary(domain.OpEq, column("id"), on(as, "user_id")),
	}
}

// --- what an answer is ------------------------------------------------------------------------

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
		want := "SELECT round(sum(amount), 2) AS revenue FROM public.orders LIMIT 1000"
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
		expects(t, over("nope", column("id"), "id"), "from", `no dataset named "nope"`)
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
		{"epoch month", "epoch", "month", "date_trunc('month', to_timestamp(epoch / 1000))"},
		{"epoch hour", "epoch", "hour", "date_trunc('hour', to_timestamp(epoch / 1000))"},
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

// --- constants --------------------------------------------------------------------------------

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
		got := statement(t, over("orders", call("count_distinct", column("id")), "n"))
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
		if !strings.Contains(got, "round(sum(amount), 0)") {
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
		{"divide", binary(domain.OpDiv, column("amount"), literal(datasource.TypeNumber, "2")), "amount / 2"},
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

	t.Run("a nested question may not be windowed", func(t *testing.T) {
		inner := withWindow(5, 0)
		expects(t, domain.Question{
			Select: selectOne(column("status"), "status"),
			From:   domain.Source{Query: &inner},
		}, "from.query.limit", "read whole")
	})
}

// --- joins ------------------------------------------------------------------------------------

func TestJoins(t *testing.T) {
	// The shape every case below is a variation on: both sides named, the matched name qualified on
	// both, and the joined answer carrying what it is grouped by.
	base := func(join domain.Join) domain.Question {
		return domain.Question{
			Select: []domain.Select{
				{Expr: column("status"), Key: "status"},
				{Expr: on(join.As, "cohort"), Key: "cohort"},
				{Expr: measure("revenue"), Key: "revenue"},
			},
			From:  domain.Source{Dataset: "orders", As: "o"},
			Joins: []domain.Join{join},
			Group: []int{1, 2},
		}
	}

	t.Run("an answer looked up from this one", func(t *testing.T) {
		want := "SELECT o.status AS status, c.cohort AS cohort, sum(amount) AS revenue " +
			"FROM public.orders AS o " +
			"LEFT JOIN (SELECT user_id AS user_id, cohort AS cohort FROM public.cohorts GROUP BY 1, 2) AS c " +
			"ON o.id = c.user_id GROUP BY 1, 2 LIMIT 1000"
		if got := statement(t, base(joined("c"))); got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("an inner join", func(t *testing.T) {
		join := joined("c")
		join.Kind = domain.JoinInner
		if got := statement(t, base(join)); !strings.Contains(got, "INNER JOIN (") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("no kind is a left join", func(t *testing.T) {
		if got := statement(t, base(joined("c"))); !strings.Contains(got, "LEFT JOIN (") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a join with no window on the other side", func(t *testing.T) {
		got := statement(t, base(joined("c")))
		if strings.Contains(got, "LIMIT 1000) AS c") {
			t.Errorf("the joined answer was truncated: %s", got)
		}
	})

	t.Run("no name for the join", func(t *testing.T) {
		join := joined("c")
		join.As = ""
		fields := refusal(t, base(join))
		if !strings.Contains(fields["joins"], "needs an `as`") {
			t.Errorf("got %v", fields)
		}
	})

	t.Run("a join name that is not a name", func(t *testing.T) {
		join := joined("c")
		join.As = "c.d"
		if got := refusal(t, base(join)); !strings.Contains(got["joins"], "is not a name") {
			t.Errorf("got %v", got)
		}
	})

	t.Run("a join named after this question's own source", func(t *testing.T) {
		join := joined("c")
		join.As = "o"
		if got := refusal(t, base(join)); !strings.Contains(got["joins"], "already this question's own source") {
			t.Errorf("got %v", got)
		}
	})

	t.Run("two joins", func(t *testing.T) {
		// A chain, in the order written: the second may name what the first brought in.
		question := base(joined("c"))
		question.Joins = append(question.Joins, joined("d"))
		got := statement(t, question)
		if strings.Count(got, "LEFT JOIN") != 2 {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a join onto a bare dataset", func(t *testing.T) {
		join := joined("c")
		join.Source = domain.Source{Dataset: "cohorts"}
		if got := statement(t, base(join)); !strings.Contains(got, "LEFT JOIN public.cohorts AS c") {
			t.Errorf("bare JOIN did not preserve the original row set: %s", got)
		}
	})

	t.Run("a join onto a row set with no group", func(t *testing.T) {
		join := joined("c")
		join.Source.Query.Group = nil
		if got := statement(t, base(join)); strings.Contains(got, "FROM public.cohorts GROUP BY") {
			t.Errorf("derived JOIN must not be grouped automatically: %s", got)
		}
	})

	t.Run("a join onto an answer that does not carry the matched name", func(t *testing.T) {
		join := joined("c")
		join.On = binary(domain.OpEq, column("id"), on("c", "nope"))
		fields := refusal(t, base(join))
		if !strings.Contains(fields["joins[0].on.args[1]"], `no column or measure named "nope"`) {
			t.Errorf("got %v", fields)
		}
		if !strings.Contains(fields["joins"], "could not be written") {
			t.Errorf("got %v", fields)
		}
	})

	t.Run("a joined question that is itself wrong says where", func(t *testing.T) {
		join := joined("c")
		join.Source.Query.Select = []domain.Select{{Expr: column("nope"), Key: "nope"}}
		join.Source.Query.Group = []int{1}
		if got := refusal(t, base(join)); !strings.Contains(got["joins"], "source.query.select[0]") {
			t.Errorf("got %v", got)
		}
	})

	t.Run("a joined number may be carried", func(t *testing.T) {
		// A pre-aggregated side is the ordinary case: grouped, so one row per value, and what it
		// aggregates is a value like any other.
		join := joined("c")
		join.Source.Query.Select = []domain.Select{
			{Expr: column("cohort"), Key: "cohort"},
			{Expr: call("count"), Key: "n"},
		}
		join.Source.Query.Group = []int{1}
		join.On = binary(domain.OpEq, column("status"), on("c", "cohort"))
		question := base(join)
		question.Select = []domain.Select{
			{Expr: column("status"), Key: "status"},
			{Expr: on("c", "n"), Key: "cohort_size"},
			{Expr: measure("revenue"), Key: "revenue"},
		}
		if got := statement(t, question); !strings.Contains(got, "c.n AS cohort_size") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a joined name may be compared", func(t *testing.T) {
		question := base(joined("c"))
		question.Where = []domain.Expr{
			binary(domain.OpEq, on("c", "cohort"), literal(datasource.TypeText, "vip")),
		}
		if got := statement(t, question); !strings.Contains(got, "WHERE c.cohort = 'vip'") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a joined name carries no grain", func(t *testing.T) {
		// It has no column behind it, so nothing is known about how it holds a moment.
		question := base(joined("c"))
		expression := on("c", "cohort")
		expression.Grain = "month"
		question.Select[1] = domain.Select{Expr: expression, Key: "cohort"}
		if got := refusal(t, question); !strings.Contains(got["select[1]"], "is not a column of this dataset") {
			t.Errorf("got %v", got)
		}
	})

	t.Run("a join where this question did not name its own source", func(t *testing.T) {
		question := base(joined("c"))
		question.From.As = ""
		if got := refusal(t, question); !strings.Contains(got["from.as"], "name its own source") {
			t.Errorf("got %v", got)
		}
	})
}

// --- existence tests --------------------------------------------------------------------------

func TestExists(t *testing.T) {
	inner := over("cohorts", literal(datasource.TypeNumber, "1"), "one")
	for _, name := range []string{"correlated", "unqualified", "invalid_inner"} {
		t.Run(name, func(t *testing.T) {
			query := inner
			query.Where = []domain.Expr{binary(domain.OpEq, column("user_id"), on("o", "id"))}
			if name == "unqualified" {
				query.Where[0].Args[1] = column("id")
			}
			if name == "invalid_inner" {
				query.Select = selectOne(column("nope"), "nope")
			}
			expects(t, domain.Question{From: domain.Source{Dataset: "orders", As: "o"},
				Select: selectOne(column("status"), "status"), Where: []domain.Expr{exists(query)}},
				"where[0]", "subqueries are not supported")
		})
	}
	t.Run("selected_exists_is_refused", func(t *testing.T) {
		expects(t, over("orders", exists(inner), "present"), "select[0]", "subqueries are not supported")
	})
	t.Run("a question nested too deeply", func(t *testing.T) {
		if fields := refusal(t, nested(askMaxDepth+1)); !strings.Contains(fmt.Sprint(fields), "too many others") {
			t.Errorf("got %v", fields)
		}
	})
	t.Run("a question nested to the limit", func(t *testing.T) {
		if got := statement(t, nested(askMaxDepth)); !strings.Contains(got, "FROM (SELECT") {
			t.Errorf("got %s", got)
		}
	})
}

// --- a question that starts from another -------------------------------------------------------

func TestQuestionStartingFromAnother(t *testing.T) {
	t.Run("the answer stands where a table would", func(t *testing.T) {
		got := statement(t, domain.Question{
			From: domain.Source{As: "t", Query: &domain.Question{
				Select: selectOne(column("status"), "status"),
				From:   domain.Source{Dataset: "orders"},
			}},
			Select: selectOne(column("status"), "status"),
		})
		want := "SELECT t.status AS status FROM (SELECT status AS status FROM public.orders) AS t " +
			"LIMIT 1000"
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("unnamed, it is read under the name the dialect falls back to", func(t *testing.T) {
		got := statement(t, domain.Question{
			From: domain.Source{Query: &domain.Question{
				Select: selectOne(column("status"), "status"),
				From:   domain.Source{Dataset: "orders"},
			}},
			Select: selectOne(column("status"), "status"),
		})
		want := "SELECT status AS status FROM (SELECT status AS status FROM public.orders) AS data " +
			"LIMIT 1000"
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("what it did not select is out of reach", func(t *testing.T) {
		expects(t, domain.Question{
			From: domain.Source{As: "t", Query: &domain.Question{
				Select: selectOne(column("status"), "status"),
				From:   domain.Source{Dataset: "orders"},
			}},
			Select: selectOne(column("amount"), "amount"),
		}, "select[0]", "no column or measure named")
	})

	t.Run("a complaint inside it is reported where it was written", func(t *testing.T) {
		expects(t, domain.Question{
			From: domain.Source{As: "t", Query: &domain.Question{
				Select: selectOne(column("nope"), "n"),
				From:   domain.Source{Dataset: "orders"},
			}},
			Select: selectOne(column("n"), "n"),
		}, "from.query.select[0]", "no column or measure named")
	})

	t.Run("counting what it counted", func(t *testing.T) {
		got := statement(t, domain.Question{
			From: domain.Source{As: "t", Query: &domain.Question{
				Select: selectOne(call("count"), "n"),
				From:   domain.Source{Dataset: "orders"},
			}},
			Select: selectOne(call("count"), "n"),
		})
		want := "SELECT count(*) AS n FROM (SELECT count(*) AS n FROM public.orders) AS t LIMIT 1000"
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("every dataset the question names is collected, however deep", func(t *testing.T) {
		q := domain.Question{
			From: domain.Source{Query: &domain.Question{
				From: domain.Source{Query: &domain.Question{From: domain.Source{Dataset: "cohorts"}}},
			}},
			Joins: []domain.Join{{Source: domain.Source{Query: &domain.Question{
				From: domain.Source{Dataset: "orders"},
			}}}},
		}
		got := datasetsOf(&q)
		want := []string{"cohorts", "orders"}
		if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

// nested is a question whose where holds another, `depth` times over. The innermost reads a dataset
// of its own; the rest are about orders.
func nested(depth int) domain.Question {
	inner := domain.Question{
		Select: selectOne(column("user_id"), "user_id"),
		From:   domain.Source{Dataset: "cohorts"},
	}
	for level := 1; level < depth; level++ {
		previous := inner
		inner = domain.Question{
			Select: selectOne(column("user_id"), "user_id"),
			From:   domain.Source{Query: &previous},
		}
	}
	return inner
}

// --- the same question, several engines -------------------------------------------------------

func TestDialects(t *testing.T) {
	// One question holding the four things engines disagree about: a grain, a percentile, a distinct
	// count and a substring. MySQL is absent from the percentile list because it has none, which is a
	// case of its own below.
	question := domain.Question{
		Select: []domain.Select{
			{Expr: by("created_at", "month"), Key: "month"},
			{Expr: call("count_distinct", column("id")), Key: "number_of_buyers"},
			{Expr: call("percentile", column("amount"), literal(datasource.TypeNumber, "0.9")), Key: "p90"},
		},
		From: domain.Source{Dataset: "orders"},
	}
	question.Group = []int{1}
	percentiles := []struct {
		engine datasource.Engine
		want   string
	}{
		{datasource.PostgreSQL, "percentile_cont(0.9) WITHIN GROUP (ORDER BY amount) AS p90"},
		{datasource.StarRocks, "percentile_approx(amount, 0.9) AS p90"},
		{datasource.Doris, "percentile_approx(amount, 0.9) AS p90"},
		{datasource.ClickHouse, "quantileExact(0.9)(amount) AS p90"},
	}
	for _, one := range percentiles {
		t.Run(string(one.engine), func(t *testing.T) {
			if got := statementOn(t, one.engine, question); !strings.Contains(got, one.want) {
				t.Errorf("got %s\nwant it to hold %s", got, one.want)
			}
		})
	}

	t.Run("a database without a percentile says so", func(t *testing.T) {
		_, fields := resolve(t, datasource.MySQL, question)
		if !strings.Contains(fields["select[2]"], "cannot write percentile") {
			t.Errorf("got %v", fields)
		}
	})

	t.Run("a distinct count, per engine", func(t *testing.T) {
		q := over("orders", call("count_distinct", column("id")), "n")
		for engine, want := range map[datasource.Engine]string{
			datasource.PostgreSQL: "count(distinct id)",
			datasource.MySQL:      "count(distinct id)",
			datasource.StarRocks:  "count(distinct id)",
			datasource.ClickHouse: "uniqExact(id)",
		} {
			if got := statementOn(t, engine, q); !strings.Contains(got, want) {
				t.Errorf("%s: got %s, want %s", engine, got, want)
			}
		}
	})

	t.Run("a moment written out in text is sliced the same way everywhere", func(t *testing.T) {
		q := over("orders", by("day", "month"), "month")
		want := "substr(to_char(created_at, 'YYYY-MM-DD'), 1, 7) AS month"
		for _, engine := range []datasource.Engine{
			datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks,
			datasource.Doris, datasource.ClickHouse,
		} {
			if got := statementOn(t, engine, q); !strings.Contains(got, want) {
				t.Errorf("%s: got %s", engine, got)
			}
		}
	})

	t.Run("an instant becomes a time before it is rounded", func(t *testing.T) {
		// The clock is the one step the engines do not share, and it follows the vocabulary each of
		// them already speaks: `to_timestamp` in Postgres, `from_unixtime` in the MySQL family,
		// `toDateTime` in ClickHouse. The rounding above it is `date_trunc` wherever it exists.
		q := over("orders", by("epoch", "month"), "month")
		for engine, want := range map[datasource.Engine]string{
			datasource.PostgreSQL: "date_trunc('month', to_timestamp(epoch / 1000))",
			datasource.MySQL:      "date_format(from_unixtime(epoch / 1000), '%Y-%m-01')",
			datasource.StarRocks:  "date_trunc('month', from_unixtime(epoch / 1000))",
			datasource.Doris:      "date_trunc('month', from_unixtime(epoch / 1000))",
			datasource.ClickHouse: "toStartOfMonth(toDateTime(epoch / 1000))",
		} {
			if got := statementOn(t, engine, q); !strings.Contains(got, want) {
				t.Errorf("%s: got %s\nwant %s", engine, got, want)
			}
		}
	})

	t.Run("a grain an engine cannot write", func(t *testing.T) {
		// MySQL composes each grain out of `date_format`, and a quarter is the one it declines.
		_, fields := resolve(t, datasource.MySQL, over("orders", by("created_at", "quarter"), "q"))
		if !strings.Contains(fields["select[0]"], "cannot read") {
			t.Errorf("got %v", fields)
		}
	})

	t.Run("a substring, spelled two ways", func(t *testing.T) {
		q := over("orders", call("substr", column("status"),
			literal(datasource.TypeNumber, "1"), literal(datasource.TypeNumber, "3")), "s")
		if got := statementOn(t, datasource.PostgreSQL, q); !strings.Contains(got, "substr(status, 1, 3)") {
			t.Errorf("got %s", got)
		}
		if got := statementOn(t, datasource.ClickHouse, q); !strings.Contains(got, "substring(status, 1, 3)") {
			t.Errorf("got %s", got)
		}
	})

	t.Run("membership of a set, by the kind of set it is", func(t *testing.T) {
		// A set that is a column is asked about by a name that says which kind it is: an array has
		// `array_contains`, a bitmap has `bitmap_contains`, and an engine that has neither says so.
		array := over("orders", call("array_contains", column("tags"), literal(datasource.TypeText, "vip")), "vip")
		bitmap := over("orders", call("bitmap_contains", column("people"), literal(datasource.TypeNumber, "1")), "u1")
		cases := []struct {
			engine datasource.Engine
			q      domain.Question
			want   string
		}{
			{datasource.PostgreSQL, array, "'vip' = ANY(tags)"},
			{datasource.StarRocks, array, "array_contains(tags, 'vip')"},
			{datasource.StarRocks, bitmap, "bitmap_contains(people, 1)"},
			{datasource.ClickHouse, bitmap, "bitmapContains(people, 1)"},
			{datasource.ClickHouse, array, "has(tags, 'vip')"},
		}
		for _, one := range cases {
			if got := statementOn(t, one.engine, one.q); !strings.Contains(got, one.want) {
				t.Errorf("%s: got %s\nwant %s", one.engine, got, one.want)
			}
		}
	})

	t.Run("a database without the set at all", func(t *testing.T) {
		// Postgres has no bitmap: a set that is not an array is a table, and a table is `exists`.
		_, fields := resolve(t, datasource.PostgreSQL,
			over("orders", call("bitmap_contains", column("people"), literal(datasource.TypeNumber, "1")), "u1"))
		if !strings.Contains(fields["select[0]"], "cannot write bitmap_contains") {
			t.Errorf("got %v", fields)
		}
		_, fields = resolve(t, datasource.MySQL,
			over("orders", call("array_contains", column("tags"), literal(datasource.TypeText, "vip")), "vip"))
		if !strings.Contains(fields["select[0]"], "cannot write array_contains") {
			t.Errorf("got %v", fields)
		}
	})
}

// --- the closed vocabularies ------------------------------------------------------------------
//
// The platform offers lists — of operators, expression kinds, classifications, grains, join kinds —
// and every one of them is a promise: a form builds its choices from these, so anything on a list
// that cannot be written is a control that always fails. These walk the lists rather than the cases.

func TestEveryOperatorIsWritable(t *testing.T) {
	where := func(expression domain.Expr) map[string]string {
		_, fields := resolve(t, datasource.PostgreSQL, domain.Question{
			Select: selectOne(measure("revenue"), "revenue"),
			From:   domain.Source{Dataset: "orders"},
			Where:  []domain.Expr{expression},
		})
		return fields
	}
	for _, op := range domain.Ops() {
		t.Run(op, func(t *testing.T) {
			// How many sides an operator takes is what decides which shape writes it, so exactly one
			// of the two has to work — never both, never neither.
			left, right := column("status"), column("status")
			switch op {
			case domain.OpAdd, domain.OpSub, domain.OpMul, domain.OpDiv, domain.OpMod:
				left, right = column("amount"), literal(datasource.TypeNumber, "1")
			case domain.OpAnd, domain.OpOr, domain.OpNot:
				left = binary(domain.OpEq, column("status"), literal(datasource.TypeText, "x"))
				right = left
			case domain.OpIn, domain.OpNotIn:
				right = list(literal(datasource.TypeText, "x"))
			}
			pair := binary(op, left, right)
			switch op {
			case domain.OpAdd, domain.OpSub, domain.OpMul, domain.OpDiv, domain.OpMod:
				pair = binary(domain.OpGt, pair, literal(datasource.TypeNumber, "0"))
			}
			two := where(pair)
			one := where(unary(op, left))
			switch {
			case len(two) == 0 && len(one) == 0:
				t.Error("both shapes were accepted")
			case len(two) > 0 && len(one) > 0:
				t.Errorf("neither shape was accepted: %v / %v", two, one)
			}
		})
	}
}

func TestEveryExpressionKindIsKnown(t *testing.T) {
	// A node the resolver does not recognise is refused by kind, which is the one message no kind on
	// the list may get: it would mean the list offers something the tree cannot hold.
	for _, kind := range domain.ExprKinds() {
		t.Run(kind, func(t *testing.T) {
			_, fields := resolve(t, datasource.PostgreSQL, domain.Question{
				Select: selectOne(domain.Expr{Kind: kind}, "x"),
				From:   domain.Source{Dataset: "orders"},
			})
			if len(fields) == 0 {
				return
			}
			reason := fmt.Sprint(fields)
			if strings.Contains(reason, "is not a kind of expression") {
				t.Errorf("%s is listed but not handled: %s", kind, reason)
			}
		})
	}

	t.Run("a kind nobody declared", func(t *testing.T) {
		expects(t, over("orders", domain.Expr{Kind: "closure"}, "x"), "select[0]",
			"is not a kind of expression")
	})
}

func TestEveryTypeIsALiteral(t *testing.T) {
	// Every classification is something a constant may be, or a form offers a type it cannot write.
	values := map[string]string{
		datasource.TypeNumber:  "1",
		datasource.TypeBoolean: "true",
	}
	for _, dataType := range datasource.Types() {
		t.Run(dataType, func(t *testing.T) {
			value, ok := values[dataType]
			if !ok {
				value = "x"
			}
			_, fields := resolve(t, datasource.PostgreSQL, domain.Question{
				Select: selectOne(measure("revenue"), "revenue"),
				From:   domain.Source{Dataset: "orders"},
				Where: []domain.Expr{
					binary(domain.OpEq, column("status"), literal(dataType, value)),
				},
			})
			if reason, refused := fields["where[0].args[1]"]; refused &&
				strings.Contains(reason, "is not a kind of value") {
				t.Errorf("%s is offered as a classification but not as a constant", dataType)
			}
		})
	}
}

func TestEveryGrainIsWritable(t *testing.T) {
	// A grain is a choice a form offers on a time column; the reference dialect has to write all of
	// them, and a dialect that declines one says so rather than guessing.
	for _, grain := range domain.Grains() {
		if _, fields := resolve(t, datasource.PostgreSQL,
			over("orders", by("created_at", grain), "bucket")); len(fields) > 0 {
			t.Errorf("postgres cannot read a datetime by the %s: %v", grain, fields)
		}
	}
	for _, grain := range domain.Grains() {
		if grain == domain.GrainQuarter {
			continue
		}
		if _, fields := resolve(t, datasource.MySQL,
			over("orders", by("created_at", grain), "bucket")); len(fields) > 0 {
			t.Errorf("mysql cannot read a datetime by the %s: %v", grain, fields)
		}
	}
}

func TestEveryJoinKind(t *testing.T) {
	join := joined("c")
	for _, kind := range []string{domain.JoinLeft, domain.JoinInner} {
		join.Kind = kind
		question := domain.Question{
			Select: []domain.Select{
				{Expr: column("status"), Key: "status"},
				{Expr: on("c", "cohort"), Key: "cohort"},
			},
			From:  domain.Source{Dataset: "orders", As: "o"},
			Joins: []domain.Join{join},
			Group: []int{1, 2},
		}
		if got := statement(t, question); !strings.Contains(got, strings.ToUpper(kind)+" JOIN (") {
			t.Errorf("%s: got %s", kind, got)
		}
	}

	t.Run("a kind nobody declared", func(t *testing.T) {
		join := joined("c")
		join.Kind = "outer"
		question := domain.Question{
			Select: selectOne(on("c", "cohort"), "cohort"),
			From:   domain.Source{Dataset: "orders", As: "o"},
			Joins:  []domain.Join{join},
		}
		if got := refusal(t, question); !strings.Contains(got["joins"], "is not a kind of join") {
			t.Errorf("got %v", got)
		}
	})
}

// --- the four flags, exhaustively -------------------------------------------------------------
//
// The flags are the whole of the semantic layer: a column says whether it may be shown, compared or
// aggregated, and nothing else decides anything. What has to hold is that every place a column can be
// read is checked against the flag that clause needs — and that wrapping an expression in another
// one does not get around it. So these walk the combinations rather than the cases: eight flag
// combinations, five clauses, six expression shapes, and the expectation comes from what each flag
// means rather than from the code that checks it.

// capability is one combination of the three flags, and a column that carries it.
type capability struct {
	name                             string
	dimension, filterable, aggregate bool
}

var capabilities = []capability{
	{"nothing", false, false, false},
	{"shown", true, false, false},
	{"compared", false, true, false},
	{"summed", false, false, true},
	{"shown_compared", true, true, false},
	{"shown_summed", true, false, true},
	{"compared_summed", false, true, true},
	{"all_three", true, true, true},
}

// matrix is a dataset with one column per combination, and a temporal one per combination so that a
// grain can be asked of a column whose flags vary too.
func matrix() map[string]*domain.Dataset {
	columns := make([]domain.DatasetColumn, 0, 2*len(capabilities))
	for _, one := range capabilities {
		columns = append(columns, domain.DatasetColumn{
			Name: "c_" + one.name, DataType: datasource.TypeText,
			Dimension: one.dimension, Filterable: one.filterable, Aggregatable: one.aggregate,
		})
	}
	for _, one := range capabilities {
		columns = append(columns, domain.DatasetColumn{
			Name: "n_" + one.name, DataType: datasource.TypeNumber,
			Dimension: one.dimension, Filterable: one.filterable, Aggregatable: one.aggregate,
		})
	}
	for _, one := range capabilities {
		columns = append(columns, domain.DatasetColumn{
			Name: "t_" + one.name, DataType: datasource.TypeDateTime, Temporal: true,
			Dimension: one.dimension, Filterable: one.filterable, Aggregatable: one.aggregate,
		})
	}
	from := &domain.Dataset{
		Slug: "grid", Kind: domain.DatasetPhysical, Schema: "public", Table: "grid",
		Columns: columns,
	}
	// A second dataset to be read from inside an existence test, so a correlated reference is checked
	// by the clause it sits in as well.
	elsewhere := &domain.Dataset{
		Slug: "elsewhere", Kind: domain.DatasetPhysical, Schema: "public", Table: "elsewhere",
		Columns: []domain.DatasetColumn{
			{Name: "user_id", DataType: datasource.TypeText, Dimension: true, Filterable: true},
		},
	}
	return map[string]*domain.Dataset{"grid": from, "elsewhere": elsewhere}
}

// clauseCase is one place a column can be read, the question that reads it there, and the flag that
// place needs. The last of those is the specification: it is written from what the flag means, not
// from what the resolver does.
type clauseCase struct {
	name  string
	build func(expr domain.Expr) domain.Question
	needs func(capability) bool
}

var clauses = []clauseCase{
	{
		name: "select",
		build: func(expr domain.Expr) domain.Question {
			return over("grid", expr, "value")
		},
		needs: func(one capability) bool { return one.dimension },
	},
	{
		name: "group",
		build: func(expr domain.Expr) domain.Question {
			return domain.Question{
				Select: []domain.Select{{Expr: expr, Key: "value"}, {Expr: call("count"), Key: "n"}},
				From:   domain.Source{Dataset: "grid"},
				Group:  []int{1},
			}
		},
		needs: func(one capability) bool { return one.dimension },
	},
	{
		name: "order",
		build: func(expr domain.Expr) domain.Question {
			return domain.Question{
				Select: selectOne(literal(datasource.TypeNumber, "1"), "one"),
				From:   domain.Source{Dataset: "grid"},
				Order:  []domain.Sort{{Expr: expr}},
			}
		},
		needs: func(one capability) bool { return one.dimension },
	},
	{
		name: "where",
		build: func(expr domain.Expr) domain.Question {
			return domain.Question{
				Select: selectOne(call("count"), "n"),
				From:   domain.Source{Dataset: "grid"},
				Where:  []domain.Expr{binary(domain.OpEq, expr, literal(datasource.TypeText, "x"))},
			}
		},
		needs: func(one capability) bool { return one.filterable },
	},
	{
		name: "having",
		build: func(expr domain.Expr) domain.Question {
			return domain.Question{
				Select: []domain.Select{{Expr: expr, Key: "value"}, {Expr: call("count"), Key: "n"}},
				Group:  []int{1},
				From:   domain.Source{Dataset: "grid"},
				Having: []domain.Expr{binary(domain.OpEq, expr, literal(datasource.TypeText, "x"))},
			}
		},
		needs: func(one capability) bool { return one.dimension },
	},
	// ON is not here: what a column may be compared with is the pair's business, not the column's.
}

// wrappers are the shapes an expression can take. A column is read somewhere inside each of them,
// and none of them may change whether that reading is allowed.
var wrappers = []struct {
	name string
	make func(domain.Expr) domain.Expr
}{
	{"bare", func(one domain.Expr) domain.Expr { return one }},
	{
		"in a function",
		func(one domain.Expr) domain.Expr {
			return call("coalesce", one, literal(datasource.TypeText, "x"))
		},
	},
	{
		"in a case",
		func(one domain.Expr) domain.Expr {
			otherwise := literal(datasource.TypeText, "y")
			expression := whens(domain.When{
				Cond: binary(domain.OpEq, one, literal(datasource.TypeText, "x")),
				Then: one,
			})
			expression.Else = &otherwise
			return expression
		},
	},
	{
		"compared",
		func(one domain.Expr) domain.Expr {
			return binary(domain.OpEq, one, literal(datasource.TypeText, "x"))
		},
	},
	{
		"negated",
		func(one domain.Expr) domain.Expr {
			return unary(domain.OpNot, binary(domain.OpEq, one, literal(datasource.TypeText, "x")))
		},
	},
	{
		"in a conjunction",
		func(one domain.Expr) domain.Expr {
			return binary(domain.OpAnd,
				binary(domain.OpEq, one, literal(datasource.TypeText, "x")),
				binary(domain.OpEq, one, literal(datasource.TypeText, "y")))
		},
	},
}

func TestFlagMatrix(t *testing.T) {
	for _, one := range capabilities {
		for _, where := range clauses {
			for _, shape := range wrappers {
				name := one.name + "/" + where.name + "/" + shape.name
				t.Run(name, func(t *testing.T) {
					question := where.build(shape.make(column("c_" + one.name)))
					_, fields := resolveWith(t, datasource.PostgreSQL, matrix(), question)
					answered := len(fields) == 0
					if want := where.needs(one); answered != want {
						t.Errorf("answered = %v, want %v (flags: shown=%v compared=%v summed=%v); %v",
							answered, want, one.dimension, one.filterable, one.aggregate, fields)
					}
				})
			}
		}
	}
}

func TestFlagMatrixUnderAFold(t *testing.T) {
	// Under an aggregate the question is a different one: not "may this be shown" but "may this be
	// aggregated". Counting is the exception that proves it — counting looks at whether there is a
	// value, so any column will do.
	folds := []struct {
		name  string
		build func(domain.Expr) domain.Expr
		needs func(capability) bool
	}{
		{"sum", func(one domain.Expr) domain.Expr { return call("sum", one) },
			func(one capability) bool { return one.aggregate }},
		{"avg", func(one domain.Expr) domain.Expr { return call("avg", one) },
			func(one capability) bool { return one.aggregate }},
		{"percentile", func(one domain.Expr) domain.Expr {
			return call("percentile", one, literal(datasource.TypeNumber, "0.9"))
		}, func(one capability) bool { return one.aggregate }},
		{"count", func(one domain.Expr) domain.Expr { return call("count", one) },
			func(capability) bool { return true }},
		{"count_distinct", func(one domain.Expr) domain.Expr { return call("count_distinct", one) },
			func(capability) bool { return true }},
	}
	for _, one := range capabilities {
		for _, fold := range folds {
			t.Run(one.name+"/"+fold.name, func(t *testing.T) {
				_, fields := resolveWith(t, datasource.PostgreSQL, matrix(),
					over("grid", fold.build(column("n_"+one.name)), "value"))
				answered := len(fields) == 0
				if want := fold.needs(one); answered != want {
					t.Errorf("answered = %v, want %v (summed=%v); %v",
						answered, want, one.aggregate, fields)
				}
			})
		}
	}

	t.Run("a fold is not a condition, so where refuses it whatever the flags say", func(t *testing.T) {
		for _, one := range capabilities {
			question := domain.Question{
				Select: selectOne(call("count"), "n"),
				From:   domain.Source{Dataset: "grid"},
				Where: []domain.Expr{
					binary(domain.OpGt, call("sum", column("n_"+one.name)), literal(datasource.TypeNumber, "1")),
				},
			}
			if _, fields := resolveWith(t, datasource.PostgreSQL, matrix(), question); len(fields) == 0 {
				t.Errorf("%s: a sum in where was accepted", one.name)
			}
		}
	})
}

func TestFlagMatrixWithAGrain(t *testing.T) {
	// A grain is a way of reading a moment, not a way around the flags: the rounded expression is
	// still being shown or compared, and is held to the same rule.
	for _, one := range capabilities {
		for _, where := range clauses {
			if where.name == "join on" {
				// The temporal column is on this side, so it is compared rather than matched on.
				continue
			}
			t.Run(one.name+"/"+where.name, func(t *testing.T) {
				question := where.build(by("t_"+one.name, "month"))
				_, fields := resolveWith(t, datasource.PostgreSQL, matrix(), question)
				answered := len(fields) == 0
				if want := where.needs(one); answered != want {
					t.Errorf("answered = %v, want %v; %v", answered, want, fields)
				}
			})
		}
	}
}

func TestFlagMatrixFromAnEnclosingQuestion(t *testing.T) {
	// Correlated EXISTS is unsupported; use nested FROM/JOIN to test source permissions.
	for _, one := range capabilities {
		for _, route := range []string{"from", "join"} {
			for _, use := range []string{"transport", "select", "where"} {
				t.Run(one.name+"/"+route+"/"+use, func(t *testing.T) {
					inner := over("grid", column("c_"+one.name), "carry")
					question := domain.Question{From: domain.Source{Query: &inner, As: "g"}, Select: selectOne(call("count"), "n")}
					if route == "join" {
						question.From = domain.Source{Dataset: "elsewhere", As: "e"}
						question.Joins = []domain.Join{{Source: domain.Source{Query: &inner}, As: "g", Kind: domain.JoinCross}}
					}
					want := true
					if use == "select" {
						question.Select = selectOne(on("g", "carry"), "value")
						want = one.dimension
					}
					if use == "where" {
						question.Where = []domain.Expr{binary(domain.OpEq, on("g", "carry"), literal(datasource.TypeText, "x"))}
						want = one.filterable
					}
					_, fields := resolveWith(t, datasource.PostgreSQL, matrix(), question)
					if (len(fields) == 0) != want {
						t.Errorf("allowed=%v, want %v: %v", len(fields) == 0, want, fields)
					}
				})
			}
		}
	}
}

func TestFlagMatrixMeasured(t *testing.T) {
	// A measure is an expression the dataset declares, so it is trusted as written — but the flags
	// still say what a *question* may do with the columns underneath it, and a column the dataset
	// says nothing may be done with may not be handed to a fold by a question author either.
	for _, one := range capabilities {
		t.Run(one.name, func(t *testing.T) {
			// `sum(c)` is a fold over the column: the question is asking to aggregate it.
			if _, fields := resolveWith(t, datasource.PostgreSQL, matrix(),
				over("grid", call("sum", column("n_"+one.name)), "value")); (len(fields) == 0) != one.aggregate {
				t.Errorf("sum: answered = %v, want %v; %v", len(fields) == 0, one.aggregate, fields)
			}
		})
	}
}

// TestADerivedValueIsADeclaredColumn pins the answer to "may a question bucket a quantity?": not with a
// `case` over the column, because the dataset says that column may be compared and not shown. A
// derived value becomes showable by being declared — one computed column, and then the question can
// select it, filter it and sort by it like any other label.
func TestADerivedValueIsADeclaredColumn(t *testing.T) {
	orders := &domain.Dataset{
		Slug: "orders", Kind: domain.DatasetPhysical, Schema: "public", Table: "orders",
		Columns: []domain.DatasetColumn{
			{Name: "amount", DataType: datasource.TypeNumber, Filterable: true, Aggregatable: true},
			{
				Name: "size", DataType: datasource.TypeText,
				Expression: "CASE WHEN amount > 5 THEN 'big' ELSE 'small' END",
				Dimension:  true, Filterable: true,
			},
		},
	}
	datasets := map[string]*domain.Dataset{"orders": orders}

	bucketed := func() domain.Expr {
		otherwise := literal(datasource.TypeText, "small")
		expression := whens(domain.When{
			Cond: binary(domain.OpGt, column("amount"), literal(datasource.TypeNumber, "5")),
			Then: literal(datasource.TypeText, "big"),
		})
		expression.Else = &otherwise
		return expression
	}

	t.Run("a case over a quantity is refused", func(t *testing.T) {
		_, fields := resolveWith(t, datasource.PostgreSQL, datasets,
			over("orders", bucketed(), "size"))
		if !strings.Contains(fields["select[0]"], "not a dimension") {
			t.Errorf("got %v", fields)
		}
	})

	t.Run("the declared column is the same shape", func(t *testing.T) {
		statement, fields := resolveWith(t, datasource.PostgreSQL, datasets,
			over("orders", column("size"), "size"))
		if len(fields) > 0 {
			t.Fatalf("refused: %v", fields)
		}
		statement = unquoted(statement)
		if !strings.Contains(statement, "CASE WHEN amount > 5 THEN 'big' ELSE 'small' END AS size") {
			t.Errorf("got %s", statement)
		}
	})

	t.Run("and it can be narrowed and sorted like any label", func(t *testing.T) {
		statement, fields := resolveWith(t, datasource.PostgreSQL, datasets, domain.Question{
			Select: []domain.Select{
				{Expr: column("size"), Key: "size"},
				{Expr: call("count"), Key: "n"},
			},
			From:  domain.Source{Dataset: "orders"},
			Group: []int{1},
			Where: []domain.Expr{binary(domain.OpEq, column("size"), literal(datasource.TypeText, "big"))},
			Order: []domain.Sort{{Expr: column("size")}},
		})
		if len(fields) > 0 {
			t.Fatalf("refused: %v", fields)
		}
		statement = unquoted(statement)
		if !strings.Contains(statement, "GROUP BY 1") ||
			!strings.Contains(statement, "WHERE (CASE WHEN amount > 5 THEN 'big' ELSE 'small' END) = 'big'") {
			t.Errorf("got %s", statement)
		}
	})
}

// --- the flags a type decides ----------------------------------------------------------------
//
// A form sends an opinion about a column; two kinds of type overrule it. These are the rules that
// make a saved dataset readable rather than merely storable — and the one that a bitmap keeps,
// because a set that may not be asked whether it holds a value is a set nobody can query.

func TestFlagsThatFollow(t *testing.T) {
	all := domain.DatasetColumn{
		DataType: "datetime", Temporal: true, Dimension: true, Filterable: true, Aggregatable: true,
	}
	if got := flagsThatFollow(all); !got.Dimension || !got.Filterable || !got.Aggregatable {
		t.Errorf("a time = %+v, want all three", got)
	}

	t.Run("a time overrules what the form said", func(t *testing.T) {
		sent := domain.DatasetColumn{DataType: "datetime", Temporal: true}
		got := flagsThatFollow(sent)
		if !got.Filterable || !got.Dimension || !got.Aggregatable {
			t.Errorf("got %+v, want a time to carry the other three", got)
		}
	})

	// A set is not a value: it may be compared (membership is the question it answers) and its size
	// is the statistic it declares. It is never a dimension, and never a time.
	t.Run("a bitmap may be compared and counted, and nothing else", func(t *testing.T) {
		sent := domain.DatasetColumn{
			DataType: "bitmap", Temporal: false, Dimension: true, Filterable: true,
			Aggregatable: true, Format: []byte(`{"kind":"layout"}`),
		}
		got := flagsThatFollow(sent)
		if got.Dimension || got.Temporal {
			t.Errorf("got %+v, want no value and no time", got)
		}
		if !got.Aggregatable {
			t.Error("a set declared countable kept no count")
		}
		if !got.Filterable {
			t.Error("a bitmap that may not be compared is a set nobody can ask about")
		}
		if string(got.Format) != "{}" {
			t.Errorf("format = %s, want it cleared", got.Format)
		}
	})

	t.Run("an HLL and a percentile are neither", func(t *testing.T) {
		for _, one := range []string{"hll", "percentile"} {
			got := flagsThatFollow(domain.DatasetColumn{
				DataType: one, Temporal: true, Dimension: true, Filterable: true, Aggregatable: true,
			})
			if got.Dimension || got.Filterable || got.Aggregatable || got.Temporal {
				t.Errorf("%s = %+v, want every flag off", one, got)
			}
		}
	})

	// Showing a column reveals every value in it, which is more than any predicate on it: so a
	// dimension brings comparison with it. Whether it may be joined is not this column's to say.
	t.Run("a dimension brings comparison", func(t *testing.T) {
		got := flagsThatFollow(domain.DatasetColumn{DataType: "text", Dimension: true})
		if !got.Dimension || !got.Filterable {
			t.Errorf("got %+v, want a shown column to be comparable", got)
		}
		if got.Aggregatable || got.Temporal {
			t.Errorf("got %+v, want no fold and no time", got)
		}
	})

	// A number that may be summed is not therefore a value that may be shown or grouped.
	t.Run("a value keeps what the form said", func(t *testing.T) {
		got := flagsThatFollow(domain.DatasetColumn{DataType: "number", Filterable: true, Aggregatable: true})
		if !got.Filterable || !got.Aggregatable || got.Dimension || got.Temporal {
			t.Errorf("got %+v, want the form's own answer", got)
		}
	})
}

// --- names that are words ---------------------------------------------------------------------

// TestIdentifiersAreQuoted is a bug a real engine found: a measure called `groups` is a keyword in
// StarRocks, and a statement that writes it bare is a statement that does not run — the dataset is
// saved, described, and then refuses every question that names it. So every identifier the platform
// writes is quoted, and this is the test that notices when one is not: it exercises each place a
// name can appear, on both of the two quoting styles.
func TestIdentifiersAreQuoted(t *testing.T) {
	// `groups` is reserved in StarRocks; nothing about it is special to this platform, which is the
	// point — a name is a name.
	reserved := func(name string) domain.DatasetColumn {
		return domain.DatasetColumn{Name: name, DataType: "text", Dimension: true, Filterable: true}
	}
	datasets := map[string]*domain.Dataset{
		"grid": {
			Slug: "grid", Kind: domain.DatasetPhysical, Schema: "public", Table: "orders",
			Columns: []domain.DatasetColumn{reserved("groups"), reserved("id")},
		},
		"elsewhere": {
			Slug: "elsewhere", Kind: domain.DatasetPhysical, Schema: "public", Table: "cohorts",
			Columns: []domain.DatasetColumn{reserved("groups")},
		},
	}

	question := domain.Question{
		Select: []domain.Select{
			{Expr: column("groups"), Key: "groups"},
			{Expr: on("c", "groups"), Key: "joined"},
		},
		From: domain.Source{Dataset: "grid", As: "o"},
		Joins: []domain.Join{{
			As: "c",
			Source: domain.Source{Query: &domain.Question{
				Select: selectOne(column("groups"), "groups"),
				From:   domain.Source{Dataset: "elsewhere"},
				Group:  []int{1},
			}},
			On: binary(domain.OpEq, on("o", "groups"), on("c", "groups")),
		}},
		Where: []domain.Expr{binary(domain.OpEq, on("o", "groups"), literal(datasource.TypeText, "x"))},
		Group: []int{1, 2},
		Order: []domain.Sort{{Expr: column("groups")}},
	}

	// The same name with no source alias: one table is the ordinary shape, and a column written bare
	// is a column a keyword can collide with.
	single := domain.Question{
		Select: []domain.Select{{Expr: column("groups"), Key: "groups"}},
		From:   domain.Source{Dataset: "grid"},
		Order:  []domain.Sort{{Expr: column("groups")}},
	}

	// Both spellings, and each engine's own: what a quote is belongs to the dialect, which is why the
	// expectation is written as the pair rather than as one statement with two substitutions.
	styles := []struct {
		engine datasource.Engine
		wrap   func(string) string
	}{
		{datasource.PostgreSQL, func(name string) string { return `"` + name + `"` }},
		{datasource.ClickHouse, func(name string) string { return `"` + name + `"` }},
		{datasource.StarRocks, func(name string) string { return "`" + name + "`" }},
		{datasource.MySQL, func(name string) string { return "`" + name + "`" }},
	}
	for _, style := range styles {
		t.Run(string(style.engine), func(t *testing.T) {
			statement, fields := resolveWith(t, style.engine, datasets, question)
			if len(fields) > 0 {
				t.Fatalf("refused: %v", fields)
			}
			q := style.wrap
			wanted := map[string]string{
				"the table and its schema": q("public") + "." + q("orders"),
				"this question's source":   "AS " + q("o"),
				"the joined answer":        "AS " + q("c"),
				"a column of this source":  q("o") + "." + q("groups"),
				"a column of the join":     q("c") + "." + q("groups"),
				"the select alias":         "AS " + q("groups"),
				"the joined alias":         "AS " + q("joined"),
				"the join condition":       q("o") + "." + q("groups") + " = " + q("c") + "." + q("groups"),
				"an order by a selection":  "ORDER BY " + q("groups"),
			}
			for what, want := range wanted {
				if !strings.Contains(statement, want) {
					t.Errorf("%s is not quoted: no %q in\n  %s", what, want, statement)
				}
			}

			alone, fields := resolveWith(t, style.engine, datasets, single)
			if len(fields) > 0 {
				t.Fatalf("refused: %v", fields)
			}
			if want := q("groups") + " AS " + q("groups"); !strings.Contains(alone, want) {
				t.Errorf("a column of a source with no name is not quoted: no %q in\n  %s", want, alone)
			}
			if want := "FROM " + q("public") + "." + q("orders"); !strings.Contains(alone, want) {
				t.Errorf("the table alone is not quoted: no %q in\n  %s", want, alone)
			}
		})
	}
}

// A map is opaque: only a lookup by key or the number of entries may reach a result. The lookup's
// key literal is written in the normalised key kind, and its result carries the value kind, so a
// numeric map may be summed while a text map may be shown.
func TestMapLookupAndSize(t *testing.T) {
	lookup := call("element_at", column("metrics"), literal(datasource.TypeText, "impressions"))
	if got := statementOn(t, datasource.StarRocks,
		over("orders", call("sum", lookup), "v")); !strings.Contains(got, "sum(element_at(metrics, 'impressions'))") {
		t.Errorf("numeric lookup = %s, want the sum of element_at", got)
	}
	if got := statementOn(t, datasource.Doris,
		over("orders", call("map_size", column("metrics")), "n")); !strings.Contains(got, "map_size(metrics)") {
		t.Errorf("map size = %s, want map_size(metrics)", got)
	}
	if got := statementOn(t, datasource.StarRocks,
		over("orders", call("element_at", column("labels"), literal(datasource.TypeText, "name")), "v")); !strings.Contains(got, "element_at(labels, 'name')") {
		t.Errorf("text lookup = %s, want element_at(labels, 'name')", got)
	}

	// The whole map is never an answer, and a key written in the wrong kind is not a lookup.
	fields := refusal(t, over("orders", column("metrics"), "v"))
	if !strings.Contains(strings.Join(mapValues(fields), " "), "opaque") {
		t.Errorf("showing a whole map was refused for another reason: %v", fields)
	}
	for _, question := range []domain.Question{
		over("orders", call("element_at", column("metrics"), literal(datasource.TypeNumber, "1")), "v"),
		over("orders", call("element_at", column("amount"), literal(datasource.TypeText, "x")), "v"),
		over("orders", call("map_size", column("amount")), "n"),
	} {
		if fields := refusal(t, question); !strings.Contains(strings.Join(mapValues(fields), " "), "incompatible") {
			t.Errorf("want an incompatible-argument refusal, got %v", fields)
		}
	}
	// Postgres has no MAP: the question must say so rather than emit a function it cannot run.
	if fields := refusal(t, over("orders", call("map_size", column("metrics")), "n")); !strings.Contains(strings.Join(mapValues(fields), " "), "cannot write") {
		t.Errorf("a map on Postgres was refused for another reason: %v", fields)
	}
}

func mapValues(fields map[string]string) []string {
	out := make([]string, 0, len(fields))
	for _, one := range fields {
		out = append(out, one)
	}
	return out
}

// Listing a map's keys is its own permission: the column must say so, and a lookup by value does not
// imply it. The names are what was authorized, so no other flag is consulted.
func TestMapKeysAreTheirOwnPermission(t *testing.T) {
	if got := statementOn(t, datasource.StarRocks,
		over("orders", call("map_keys", column("labels")), "k")); !strings.Contains(got, "map_keys(labels)") {
		t.Errorf("map_keys = %s, want map_keys(labels)", got)
	}
	if got := statementOn(t, datasource.Doris,
		over("orders", call("map_keys", column("labels")), "k")); !strings.Contains(got, "map_keys(labels)") {
		t.Errorf("map_keys on Doris = %s", got)
	}

	// metrics is a map too, but nobody said its keys may be listed.
	if fields := refusal(t, over("orders", call("map_keys", column("metrics")), "k")); !strings.Contains(
		strings.Join(mapValues(fields), " "), "does not allow its keys") {
		t.Errorf("want a keys refusal, got %v", fields)
	}
	// A non-map has no keys, and Postgres cannot write the function at all.
	if fields := refusal(t, over("orders", call("map_keys", column("amount")), "k")); !strings.Contains(
		strings.Join(mapValues(fields), " "), "incompatible") {
		t.Errorf("want an incompatible-argument refusal, got %v", fields)
	}
	if fields := refusal(t, over("orders", call("map_keys", column("labels")), "k")); !strings.Contains(
		strings.Join(mapValues(fields), " "), "cannot write") {
		t.Errorf("want a cannot-write refusal on Postgres, got %v", fields)
	}
}

// Sampling and bucketing need a remainder and a direction, not a rounding that depends on the
// boundary: `mod` is the same question as `%`, and `trunc` cuts toward zero where `round` decides.
func TestRemainderAndTruncation(t *testing.T) {
	sampled := over("orders", column("status"), "status")
	sampled.Where = []domain.Expr{binary(domain.OpEq, binary(domain.OpMod, column("amount"), literal(datasource.TypeNumber, "100")), literal(datasource.TypeNumber, "0"))}
	if got := statementOn(t, datasource.StarRocks, sampled); !strings.Contains(got, "amount % 100 = 0") {
		t.Errorf("sampling = %s, want amount %% 100 = 0", got)
	}

	truncated := over("orders", column("status"), "status")
	truncated.Where = []domain.Expr{binary(domain.OpEq, call("trunc", column("amount")), literal(datasource.TypeNumber, "0"))}
	if got := statementOn(t, datasource.StarRocks, truncated); !strings.Contains(got, "truncate(amount, 0) = 0") {
		t.Errorf("trunc on StarRocks = %s, want truncate(amount, 0)", got)
	}
	if got := statementOn(t, datasource.PostgreSQL, truncated); !strings.Contains(got, "trunc(amount) = 0") {
		t.Errorf("trunc on PostgreSQL = %s, want trunc(amount)", got)
	}

	bucketed := over("orders", column("status"), "status")
	bucketed.Where = []domain.Expr{binary(domain.OpGte, call("floor", column("amount")), literal(datasource.TypeNumber, "0"))}
	if got := statementOn(t, datasource.PostgreSQL, bucketed); !strings.Contains(got, "floor(amount) >= 0") {
		t.Errorf("floor = %s, want floor(amount) >= 0", got)
	}

	// A remainder takes two numbers; a floor takes one, and one that is a number.
	expects(t, over("orders", binary(domain.OpMod, column("status"), literal(datasource.TypeNumber, "2")), "m"), "select[0]", "arithmetic requires two numbers")
	expects(t, over("orders", call("floor", column("amount"), literal(datasource.TypeNumber, "1")), "f"), "select[0]", "takes 1 argument")
	expects(t, over("orders", call("floor", column("status")), "f"), "select[0]", "incompatible")
	// There is no mod function: a remainder is the operator, and a function form is refused by name.
	expects(t, over("orders", call("mod", column("amount"), literal(datasource.TypeNumber, "2")), "m"),
		"select[0]", "is not a function this build knows")
}

// A cohort join asks two sets whether they share anybody. Before this the only question a condition
// could put to a bitmap was membership of one value, so a cohort could be tested against a person but
// never against another cohort.
func TestASetJoinTestsTwoCohortsAgainstEachOther(t *testing.T) {
	sets := map[string]*domain.Dataset{
		"orders": {
			Slug: "orders", Kind: domain.DatasetPhysical, Schema: "public", Table: "orders",
			Columns: []domain.DatasetColumn{
				{Name: "uid", DataType: datasource.TypeNumber, Dimension: true, Filterable: true},
			},
		},
		"cohorts": {
			Slug: "cohorts", Kind: domain.DatasetPhysical, Schema: "public", Table: "cohorts",
			Columns: []domain.DatasetColumn{
				{Name: "bits", DataType: datasource.TypeBitmap, Filterable: true, Aggregatable: true},
			},
		},
		"segments": {
			Slug: "segments", Kind: domain.DatasetPhysical, Schema: "public", Table: "segments",
			Columns: []domain.DatasetColumn{
				{Name: "bits", DataType: datasource.TypeBitmap, Filterable: true, Aggregatable: true},
			},
		},
	}
	question := domain.Question{
		From:   domain.Source{Dataset: "cohorts", As: "c"},
		Select: selectOne(call("bitmap_count", column("bits")), "n"),
		Joins: []domain.Join{{
			As: "s", Source: domain.Source{Dataset: "segments"},
			On: call("bitmap_intersects", on("c", "bits"), on("s", "bits")),
		}},
	}
	sql, fields := resolveWith(t, datasource.StarRocks, sets, question)
	if len(fields) != 0 {
		t.Fatalf("a cohort join was refused: %v", fields)
	}
	if !strings.Contains(sql, "bitmap_count(bitmap_and(`c`.`bits`, `s`.`bits`)) > 0") {
		t.Errorf("join condition = %s", sql)
	}
	if !strings.Contains(sql, "bitmap_count(`c`.`bits`)") {
		t.Errorf("the size of the set is missing: %s", sql)
	}
}

// How many people two cohorts share: the size of an intersection belongs in the answer, and it is
// read off both sides by name because a measure speaks for one dataset and a join has two. Counting
// the intersection asks for no declaration: the number of people is not a value of any of them.
func TestTheSizeOfAnIntersectionIsAnAnswer(t *testing.T) {
	sets := map[string]*domain.Dataset{
		"age": {
			Slug: "age", Kind: domain.DatasetPhysical, Schema: "public", Table: "age", ID: "age-id",
			Columns: []domain.DatasetColumn{
				{Name: "user_bitmap", DataType: datasource.TypeBitmap},
			},
		},
		"gender": {
			Slug: "gender", Kind: domain.DatasetPhysical, Schema: "public", Table: "gender", ID: "gender-id",
			Columns: []domain.DatasetColumn{
				{Name: "user_bitmap", DataType: datasource.TypeBitmap},
			},
		},
	}
	question := domain.Question{
		From: domain.Source{Dataset: "age", As: "a"},
		Select: selectOne(call("bitmap_count",
			call("bitmap_and", on("a", "user_bitmap"), on("b", "user_bitmap"))), "people"),
		Joins: []domain.Join{{
			As: "b", Source: domain.Source{Dataset: "gender"},
			On: call("bitmap_intersects", on("a", "user_bitmap"), on("b", "user_bitmap")),
		}},
	}
	sql, fields := resolveRelated(t, datasource.StarRocks, sets, question, func(a, b string) bool { return true })
	if len(fields) != 0 {
		t.Fatalf("the size of an intersection was refused: %v", fields)
	}
	if !strings.Contains(sql, "bitmap_count(bitmap_and(`a`.`user_bitmap`, `b`.`user_bitmap`))") {
		t.Errorf("sql = %s", sql)
	}

	// The same join written as a count compared with zero: a countable set is a comparable one, so
	// this is the same condition spelled the long way, and it is allowed.
	counted := question
	counted.Joins = []domain.Join{{
		As: "b", Source: domain.Source{Dataset: "gender"},
		On: binary(domain.OpGt,
			call("bitmap_intersect_count", on("a", "user_bitmap"), on("b", "user_bitmap")),
			literal(datasource.TypeNumber, "0")),
	}}
	if _, fields := resolveRelated(t, datasource.StarRocks, sets, counted, func(a, b string) bool { return true }); len(fields) != 0 {
		t.Fatalf("a counted intersection was refused as a condition: %v", fields)
	}
}

// The intersection has a size as well as a truth value, and a set that declares itself countable may
// be asked for it.
func TestASetCountsItsOwnSize(t *testing.T) {
	sets := map[string]*domain.Dataset{
		"cohorts": {
			Slug: "cohorts", Kind: domain.DatasetPhysical, Schema: "public", Table: "cohorts",
			Columns: []domain.DatasetColumn{
				{Name: "bits", DataType: datasource.TypeBitmap, Filterable: true, Aggregatable: true},
			},
		},
	}
	question := func(expression domain.Expr) domain.Question {
		return domain.Question{
			From:   domain.Source{Dataset: "cohorts"},
			Select: selectOne(expression, "n"),
		}
	}
	if sql, fields := resolveWith(t, datasource.StarRocks, sets, question(call("bitmap_count", column("bits")))); len(fields) != 0 {
		t.Fatalf("a countable set refused its own size: %v", fields)
	} else if !strings.Contains(sql, "bitmap_count(`bits`)") {
		t.Errorf("sql = %s", sql)
	}
	// The size of an intersection of a set with itself is still a size.
	if _, fields := resolveWith(t, datasource.StarRocks, sets,
		question(call("bitmap_intersect_count", column("bits"), column("bits")))); len(fields) != 0 {
		t.Fatalf("an intersection count was refused: %v", fields)
	}
	// A sum over a set is not a statistic it has.
	if _, fields := resolveWith(t, datasource.StarRocks, sets, question(call("sum", column("bits")))); len(fields) == 0 {
		t.Error("sum over a bitmap was allowed")
	}
}

// A join is allowed because two datasets were declared related, not because both sides carry a
// column that happens to be joinable. Two independently ticked boxes are not an agreement.
func TestAJoinNeedsADecisionAboutThePair(t *testing.T) {
	sets := map[string]*domain.Dataset{
		"orders": {
			Slug: "orders", Kind: domain.DatasetPhysical, Schema: "public", Table: "orders", ID: "orders-id",
			Columns: []domain.DatasetColumn{
				{Name: "uid", DataType: datasource.TypeNumber, Dimension: true, Filterable: true},
			},
		},
		"cohorts": {
			Slug: "cohorts", Kind: domain.DatasetPhysical, Schema: "public", Table: "cohorts", ID: "cohorts-id",
			Columns: []domain.DatasetColumn{
				{Name: "uid", DataType: datasource.TypeNumber, Dimension: true, Filterable: true},
			},
		},
	}
	question := domain.Question{
		From:   domain.Source{Dataset: "orders", As: "o"},
		Select: selectOne(call("count"), "n"),
		Joins: []domain.Join{{
			As: "c", Source: domain.Source{Dataset: "cohorts"},
			On: binary(domain.OpEq, on("o", "uid"), on("c", "uid")),
		}},
	}
	// Declared in the opposite order to the one the question reads them in: the decision is stored
	// once for the pair, so the side that names it first cannot matter.
	if _, fields := resolveRelated(t, datasource.PostgreSQL, sets, question, func(a, b string) bool {
		return (a == "cohorts-id" && b == "orders-id") || (a == "orders-id" && b == "cohorts-id")
	}); len(fields) != 0 {
		t.Fatalf("a related pair was refused: %v", fields)
	}
	if _, fields := resolveRelated(t, datasource.PostgreSQL, sets, question, func(string, string) bool {
		return false
	}); len(fields) == 0 {
		t.Fatal("two datasets nobody related were joined")
	}

	// A condition that reads one dataset twice through two aliases is not a join between datasets.
	self := domain.Question{
		From:   domain.Source{Dataset: "orders", As: "a"},
		Select: selectOne(call("count"), "n"),
		Joins: []domain.Join{{
			As: "b", Source: domain.Source{Dataset: "orders"},
			On: binary(domain.OpEq, on("a", "uid"), on("b", "uid")),
		}},
	}
	if _, fields := resolveRelated(t, datasource.PostgreSQL, sets, self, func(string, string) bool {
		return false
	}); len(fields) != 0 {
		t.Fatalf("a self-join needed a decision of its own: %v", fields)
	}
}

// A query that reads three datasets through a middle one needs the two edges it uses, and nothing
// else: A⋈B and B⋈C is how a bridge works, and it was never the same thing as A joining C directly.
// The direct join is the only one that needs its own decision — it reads the two ends against each
// other with nothing between them.
func TestAJoinThroughAMiddleDatasetNeedsOnlyTheTwoEdges(t *testing.T) {
	columns := []domain.DatasetColumn{
		{Name: "uid", DataType: datasource.TypeNumber, Dimension: true},
		{Name: "key", DataType: datasource.TypeNumber, Dimension: true},
	}
	sets := map[string]*domain.Dataset{
		"a": {Slug: "a", Kind: domain.DatasetPhysical, Schema: "public", Table: "a", ID: "a-id", Columns: columns},
		"b": {Slug: "b", Kind: domain.DatasetPhysical, Schema: "public", Table: "b", ID: "b-id", Columns: columns},
		"c": {Slug: "c", Kind: domain.DatasetPhysical, Schema: "public", Table: "c", ID: "c-id", Columns: columns},
	}
	// Two edges exist; a–c does not.
	edges := map[string]bool{"a-id|b-id": true, "b-id|c-id": true}
	related := func(one, two string) bool {
		if one > two {
			one, two = two, one
		}
		return edges[one+"|"+two]
	}

	through := domain.Question{
		From:   domain.Source{Dataset: "a", As: "a"},
		Select: selectOne(call("count"), "n"),
		Joins: []domain.Join{
			{As: "b", Source: domain.Source{Dataset: "b"}, On: binary(domain.OpEq, on("a", "uid"), on("b", "uid"))},
			{As: "c", Source: domain.Source{Dataset: "c"}, On: binary(domain.OpEq, on("b", "key"), on("c", "key"))},
		},
	}
	if _, fields := resolveRelated(t, datasource.PostgreSQL, sets, through, related); len(fields) != 0 {
		t.Fatalf("a two-hop join was refused: %v", fields)
	}

	direct := domain.Question{
		From:   domain.Source{Dataset: "a", As: "a"},
		Select: selectOne(call("count"), "n"),
		Joins: []domain.Join{
			{As: "c", Source: domain.Source{Dataset: "c"}, On: binary(domain.OpEq, on("a", "uid"), on("c", "uid"))},
		},
	}
	if _, fields := resolveRelated(t, datasource.PostgreSQL, sets, direct, related); len(fields) == 0 {
		t.Fatal("a direct join between two datasets with no decision of their own was allowed")
	}
}

// A ratio with a zero denominator is the reason nullif exists: the statement has to compile, and
// what comes back is the first argument's own type.
func TestNullifKeepsTheLeftHandType(t *testing.T) {
	sets := map[string]*domain.Dataset{
		"orders": {
			Slug: "orders", Kind: domain.DatasetPhysical, Schema: "public", Table: "orders", ID: "orders-id",
			Columns: []domain.DatasetColumn{
				{Name: "spend", DataType: datasource.TypeNumber, Aggregatable: true},
				{Name: "users", DataType: datasource.TypeNumber, Aggregatable: true},
			},
		},
	}
	question := domain.Question{
		From: domain.Source{Dataset: "orders"},
		Select: selectOne(binary(domain.OpDiv, call("sum", column("spend")),
			call("nullif", call("sum", column("users")), literal(datasource.TypeNumber, "0"))), "per_user"),
	}
	sql, fields := resolveWith(t, datasource.PostgreSQL, sets, question)
	if len(fields) != 0 {
		t.Fatalf("nullif was refused: %v", fields)
	}
	if !strings.Contains(sql, "nullif(sum(") {
		t.Fatalf("nullif did not survive: %s", sql)
	}
}
