package verification

import (
	"fmt"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/queryscope"
	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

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
		want := "SELECT o.status AS status, c.cohort AS cohort, sum(o.amount) AS revenue " +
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
		if fields := refusal(t, nested(compiler.MaxDepth+1)); !strings.Contains(fmt.Sprint(fields), "too many others") {
			t.Errorf("got %v", fields)
		}
	})
	t.Run("a question nested to the limit", func(t *testing.T) {
		if got := statement(t, nested(compiler.MaxDepth)); !strings.Contains(got, "FROM (SELECT") {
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
		scope, fields := queryscope.Bind(&q, testquery.Fixture())
		if len(fields) != 0 {
			t.Fatalf("binding failed: %v", fields)
		}
		if len(scope.Datasets()) != 2 || scope.Datasets()["cohorts"] == nil || scope.Datasets()["orders"] == nil {
			t.Errorf("missing datasets in binding: %v", scope.Datasets())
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
