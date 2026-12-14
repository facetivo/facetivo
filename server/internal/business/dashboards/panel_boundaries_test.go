package dashboards

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

func TestPanelCalendarRangeIncludesTheLastDayInThePanelZone(t *testing.T) {
	for _, one := range []struct {
		name, kind, format, lower, upper string
	}{
		{"packed hour", datasource.TypeNumber, `{"kind":"layout","layout":"2006010215","tz":"UTC"}`, "2026120716", "2026120916"},
		{"text timestamp", datasource.TypeText, `{"kind":"layout","layout":"2006-01-02 15:04:05","tz":"UTC"}`, "'2026-12-07 16:00:00'", "'2026-12-09 16:00:00'"},
		{"epoch seconds", datasource.TypeNumber, `{"kind":"epoch","unit":"s"}`, "1796659200", "1796832000"},
		{"date", datasource.TypeDate, "", "'2026-12-08'", "'2026-12-10'"},
		{"datetime", datasource.TypeDateTime, `{"tz":"UTC"}`, "'2026-12-07 16:00:00'", "'2026-12-09 16:00:00'"},
		{"instant", datasource.TypeInstant, "", "'2026-12-08T00:00:00+08:00'", "'2026-12-10T00:00:00+08:00'"},
	} {
		t.Run(one.name, func(t *testing.T) {
			column := domain.DatasetColumn{Name: "recorded_at", DataType: one.kind, Format: []byte(one.format),
				Temporal: true, Filterable: true, Dimension: true}
			panel := structuredPanelQuery{TimeZone: "Asia/Shanghai"}
			conditions := []panelCondition{{Field: column.Name, Op: "range", Values: []string{"2026-12-08", "2026-12-09"}}}
			sql := boundarySQL(t, panel, column, conditions)
			got := strings.Split(sql, " WHERE ")[1]
			got = strings.ReplaceAll(got, "CAST(", "")
			for _, suffix := range []string{" AS DATE)", " AS TIMESTAMP)"} {
				got = strings.ReplaceAll(got, suffix, "")
			}
			if !strings.Contains(got, "\"recorded_at\" >= "+one.lower+" AND \"recorded_at\" < "+one.upper) {
				t.Fatalf("want bare column and complete final day, got %s", sql)
			}
		})
	}
}

func TestRollingCalendarDatesUseExactlyTheRequestedNumberOfDays(t *testing.T) {
	now := time.Date(2028, 3, 30, 12, 30, 0, 0, time.UTC)
	column := domain.DatasetColumn{Name: "recorded_on", DataType: datasource.TypeDate,
		Temporal: true, Filterable: true, Dimension: true}
	for rule, want := range map[string]string{"now-1d": "2028-03-30", "now-7d": "2028-03-24", "now-2w": "2028-03-17",
		"now-1m": "2028-02-29", "now-1q": "2027-12-31", "now-1y": "2027-03-31"} {
		conditions := []panelCondition{{Field: column.Name, Op: "last", Values: []string{rule}}}
		sql := boundarySQLAt(t, structuredPanelQuery{}, column, conditions, now)
		if !strings.Contains(sql, `"recorded_on" >= '`+want+`' AND "recorded_on" <= '2028-03-30'`) {
			t.Errorf("%s expected %s to 2028-03-30: %s", rule, want, sql)
		}
		current, ok := currentSpan(conditions, column.Name, now, time.UTC, queryplan.MomentOf(column))
		if !ok || current.period().From != want || current.period().To != "2028-03-31" || current.toInclusive {
			t.Errorf("comparison of %s changed the period: %+v", rule, current.period())
		}
	}
}

