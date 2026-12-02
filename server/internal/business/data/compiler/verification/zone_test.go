package verification

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// A column's type says what it holds. A zone is the one thing a type cannot say, so it is the one
// thing a column declares: whose clock wrote the value down.
func asMoment(dataType, zone string) map[string]*domain.Dataset {
	declared := testquery.Fixture()
	orders := *declared["orders"]
	orders.Columns = append([]domain.DatasetColumn(nil), orders.Columns...)
	for i, col := range orders.Columns {
		if col.Name == "created_at" {
			col.DataType = dataType
			col.Format = nil
			if zone != "" {
				col.Format = []byte(`{"tz":"` + zone + `"}`)
			}
			orders.Columns[i] = col
		}
	}
	declared["orders"] = &orders
	return declared
}

// The same moment, as a wall reading in another zone. An instant is shown; a reading is first placed
// in the clock it came from — and which of the two a column holds is its type's business.
func TestAtTimeZoneOnEveryEngine(t *testing.T) {
	cases := []struct {
		name     string
		dataType string
		zone     string
		engine   datasource.Engine
		want     string
	}{
		{"postgres instant", datasource.TypeInstant, "", datasource.PostgreSQL,
			`("created_at") AT TIME ZONE 'Asia/Shanghai'`},
		{"mysql instant", datasource.TypeInstant, "", datasource.MySQL,
			"convert_tz(`created_at`, 'UTC', 'Asia/Shanghai')"},
		{"starrocks instant", datasource.TypeInstant, "", datasource.StarRocks,
			"convert_tz(`created_at`, 'UTC', 'Asia/Shanghai')"},
		{"clickhouse instant", datasource.TypeInstant, "", datasource.ClickHouse,
			`toTimeZone("created_at", 'Asia/Shanghai')`},
		{"postgres reading", datasource.TypeDateTime, "UTC", datasource.PostgreSQL,
			`("created_at") AT TIME ZONE 'UTC' AT TIME ZONE 'Asia/Shanghai'`},
		{"clickhouse reading", datasource.TypeDateTime, "UTC", datasource.ClickHouse,
			`toTimeZone(toDateTime("created_at", 'UTC'), 'Asia/Shanghai')`},
	}
	for _, one := range cases {
		parsed, err := sqlparse.Parse("select at_time_zone('Asia/Shanghai', created_at) as local from orders")
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		declared := asMoment(one.dataType, one.zone)
		question, err := sqlparse.ToQuestion(parsed, declared)
		if err != nil {
			t.Fatalf("refused by the question: %v", err)
		}
		got, fields := testquery.Resolve(t, one.engine, declared, *question)
		if len(fields) > 0 {
			t.Fatalf("%s refused by the compiler: %v", one.name, fields)
		}
		if !strings.Contains(got, one.want) {
			t.Fatalf("%s: want %q in\n  %s", one.name, one.want, got)
		}
	}
}

