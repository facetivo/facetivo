package verification

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// Whether a moment carries its zone is settled where the engine's word becomes the platform's type:
// `timestamptz` is an instant, `timestamp` is a reading of some clock. A statement never asks which
// it was handed, and nobody fills in a field to say so.
func TestZoneConversionFollowsTheType(t *testing.T) {
	const statement = "select date_trunc('day', at_time_zone('Asia/Shanghai', created_at)) as bucket," +
		" count(*) as n from orders group by 1"
	cases := []struct {
		native  string
		format  string
		want    string
		refused string
	}{
		{"timestamptz", `{}`, `("created_at") AT TIME ZONE 'Asia/Shanghai'`, ""},
		{"timestamp with time zone", `{}`, `("created_at") AT TIME ZONE 'Asia/Shanghai'`, ""},
		// A reading whose clock nobody named is read as it is: inventing UTC would move every
		// bucket by the offset between the two zones.
		{"timestamp", `{}`, `date_trunc('day', "created_at")`, ""},
		// The clock is the one thing a type cannot say, so a declared zone is the correction that
		// makes, and it wins.
		{"timestamp", `{"tz":"+08:00"}`,
			`("created_at") AT TIME ZONE '+08:00' AT TIME ZONE 'Asia/Shanghai'`, ""},
		// A word that is not a time at all is refused as what it is, rather than as a column that
		// forgot to say something.
		{"interval", `{}`, "", "is not a time"},
	}
	for _, one := range cases {
		parsed, err := sqlparse.Parse(statement)
		if err != nil {
			t.Fatalf("refused at parse: %v", err)
		}
		declared := testquery.Fixture()
		declared["orders"].Columns[6].NativeType = one.native
		declared["orders"].Columns[6].DataType = datasource.TypeOf(datasource.PostgreSQL, one.native)
		declared["orders"].Columns[6].Format = []byte(one.format)
		question, err := sqlparse.ToQuestion(parsed, declared)
		if err != nil {
			t.Fatalf("refused by the question: %v", err)
		}
		got, fields := testquery.Resolve(t, datasource.PostgreSQL, declared, *question)
		if one.refused != "" {
			if len(fields) == 0 {
				t.Fatalf("a %s compiled to\n  %s", one.native, got)
			}
			said := ""
			for _, message := range fields {
				said += message
			}
			if !strings.Contains(said, one.refused) {
				t.Fatalf("refused with %q, want it to mention %q", fields, one.refused)
			}
			continue
		}
		if len(fields) > 0 {
			t.Fatalf("%s refused by the compiler: %v", one.native, fields)
		}
		if !strings.Contains(got, one.want) {
			t.Fatalf("%s: want %q in\n  %s", one.native, one.want, got)
		}
	}
}

// A calendar day has no clock to move: asking for it in another zone is the day itself.
func TestADateIsTheSameDayEverywhere(t *testing.T) {
	parsed, err := sqlparse.Parse("select date_trunc('day', at_time_zone('Asia/Shanghai', born_on))" +
		" as bucket, count(*) as n from orders group by 1")
	if err != nil {
		t.Fatalf("refused at parse: %v", err)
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
	if strings.Contains(got, "AT TIME ZONE") {
		t.Fatalf("a date was moved between zones:\n  %s", got)
	}
}