func TestPanelTimePickerAndWeekdayBounds(t *testing.T) {
	clock := domain.DatasetColumn{Name: "starts_at", DataType: datasource.TypeTime, Filterable: true, Dimension: true}
	panel := structuredPanelQuery{TimeZone: "Asia/Shanghai"}
	sql := boundarySQL(t, panel, clock, []panelCondition{{Field: clock.Name, Op: "range", Values: []string{"08:15", "16:40:23"}}})
	if !strings.Contains(sql, "08:15") || !strings.Contains(sql, "16:40:23") || !strings.Contains(sql, "<=") {
		t.Fatalf("time picker bounds lost precision: %s", sql)
	}
	column := domain.DatasetColumn{Name: "recorded_at", DataType: datasource.TypeDateTime, Format: []byte(`{"tz":"UTC"}`),
		Temporal: true, Filterable: true, Dimension: true}
	days := panelCondition{Field: column.Name, Op: "weekday", Values: []string{"1", "2", "3", "4", "5"}}
	bounds := []panelCondition{days, {Field: column.Name, Op: "range", Values: []string{"2026-11-07", "2026-11-13"}}}
	sql = boundarySQL(t, panel, column, bounds)
	for _, want := range []string{"date_trunc('week'", "date_trunc('day'", "Asia/Shanghai", " IN (0, 1, 2, 3, 4)"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("wrong weekday calendar, missing %s in %s", want, sql)
		}
	}
	period, ok := currentSpan(bounds, column.Name, time.Now(), panelLocation(panel.TimeZone, ""), queryplan.MomentOf(column))
	if !ok || period.from.Weekday() != time.Saturday || period.to.Weekday() != time.Saturday ||
		!reflect.DeepEqual(withoutTime(bounds, column.Name), []panelCondition{days}) {
		t.Fatalf("day selection changed the comparison period or was dropped: %+v", period)
	}
	for _, kind := range []string{comparePrevious, compareYoY} {
		prev, _ := previousSpan(period, kind, "week", true)
		if prev.from.Weekday() != time.Saturday || prev.to.Weekday() != time.Saturday {
			t.Fatalf("lost the Saturday boundary: %+v", prev)
		}
	}
}

func TestWeekdaysRequireACalendarColumnAndAnISOSelection(t *testing.T) {
	column := domain.DatasetColumn{Name: "at", DataType: datasource.TypeDate, Temporal: true, Filterable: true, Dimension: true}
	decl := &domain.Dataset{Columns: []domain.DatasetColumn{column}}
	for _, days := range [][]string{nil, {"0"}, {"8"}, {"1", "1"}, {"01"}, {"Tue"}} {
		if _, err := panelPredicates(structuredPanelQuery{}, []panelCondition{{Field: column.Name, Op: "weekday", Values: days}}, decl, nil); err == nil {
			t.Errorf("accepted invalid weekday set %v", days)
		}
	}
	decl.SourceEngine = "local"
	if supportsWeekdays(decl, column) {
		t.Fatal("the local executor lacks date_diff")
	}
	decl.SourceEngine = string(datasource.PostgreSQL)
	for _, kind := range []string{datasource.TypeTime, datasource.TypeText, datasource.TypeBoolean} {
		column.DataType = kind
		if supportsWeekdays(decl, column) {
			t.Errorf("offered a weekday for %s", kind)
		}
	}
}

func TestPanelBrowserTimestampsAndExactUpperBound(t *testing.T) {
	column := domain.DatasetColumn{Name: "recorded_at", DataType: datasource.TypeDateTime, Format: []byte(`{"tz":"UTC"}`),
		Temporal: true, Filterable: true, Dimension: true}
	panel := structuredPanelQuery{TimeZone: "Asia/Shanghai"}
	conditions := []panelCondition{{Field: column.Name, Op: "range", Values: []string{"2026-12-08T09:17", "2026-12-09T12:34:56.123456"}}}
	sql := boundarySQL(t, panel, column, conditions)
	if !strings.Contains(sql, `"recorded_at" >= CAST('2026-12-08 01:17:00' AS TIMESTAMP) AND "recorded_at" <= CAST('2026-12-09 04:34:56.123456' AS TIMESTAMP)`) {
		t.Fatalf("timestamp bounds changed precision or zone: %s", sql)
	}
	for _, filter := range conditions {
		decoded, ok := currentSpan([]panelCondition{filter}, column.Name, time.Now(), panelLocation(panel.TimeZone, ""), queryplan.MomentOf(column))
		if !ok {
			t.Fatal("the same range could not be compared")
		}
		if compared := boundarySQL(t, panel, column, spanConditions(column.Name, decoded)); compared != sql {
			t.Fatalf("comparison changed the timestamp bounds: %s / %s", sql, compared)
		}
	}
}