// A bucket in a reader's zone moves the moment first, then cuts it — and a `timestamptz` needs
// nothing declared for that, because its type already says the value is one moment.
func TestBucketInAZone(t *testing.T) {
	parsed, err := sqlparse.Parse("select date_trunc('day', created_at) as bucket from orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	declared := asMoment(datasource.TypeInstant, "")
	question, err := sqlparse.ToQuestion(parsed, declared)
	if err != nil {
		t.Fatalf("refused by the question: %v", err)
	}
	question.Select[0].Expr.Zone = "Asia/Shanghai"
	got, fields := testquery.Resolve(t, datasource.PostgreSQL, declared, *question)
	if len(fields) > 0 {
		t.Fatalf("refused by the compiler: %v", fields)
	}
	if !strings.Contains(got, `date_trunc('day', ("created_at") AT TIME ZONE 'Asia/Shanghai')`) {
		t.Fatalf("the bucket is not in the reader's zone: %s", got)
	}
}

// A reading whose clock nobody named is read as it is. Inventing one would move every bucket by the
// offset between the two zones, which is the kind of wrong answer that looks like a right one.
func TestAReadingWithNoClockIsNotMoved(t *testing.T) {
	parsed, err := sqlparse.Parse("select at_time_zone('Asia/Shanghai', created_at) as local from orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	declared := asMoment(datasource.TypeDateTime, "")
	question, err := sqlparse.ToQuestion(parsed, declared)
	if err != nil {
		t.Fatalf("refused by the question: %v", err)
	}
	got, fields := testquery.Resolve(t, datasource.PostgreSQL, declared, *question)
	if len(fields) > 0 {
		t.Fatalf("refused by the compiler: %v", fields)
	}
	if strings.Contains(got, "AT TIME ZONE") {
		t.Fatalf("a reading was placed in a clock nobody named: %s", got)
	}
}

// A column that is not a moment at all has no conversion to offer, and says so as what it is rather
// than as a column that forgot to declare something.
func TestRefusesATimeThatIsNotOne(t *testing.T) {
	parsed, err := sqlparse.Parse("select at_time_zone('Asia/Shanghai', status) as local from orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	question, err := sqlparse.ToQuestion(parsed, testquery.Fixture())
	if err != nil {
		t.Fatalf("refused by the question: %v", err)
	}
	_, fields := testquery.Resolve(t, datasource.PostgreSQL, testquery.Fixture(), *question)
	joined := ""
	for _, message := range fields {
		joined += message + " "
	}
	if !strings.Contains(joined, "is not a time") {
		t.Fatalf("want a refusal saying it is not a time, got %v", fields)
	}
}

// A boundary that moves is written as the moment it stands for, in the clock its column keeps — but
// only when the column has said which clock that is. An engine can fold a constant, and a partition
// compared with a constant can be pruned; a bare `now()` can be neither. Without a declared zone
// there is no wall clock to write, and a literal guessed in the wrong one is a boundary hours off,
// so those columns keep `now()`.
func TestNowIsWrittenInTheColumnsClock(t *testing.T) {
	cases := []struct {
		name     string
		dataType string
		zone     string
		engine   datasource.Engine
		want     string
		moment   bool
	}{
		{"a declared clock is written", datasource.TypeDateTime, "Asia/Shanghai", datasource.PostgreSQL,
			`>= '\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}' LIMIT`, true},
		{"a day is written as a day", datasource.TypeDate, "Asia/Shanghai", datasource.PostgreSQL,
			`>= '\d{4}-\d{2}-\d{2}' LIMIT`, false},
		{"no clock keeps now()", datasource.TypeDateTime, "", datasource.PostgreSQL,
			`>= now\(\) - \(7\) \* interval '1 day'`, false},
		{"an instant keeps now()", datasource.TypeInstant, "Asia/Shanghai", datasource.PostgreSQL,
			`>= now\(\) - \(7\) \* interval '1 day'`, false},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			parsed, err := sqlparse.Parse(
				"select count(*) as n from orders where created_at >= date_sub('day', 7, now())")
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			declared := asMoment(one.dataType, one.zone)
			question, err := sqlparse.ToQuestion(parsed, declared)
			if err != nil {
				t.Fatalf("refused by the question: %v", err)
			}
			got, fields := testquery.Resolve(t, one.engine, declared, *question)
			if len(fields) > 0 {
				t.Fatalf("refused by the compiler: %v", fields)
			}
			if !regexp.MustCompile(one.want).MatchString(got) {
				t.Fatalf("want %q in\n  %s", one.want, got)
			}
			if !one.moment {
				// A day has no hours to be off by, but it still has to be today where the column's
				// clock is: a day either side is a boundary a day wrong.
				if one.dataType != datasource.TypeDate {
					return
				}
				day := regexp.MustCompile(`'(\d{4}-\d{2}-\d{2})'`).FindStringSubmatch(got)
				today := time.Now().In(mustZone(t, one.zone)).AddDate(0, 0, -7).Format("2006-01-02")
				if day == nil || day[1] != today {
					t.Fatalf("wrote %v, and it is %s there", day, today)
				}
				return
			}
			// The constant is the moment the statement runs at, not a date somebody pinned once.
			found := regexp.MustCompile(`'(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})'`).FindStringSubmatch(got)
			if found == nil {
				t.Fatalf("no moment in\n  %s", got)
			}
			at, err := time.ParseInLocation("2006-01-02 15:04:05", found[1],
				mustZone(t, "Asia/Shanghai"))
			if err != nil {
				t.Fatalf("%q is not a moment: %v", found[1], err)
			}
			// Seven days back from the moment the statement was written, not from now.
			if drift := time.Since(at.AddDate(0, 0, 7)); drift > time.Minute || drift < -time.Minute {
				t.Fatalf("%q is %s away from seven days ago", found[1], drift)
			}
		})
	}
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	zone, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("no zone %q: %v", name, err)
	}
	return zone
}
