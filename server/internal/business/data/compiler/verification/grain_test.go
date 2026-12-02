package verification

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// One operation, four engines. What the statement says is "read this column by the day"; what each
// engine hears is its own word for it, and none of them is a guess made by the caller.
func TestDateTruncOnEveryEngine(t *testing.T) {
	cases := []struct {
		sql    string
		engine datasource.Engine
		want   string
	}{
		{"select date_trunc('day', created_at) as bucket, sum(amount) as total from orders group by 1",
			datasource.PostgreSQL, `date_trunc('day', "created_at")`},
		{"select date_trunc('day', created_at) as bucket, sum(amount) as total from orders group by 1",
			datasource.StarRocks, "date_trunc('day', `created_at`)"},
		{"select date_trunc('day', created_at) as bucket, sum(amount) as total from orders group by 1",
			datasource.MySQL, "date(`created_at`)"},
		{"select date_trunc('month', created_at) as bucket, count(*) as n from orders group by 1",
			datasource.MySQL, "date_format(`created_at`, '%Y-%m-01')"},
		{"select date_trunc('month', created_at) as bucket, count(*) as n from orders group by 1",
			datasource.ClickHouse, `toStartOfMonth("created_at")`},
	}
	for _, one := range cases {
		t.Run(string(one.engine)+" "+one.want, func(t *testing.T) {
			parsed, err := sqlparse.Parse(one.sql)
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			declared := testquery.Fixture()
			question, err := sqlparse.ToQuestion(parsed, declared)
			if err != nil {
				t.Fatalf("refused by the question: %v", err)
			}
			got, fields := testquery.Resolve(t, one.engine, declared, *question)
			if len(fields) > 0 {
				t.Fatalf("refused by the compiler: %v", fields)
			}
			if !strings.Contains(got, one.want) {
				t.Fatalf("want %q in\n  %s", one.want, got)
			}
		})
	}
}

// A text moment is a slice of itself: the declaration says what the text looks like, and the grain
// takes the part of it that names the bucket.
func TestDateTruncOnATextMoment(t *testing.T) {
	parsed, err := sqlparse.Parse("select date_trunc('day', day) as bucket from orders")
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
	if !strings.Contains(got, "substr(") {
		t.Fatalf("a text moment is read by slicing it, got\n  %s", got)
	}
}

// A grain a column cannot answer is refused by the declaration, not silently rounded.
func TestDateTruncRespectsTheDeclaration(t *testing.T) {
	parsed, err := sqlparse.Parse("select date_trunc('second', day) as bucket from orders")
	if err != nil {
		t.Fatalf("refused at parse: %v", err)
	}
	declared := testquery.Fixture()
	question, err := sqlparse.ToQuestion(parsed, declared)
	if err != nil {
		t.Fatalf("refused by the question: %v", err)
	}
	_, fields := testquery.Resolve(t, datasource.PostgreSQL, declared, *question)
	if len(fields) == 0 {
		t.Fatal("a text day column was read by the second")
	}
	if !strings.Contains(fields["select[0]"], "read by") {
		t.Fatalf("the refusal does not say what the column can answer: %v", fields)
	}
}

// The clock is a value, not a column: `now()` is the engine's own word in all four, and a bucket
// around it is the same round the columns get.
func TestNowAndABucketAroundIt(t *testing.T) {
	cases := []struct {
		sql    string
		engine datasource.Engine
		want   string
	}{
		{"select now() as ts from orders", datasource.PostgreSQL, `SELECT now() AS "ts"`},
		{"select now() as ts from orders", datasource.ClickHouse, `SELECT now() AS "ts"`},
		{"select date_trunc('day', now()) as bucket, count(*) as n from orders group by 1",
			datasource.PostgreSQL, "date_trunc('day', now())"},
		{"select date_trunc('day', now()) as bucket, count(*) as n from orders group by 1",
			datasource.MySQL, "date(now())"},
		{"select date_trunc('day', now()) as bucket, count(*) as n from orders group by 1",
			datasource.ClickHouse, "toDate(now())"},
		{"select count(*) as n from orders where created_at >= date_trunc('month', now())",
			datasource.StarRocks, "`created_at` >= date_trunc('month', now())"},
	}
	for _, one := range cases {
		t.Run(string(one.engine)+" "+one.want, func(t *testing.T) {
			parsed, err := sqlparse.Parse(one.sql)
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			declared := testquery.Fixture()
			question, err := sqlparse.ToQuestion(parsed, declared)
			if err != nil {
				t.Fatalf("refused by the question: %v", err)
			}
			got, fields := testquery.Resolve(t, one.engine, declared, *question)
			if len(fields) > 0 {
				t.Fatalf("refused by the compiler: %v", fields)
			}
			if !strings.Contains(got, one.want) {
				t.Fatalf("want %q in\n  %s", one.want, got)
			}
		})
	}
}

// A value with no layout, no unit or no time in it is not a bucket, and the refusal says which.
func TestRefusesABucketAroundAValueThatCannotCarryOne(t *testing.T) {
	cases := []struct {
		sql  string
		want string
	}{
		{"select date_trunc('day', upper(status)) as bucket from orders", "a text value has no layout"},
		{"select date_trunc('day', amount + 1) as bucket from orders", "a number carries no unit"},
		{"select date_trunc('fortnight', now()) as bucket from orders", "is a grain written as text"},
	}
	for _, one := range cases {
		joined := ""
		parsed, err := sqlparse.Parse(one.sql)
		if err != nil {
			joined = err.Error()
		} else if question, err := sqlparse.ToQuestion(parsed, testquery.Fixture()); err != nil {
			joined = err.Error()
		} else if _, fields := testquery.Resolve(t, datasource.PostgreSQL, testquery.Fixture(), *question); len(fields) > 0 {
			for _, message := range fields {
				joined += message + " "
			}
		}
		if !strings.Contains(joined, one.want) {
			t.Fatalf("want a refusal saying %q, got %q — %s", one.want, joined, one.sql)
		}
	}
}