func TestRelativePanelBoundsUseTheColumnDatePrecision(t *testing.T) {
	now := time.Date(2026, 12, 9, 22, 10, 0, 0, time.UTC)
	for _, one := range []struct{ scope, format, lower, upper string }{
		{"default UTC", "", "2026-12-08", "2026-12-09"},
		{"declared Shanghai clock", `{"tz":"Asia/Shanghai"}`, "2026-12-09", "2026-12-10"},
	} {
		t.Run(one.scope, func(t *testing.T) {
			column := domain.DatasetColumn{Name: "recorded_on", DataType: datasource.TypeDate, Format: []byte(one.format),
				Temporal: true, Filterable: true, Dimension: true}
			panel := structuredPanelQuery{}
			conditions := []panelCondition{{Field: column.Name, Op: "last", Values: []string{"now-24h"}}}
			sql := boundarySQLAt(t, panel, column, conditions, now)
			if !strings.Contains(sql, `"recorded_on" >= '`+one.lower+`' AND "recorded_on" <= '`+one.upper+`'`) {
				t.Fatalf("DATE bounds picked the wrong days: %s", sql)
			}
			storage := queryplan.MomentOf(column)
			storage.Zone = column.TimeZone()
			loc := panelLocation(storage.Zone, "")
			current, ok := currentSpan(conditions, column.Name, now.In(loc), loc, storage)
			if !ok {
				t.Fatal("the same window could not be compared")
			}
			previous, _ := previousSpan(current, comparePrevious, "day", true)
			from, _ := time.Parse(time.DateOnly, one.lower)
			to, _ := time.Parse(time.DateOnly, one.upper)
			compared := boundarySQLAt(t, panel, column, spanConditions(column.Name, previous), now)
			if !strings.Contains(compared, `"recorded_on" >= CAST('`+from.AddDate(0, 0, -1).Format(time.DateOnly)+
				`' AS DATE) AND "recorded_on" <= CAST('`+to.AddDate(0, 0, -1).Format(time.DateOnly)+`' AS DATE)`) {
				t.Fatalf("the comparison used a different date precision: %s", compared)
			}
		})
	}
}

func TestRelativePanelWithoutADeclaredDatetimeZoneUsesDatabaseClock(t *testing.T) {
	column := domain.DatasetColumn{Name: "recorded_at", DataType: datasource.TypeDateTime,
		Temporal: true, Filterable: true, Dimension: true}
	conditions := []panelCondition{{Field: column.Name, Op: "last", Values: []string{"now-24h"}}}
	sql := boundarySQLAt(t, structuredPanelQuery{}, column, conditions, time.Date(2026, 12, 9, 22, 10, 0, 0, time.UTC))
	if !strings.Contains(sql, `"recorded_at" >= now() - (24) * interval '1 hour' AND "recorded_at" <= now()`) {
		t.Fatalf("an undeclared native datetime lost the database clock: %s", sql)
	}
}

func TestPanelComparisonKeepsClockPrecisionAndIntersectsBounds(t *testing.T) {
	column := domain.DatasetColumn{Name: "recorded_at", DataType: datasource.TypeNumber,
		Format:   []byte(`{"kind":"layout","layout":"2006010215","tz":"Asia/Shanghai"}`),
		Temporal: true, Filterable: true, Dimension: true}
	storage := queryplan.MomentOf(column)
	storage.Zone = column.TimeZone()
	loc := panelLocation(storage.Zone, "")
	now := time.Date(2026, 12, 9, 11, 27, 0, 0, loc)
	conditions := []panelCondition{
		{Field: column.Name, Op: "last", Values: []string{"now-24h"}},
		{Field: column.Name, Op: "range", Values: []string{"2026-12-01", "2026-12-10"}},
		{Field: column.Name, Op: "gte", Values: []string{"2026-12-08T15:00"}},
	}
	period, ok := currentSpan(conditions, column.Name, now, loc, storage)
	if !ok || !period.toInclusive || period.period() != (comparePeriod{From: "2026-12-08 15:00:00", To: "2026-12-09 11:27:00", ToInclusive: true}) {
		t.Fatalf("time conditions were not intersected: %+v, %v", period, ok)
	}
	zone := structuredPanelQuery{}
	for _, one := range []struct{ kind, lower, upper string }{
		{comparePrevious, "2026120814", "2026120910"},
		{compareYoY, "2025120815", "2025120911"},
	} {
		before, _ := previousSpan(period, one.kind, "hour", true)
		sql := boundarySQL(t, zone, column, spanConditions(column.Name, before))
		if !strings.Contains(sql, `"recorded_at" >= `+one.lower+` AND "recorded_at" <= `+one.upper) {
			t.Errorf("%s changed clock precision: %s", one.kind, sql)
		}
	}
	for _, grain := range []string{"second", "minute", "hour"} {
		before, back := previousSpan(period, comparePrevious, grain, true)
		want := map[string]time.Duration{"second": time.Second, "minute": time.Minute, "hour": time.Hour}[grain]
		if period.from.Sub(before.from) != want || now.Sub(back(now)) != want {
			t.Errorf("%s was shifted by %s", grain, period.from.Sub(before.from))
		}
	}

	dates, ok := currentSpan([]panelCondition{{Field: column.Name, Op: "range", Values: []string{"2026-12-08", "2026-12-09"}}},
		column.Name, now, loc, storage)
	earlier, _ := previousSpan(dates, comparePrevious, "hour", true)
	sql := boundarySQL(t, zone, column, spanConditions(column.Name, earlier))
	if !ok || !strings.Contains(sql, `"recorded_at" >= 2026120723 AND "recorded_at" < 2026120923`) {
		t.Fatalf("shifting a date range by an hour lost the hour: %s", sql)
	}
}

