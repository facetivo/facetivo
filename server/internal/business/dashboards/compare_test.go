package dashboards

import (
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

// A comparison is the same question over a different span of time. These cases are the spans: how
// the board's period is read, which period it is compared with, and how a row finds its counterpart.

func day(text string) time.Time {
	at, err := time.ParseInLocation("2006-01-02", text, time.UTC)
	if err != nil {
		panic(err)
	}
	return at
}

func TestTheBoardsDateFilterIsThePeriod(t *testing.T) {
	now := day("2026-11-14").Add(10 * time.Hour)
	got, ok := currentSpan([]panelCondition{
		{Field: "ordered_at", Op: "gte", Values: []string{"2026-11-07"}},
		{Field: "ordered_at", Op: "lt", Values: []string{"2026-11-14"}},
		{Field: "region", Op: "in", Values: []string{"east"}},
	}, "ordered_at", now, time.UTC, queryplan.Moment{})
	if !ok {
		t.Fatal("a bounded period was not read")
	}
	if got.period() != (comparePeriod{From: "2026-11-07", To: "2026-11-14"}) || !got.dateOnly {
		t.Fatalf("the period was read as %+v", got.period())
	}
}

func TestASpanIncludesItsLastDayAndOpenEndsRunToToday(t *testing.T) {
	now := day("2026-11-14").Add(10 * time.Hour)
	got, ok := currentSpan([]panelCondition{
		{Field: "d", Op: "range", Values: []string{"2026-11-01", "2026-11-07"}},
	}, "d", now, time.UTC, queryplan.Moment{})
	if !ok || got.period().To != "2026-11-08" {
		t.Fatalf("a between was not read as half-open: %+v %v", got.period(), ok)
	}
	got, ok = currentSpan([]panelCondition{{Field: "d", Op: "gte", Values: []string{"2026-11-10"}}},
		"d", now, time.UTC, queryplan.Moment{})
	if !ok || got.period().To != "2026-11-15" {
		t.Fatalf("an open end did not run to the end of today: %+v", got.period())
	}
	if _, ok := currentSpan([]panelCondition{{Field: "d", Op: "lt", Values: []string{"2026-11-10"}}},
		"d", now, time.UTC, queryplan.Moment{}); ok {
		t.Fatal("a span with no start was accepted")
	}
	if _, ok := currentSpan(nil, "d", now, time.UTC, queryplan.Moment{}); ok {
		t.Fatal("nothing at all was read as a period")
	}
}

func TestAMovingWindowIsReadFromNow(t *testing.T) {
	now := day("2026-11-14").Add(10 * time.Hour)
	got, ok := currentSpan([]panelCondition{{Field: "d", Op: "last", Values: []string{"now-7d"}}},
		"d", now, time.UTC, queryplan.Moment{})
	if !ok || !got.from.Equal(now.AddDate(0, 0, -7)) || !got.to.Equal(now) {
		t.Fatalf("a moving window was read as %+v", got)
	}
}

func TestPeriodOnPeriodIsTheSpanRightBefore(t *testing.T) {
	week := span{from: day("2026-11-07"), to: day("2026-11-14"), dateOnly: true}
	earlier, _ := previousSpan(week, comparePrevious, "day", false)
	if earlier.period() != (comparePeriod{From: "2026-10-31", To: "2026-11-07"}) {
		t.Fatalf("a week was compared with %+v", earlier.period())
	}

	// A calendar month is compared with the calendar month before it, not with the 30 days before.
	month := span{from: day("2026-03-01"), to: day("2026-04-01"), dateOnly: true}
	earlier, _ = previousSpan(month, comparePrevious, "day", false)
	if earlier.period() != (comparePeriod{From: "2026-02-01", To: "2026-03-01"}) {
		t.Fatalf("March was compared with %+v", earlier.period())
	}

	// Grouped by day, each day is compared with the day before it: the period moves one bucket.
	earlier, back := previousSpan(week, comparePrevious, "day", true)
	if earlier.period() != (comparePeriod{From: "2026-11-06", To: "2026-11-13"}) {
		t.Fatalf("a daily series was compared with %+v", earlier.period())
	}
	if !back(day("2026-11-10")).Equal(day("2026-11-09")) {
		t.Fatal("a day was not lined up with the day before")
	}
	earlier, _ = previousSpan(month, comparePrevious, "month", true)
	if earlier.period().From != "2026-02-01" {
		t.Fatalf("a monthly series moved by %+v", earlier.period())
	}
}

func TestYearOnYearIsTheSameSpanAYearBack(t *testing.T) {
	week := span{from: day("2026-11-07"), to: day("2026-11-14"), dateOnly: true}
	earlier, back := previousSpan(week, compareYoY, "day", false)
	if earlier.period() != (comparePeriod{From: "2025-11-07", To: "2025-11-14"}) {
		t.Fatalf("a week was compared with %+v", earlier.period())
	}
	if !back(day("2026-11-10")).Equal(day("2025-11-10")) {
		t.Fatal("a day was not lined up with the same day a year back")
	}
	// A week a year back is 52 weeks back, so a Monday meets a Monday.
	_, back = previousSpan(week, compareYoY, "week", true)
	if got := back(day("2026-11-09")); got.Weekday() != time.Monday {
		t.Fatalf("a Monday was lined up with a %s", got.Weekday())
	}
}

func TestALeapDayAndAMonthsEndStayInTheirMonth(t *testing.T) {
	// The 29th of February a year back is the 28th, not the 1st of March.
	leap := span{from: day("2028-02-29"), to: day("2028-03-01"), dateOnly: true}
	earlier, back := previousSpan(leap, compareYoY, "day", false)
	if earlier.period() != (comparePeriod{From: "2027-02-28", To: "2027-03-01"}) {
		t.Fatalf("a leap day was compared with %+v", earlier.period())
	}
	if !back(day("2028-02-29")).Equal(day("2027-02-28")) {
		t.Fatalf("a leap day was lined up with %s", back(day("2028-02-29")))
	}
	// A month's last day a month back is the last day of the month before.
	if got := shiftGrain(day("2026-03-31"), "month", -1); !got.Equal(day("2026-02-28")) {
		t.Fatalf("the 31st of March a month back is %s", got)
	}
	if got := shiftGrain(day("2026-05-31"), "quarter", -1); !got.Equal(day("2026-02-28")) {
		t.Fatalf("the 31st of May a quarter back is %s", got)
	}
	if got := shiftGrain(day("2026-01-15"), "month", 1); !got.Equal(day("2026-02-15")) {
		t.Fatalf("an ordinary day moved to %s", got)
	}
}

func TestARowFindsTheRowWithTheSameKeys(t *testing.T) {
	current := &domain.QueryResult{
		Columns: []string{"region", "spend"},
		Rows:    [][]any{{"east", "120"}, {"west", "80"}, {"north", "40"}},
	}
	previous := &domain.QueryResult{
		// Answered in another order, and one region is missing: neither may move a number.
		Columns: []string{"spend", "region"},
		Rows:    [][]any{{"60", "west"}, {"100", "east"}},
	}
	got := align(current, previous, []string{"region"}, "", nil, time.UTC, queryplan.Moment{})
	if len(got) != 3 || got[0][1] != "100" || got[1][1] != "60" || got[2] != nil {
		t.Fatalf("rows were lined up as %v", got)
	}
	if got[0][0] != "east" {
		t.Fatalf("a previous row was not returned in the current column order: %v", got[0])
	}
}

func TestABucketFindsTheBucketItIsComparedWith(t *testing.T) {
	current := &domain.QueryResult{
		Columns: []string{"day", "spend"},
		Rows: [][]any{
			{day("2026-11-07"), "10"},
			{"2026-11-08T00:00:00Z", "12"},
		},
	}
	previous := &domain.QueryResult{
		Columns: []string{"day", "spend"},
		Rows: [][]any{
			{"2026-11-06", "8"},
			{day("2026-11-07"), "10"},
		},
	}
	back := func(at time.Time) time.Time { return at.AddDate(0, 0, -1) }
	got := align(current, previous, []string{"day"}, "day", back, time.UTC, queryplan.Moment{})
	if got[0] == nil || got[0][1] != "8" || got[1] == nil || got[1][1] != "10" {
		t.Fatalf("buckets were lined up as %v", got)
	}
}

func TestAStatementIsNarrowedOnItsOwnAnswer(t *testing.T) {
	got := wrapStatement(`SELECT period, SUM(spend) AS spend FROM "report_daily" GROUP BY period;`,
		"period", span{from: day("2026-11-07"), to: day("2026-11-14"), dateOnly: true})
	want := `SELECT * FROM (SELECT period, SUM(spend) AS spend FROM "report_daily" GROUP BY period) AS "answer" ` +
		`WHERE "answer"."period" >= '2026-11-07' AND "answer"."period" < '2026-11-14'`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if strings.Contains(wrapStatement("select 1", `a"b`, span{from: day("2026-01-01"), to: day("2026-01-02"), dateOnly: true}), `"a"b"`) {
		t.Fatal("a quote in a column name was not doubled")
	}
}

func TestComparisonUsesCalendarDatesAcrossMonthEnds(t *testing.T) {
	clock := time.FixedZone("db", 8*3600)
	march := time.Date(2028, 3, 1, 0, 0, 0, 0, clock)
	before := &domain.QueryResult{Columns: []string{"period", "sales"}, Rows: [][]any{
		{"2028-02-01T00:00:00+08:00", 14}, {"2028-03-01T00:00:00+08:00", 21},
	}}
	for _, kind := range []string{datasource.TypeDate, datasource.TypeDateTime} {
		current := &domain.QueryResult{Columns: before.Columns, Rows: [][]any{
			{march, 21}, {"2028-04-01T00:00:00+08:00", 22},
		}}
		earlier := align(current, before, nil, "period", func(at time.Time) time.Time {
			return shiftGrain(at, "month", -1)
		}, time.UTC, queryplan.Moment{DataType: kind})
		if earlier[0] == nil || earlier[0][1] != 14 || earlier[1] == nil || earlier[1][1] != 21 {
			t.Fatalf("%s lost calendar months: %v", kind, earlier)
		}
	}
	instant, ok := readBucketMoment(&march, time.UTC, queryplan.Moment{DataType: datasource.TypeInstant})
	if !ok || !instant.Equal(march) || instant.Hour() != 16 || instant.Day() != 29 {
		t.Fatalf("lost the instant's offset: %v", instant)
	}
}

func TestThePeriodReplacesTheTimeConditions(t *testing.T) {
	kept := withoutTime([]panelCondition{
		{Field: "d", Op: "gte", Values: []string{"2026-11-07"}},
		{Field: "region", Op: "in", Values: []string{"east"}},
		{Field: "d", Op: "lt", Values: []string{"2026-11-14"}},
	}, "d")
	if len(kept) != 1 || kept[0].Field != "region" {
		t.Fatalf("time conditions were kept: %v", kept)
	}
}

// A board's date filter is two bounds on one column. Keying conditions by the column alone kept the
// lower bound and silently dropped the upper one.
func TestBothBoundsOfASpanAreWritten(t *testing.T) {
	decl := &domain.Dataset{
		Slug:         "orders",
		SourceEngine: "postgresql",
		Columns: []domain.DatasetColumn{
			{Name: "ordered_at", DataType: "date", Filterable: true},
		},
	}
	where, _ := panelPredicates(structuredPanelQuery{}, []panelCondition{
		{Field: "ordered_at", Op: "gte", Values: []string{"2026-11-07"}},
		{Field: "ordered_at", Op: "lt", Values: []string{"2026-11-14"}},
	}, decl, nil)
	if len(where) != 2 {
		t.Fatalf("a span was written as %v", where)
	}
}

func TestAnAnswerNobodyDescribedIsKeyedByItsWords(t *testing.T) {
	answer := &domain.QueryResult{
		Columns: []string{"day", "region", "spend", "orders"},
		Rows:    [][]any{{"2026-11-07", "east", "12.5", int64(3)}, {"2026-11-07", nil, "1", int64(1)}},
	}
	got := inferKeys(answer, "day")
	if len(got) != 1 || got[0] != "region" {
		t.Fatalf("keys were inferred as %v", got)
	}
}
