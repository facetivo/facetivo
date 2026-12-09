package verification

import (
	"fmt"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func TestDialects(t *testing.T) {
	// One question holding the four things engines disagree about: a grain, a percentile, a distinct
	// count and a substring. MySQL is absent from the percentile list because it has none, which is a
	// case of its own below.
	question := domain.Question{
		Select: []domain.Select{
			{Expr: by("created_at", "month"), Key: "month"},
			{Expr: distinctCount(column("id")), Key: "number_of_buyers"},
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
		{datasource.ClickHouse, "quantileExactInclusiveOrNull(0.9)(amount) AS p90"},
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
		q := over("orders", distinctCount(column("id")), "n")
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
			datasource.PostgreSQL: "date_trunc('month', to_timestamp((CAST(epoch AS numeric) - mod(mod(CAST(epoch AS numeric), 1000) + 1000, 1000)) / 1000))",
			datasource.MySQL:      "date_format(from_unixtime((CAST(epoch AS DECIMAL(38, 9))",
			datasource.StarRocks:  "date_trunc('month', from_unixtime((CAST(epoch AS DECIMAL(38, 9))",
			datasource.Doris:      "date_trunc('month', from_unixtime((CAST(epoch AS DECIMAL(38, 9))",
			datasource.ClickHouse: "toStartOfMonth(toDateTime(intDiv(epoch, 1000)))",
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