func TestComparisonMatchesStoredTimeRowsAndExactEquality(t *testing.T) {
	storage := queryplan.Moment{DataType: datasource.TypeNumber, Layout: "2006010215", Zone: "Asia/Shanghai"}
	loc := panelLocation(storage.Zone, "")
	condition := panelCondition{Field: "recorded_at", Op: "eq", Values: []string{"2026120909"}}
	period, ok := currentSpan([]panelCondition{condition}, condition.Field, time.Now(), loc, storage)
	if !ok || !period.from.Equal(period.to) || !period.toInclusive {
		t.Fatalf("exact equality was expanded or lost: %+v %v", period, ok)
	}
	_, back := previousSpan(period, comparePrevious, "hour", true)
	result := func(rows [][]any) *domain.QueryResult {
		return &domain.QueryResult{Columns: []string{"bucket", "total"}, Rows: rows}
	}
	for _, one := range []struct {
		name     string
		moment   queryplan.Moment
		now, ago any
	}{
		{"packed", storage, int64(2026120909), "2026120908"},
		{"epoch", queryplan.Moment{DataType: datasource.TypeNumber, EpochUnit: "s"}, int64(1796778000), int64(1796774400)},
		{"timestamp", queryplan.Moment{}, "2026-12-09T09:00:00+08:00", "2026-12-09T00:00:00Z"},
	} {
		t.Run(one.name, func(t *testing.T) {
			before := [][]any{{one.ago, 13}}
			got := align(result([][]any{{one.now, 14}}), result(before), nil, "bucket", back, loc, one.moment)
			if !reflect.DeepEqual(got, before) {
				t.Fatalf("current bucket did not align to earlier bucket: %+v", got)
			}
		})
	}
}

func boundarySQL(t *testing.T, panel structuredPanelQuery, column domain.DatasetColumn, conditions []panelCondition) string {
	t.Helper()
	return boundarySQLAt(t, panel, column, conditions, time.Time{})
}

func boundarySQLAt(t *testing.T, panel structuredPanelQuery, column domain.DatasetColumn, conditions []panelCondition, now time.Time) string {
	t.Helper()
	item := &domain.Dataset{ID: "events", Slug: "events", DataSourceID: "source",
		Kind: domain.DatasetPhysical, Table: "events", Schema: "warehouse", Columns: []domain.DatasetColumn{column}}
	where, err := panelPredicates(panel, conditions, item, nil)
	if err != nil {
		t.Fatal(err)
	}
	question := domain.Question{From: domain.Source{Dataset: item.Slug},
		Select: []domain.Select{{Expr: domain.Expr{Kind: domain.ExprColumn, Name: column.Name}}}, Where: where}
	written, _ := dialect.For(datasource.PostgreSQL)
	plan, fields := compiler.Bind(&question, written.Name, map[string]*domain.Dataset{item.Slug: item}, false)
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	if fields := queryplan.RewriteTime(plan, now); len(fields) != 0 {
		t.Fatal(fields)
	}
	asked, fields := dialect.Lower(plan, written)
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	sql, err := dialect.Render(asked, written)
	if err != nil {
		t.Fatal(err)
	}
	return sql
}