// A time can be moved and compared with the same grain vocabulary: the first argument says what the
// number counts, so no statement has to write `interval` or guess a unit.
func TestTimeArithmeticOnEveryEngine(t *testing.T) {
	cases := []struct {
		sql    string
		engine datasource.Engine
		want   string
	}{
		{"select count(*) as n from orders where created_at >= date_sub('day', 7, now())",
			datasource.PostgreSQL, "now() - (7) * interval '1 day'"},
		{"select count(*) as n from orders where created_at >= date_sub('day', 7, now())",
			datasource.MySQL, "date_sub(now(), interval 7 day)"},
		{"select count(*) as n from orders where created_at >= date_sub('day', 7, now())",
			datasource.StarRocks, "date_sub(now(), interval 7 day)"},
		{"select count(*) as n from orders where created_at >= date_sub('day', 7, now())",
			datasource.ClickHouse, "(now()) - toIntervalDay(7)"},
		{"select date_add('month', 1, created_at) as renews from orders",
			datasource.PostgreSQL, `"created_at" + (1) * interval '1 month'`},
		{"select date_add('quarter', 1, created_at) as renews from orders",
			datasource.PostgreSQL, "interval '3 month'"},
		{"select date_add('month', 1, created_at) as renews from orders",
			datasource.ClickHouse, `("created_at") + toIntervalMonth(1)`},
		{"select date_diff('day', created_at, now()) as age from orders",
			datasource.PostgreSQL, `(now())::date - ("created_at")::date`},
		{"select date_diff('day', created_at, now()) as age from orders",
			datasource.MySQL, "datediff(now(), `created_at`)"},
		{"select date_diff('hour', created_at, now()) as age from orders",
			datasource.ClickHouse, `dateDiff('hour', "created_at", now())`},
		{"select date_diff('week', created_at, now()) as age from orders",
			datasource.ClickHouse, `floor(dateDiff('day', "created_at", now()) / 7)`},
		{"select to_date(created_at) as bucket from orders", datasource.PostgreSQL, `("created_at")::date`},
		{"select to_date(created_at) as bucket from orders", datasource.MySQL, "date(`created_at`)"},
		{"select to_date(created_at) as bucket from orders", datasource.ClickHouse, `toDate("created_at")`},
	}
	for _, one := range cases {
		t.Run(string(one.engine)+" "+one.want, func(t *testing.T) {
			parsed, err := sqlparse.Parse(one.sql)
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			declared := testquery.Fixture()
			question, err := sqlparse.ToQuestion(parsed, declared)
			if err != nil {
				t.Fatalf("refused by the question: %v", err)
			}
			got, fields := testquery.Resolve(t, one.engine, declared, *question)
			if len(fields) > 0 {
				t.Fatalf("refused by the compiler: %v", fields)
			}
			if !strings.Contains(got, one.want) {
				t.Fatalf("want %q in\n  %s", one.want, got)
			}
		})
	}
}

// A month is not a fixed number of days, so it has no difference to tell.
func TestRefusesTimeArithmetic(t *testing.T) {
	cases := []struct {
		sql  string
		want string
	}{
		{"select date_diff('month', created_at, now()) as age from orders", "not a fixed number of days"},
		{"select date_diff('year', created_at, now()) as age from orders", "not a fixed number of days"},
		{"select date_sub('fortnight', 7, now()) as day from orders", "is a grain written as text"},
		{"select date_sub('day', 7, status) as day from orders", "is not a time"},
		{"select date_add('day', 7) as day from orders", "takes a grain, a count and a time"},
		{"select to_date(amount) as day from orders", "is not a time"},
	}
	for _, one := range cases {
		joined := ""
		parsed, err := sqlparse.Parse(one.sql)
		if err != nil {
			joined = err.Error()
		} else if question, err := sqlparse.ToQuestion(parsed, testquery.Fixture()); err != nil {
			joined = err.Error()
		} else if _, fields := testquery.Resolve(t, datasource.PostgreSQL, testquery.Fixture(), *question); len(fields) > 0 {
			for _, message := range fields {
				joined += message + " "
			}
		}
		if !strings.Contains(joined, one.want) {
			t.Fatalf("want a refusal saying %q, got %q — %s", one.want, joined, one.sql)
		}
	}
}

// A name a `with` gave a question has no declaration of its own, but its outputs still carry the
// moment they were read from: bucketing one is the same round, not a second permission path.
func TestBucketAColumnFromANamedStep(t *testing.T) {
	for _, sql := range []string{
		"with recent as (select created_at, amount from orders) " +
			"select date_trunc('day', created_at) as day, sum(amount) as total from recent group by 1",
		"with recent as (select amount, at_time_zone('Asia/Shanghai', created_at) as local_day from orders) " +
			"select date_trunc('day', local_day) as day, sum(amount) as total from recent group by 1",
	} {
		parsed, err := sqlparse.Parse(sql)
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		declared := asMoment(datasource.TypeInstant, "")
		question, err := sqlparse.ToQuestion(parsed, declared)
		if err != nil {
			t.Fatalf("refused by the question: %v", err)
		}
		got, fields := testquery.Resolve(t, datasource.PostgreSQL, declared, *question)
		if len(fields) > 0 {
			t.Fatalf("refused by the compiler: %v", fields)
		}
		if !strings.Contains(got, "date_trunc('day'") {
			t.Fatalf("the bucket was lost: %s", got)
		}
	}
}
