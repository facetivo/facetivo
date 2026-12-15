package dashboards

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

// Year-on-year and period-on-period are computed here, not stored anywhere.
//
// A reader asks "how does this compare with last week" and should not have to have built a column
// for it first. The answer is the same question asked twice: once over the period the board is
// showing, once over the period before it. The select, grouping, conditions and permission
// checks are the panel's own. A ranking chooses the rows to display in the current period.

// Compare kinds a panel may ask for.
const (
	compareYoY      = "yoy"
	comparePrevious = "previous"
)

// compareSpec is what a panel says about its comparison.
type compareSpec struct {
	// TimeField is the column the period is read on: a dataset column for a panel over a dataset, a
	// column of the answer for a statement.
	TimeField string `json:"timeField"`
	// TimeKey is the column of the answer holding the time bucket, when the panel is grouped by
	// time. Empty when the panel folds the whole period into one row per group.
	TimeKey string `json:"timeKey,omitempty"`
	// Grain is the size of one bucket of TimeKey: day, week, month, quarter, year or hour.
	Grain string `json:"grain,omitempty"`
	// Keys are the other columns that name a row, besides time. A row of the period before is the
	// row with the same keys.
	Keys  []string `json:"keys,omitempty"`
	Kinds []string `json:"kinds"`
	// Offset replaces the automatic previous period with a calendar shift.
	Offset *compareOffset `json:"offset,omitempty"`
}

type compareOffset struct {
	Unit  string `json:"unit"`
	Count int    `json:"count"`
}

// A shift must land on an actual bucket in the result. Shifting a monthly
// series by seven days would never match another first-of-the-month key.
func (o compareOffset) valid(grain string, grouped bool) bool {
	if o.Count < 1 || o.Count > 100 {
		return false
	}
	switch o.Unit {
	case "day", "week", "month", "quarter", "year":
	default:
		return false
	}
	if !grouped {
		return true
	}
	switch grain {
	case "week":
		return o.Unit == "week"
	case "month":
		return o.Unit == "month" || o.Unit == "quarter" || o.Unit == "year"
	case "quarter":
		return o.Unit == "quarter" || o.Unit == "year"
	case "year":
		return o.Unit == "year"
	default:
		return true
	}
}

// comparePeriod gives the displayed boundaries of a period.
type comparePeriod struct {
	From          string `json:"from"`
	To            string `json:"to"`
	FromExclusive bool   `json:"fromExclusive,omitempty"`
	ToInclusive   bool   `json:"toInclusive,omitempty"`
}

// compareResult is the answer for the period on the board, and for each comparison the rows of
// the period before it, lined up with the current rows one for one. A row with nothing to compare
// with is null rather than a row of zeros: zero is a statement the earlier period never made.
type compareResult struct {
	Current  *domain.QueryResult      `json:"current"`
	Periods  map[string]comparePeriod `json:"periods,omitempty"`
	Previous map[string][][]any       `json:"previous,omitempty"`
	// Unavailable says why there is nothing to compare: `time` when the panel names no time
	// column, `range` when nothing bounds the period, `limit` if an earlier read was incomplete.
	Unavailable string `json:"unavailable,omitempty"`
}

// span is a resolved period, with how it was written: a period of whole days is written back as
// days, and a moment as a moment, so a date column is compared with dates.
type span struct {
	from, to                   time.Time
	dateOnly                   bool
	fromExclusive, toInclusive bool
	fromClock, toClock         bool
}

func (s span) period() comparePeriod {
	return comparePeriod{From: writeMoment(s.from, s.dateOnly), To: writeMoment(s.to, s.dateOnly),
		FromExclusive: s.fromExclusive, ToInclusive: s.toInclusive}
}

func writeMoment(at time.Time, dateOnly bool) string {
	if dateOnly && at.Hour() == 0 && at.Minute() == 0 && at.Second() == 0 && at.Nanosecond() == 0 {
		return at.Format(time.DateOnly)
	}
	return at.Format(panelDateTimeLayout)
}

var momentLayouts = []struct {
	layout   string
	dateOnly bool
}{
	{"2006-01-02", true},
	{"2006-01-02 15:04:05", false},
	{"2006-01-02T15:04:05Z07:00", false},
	{"2006-01-02T15:04:05", false},
	{"2006-01-02T15:04", false},
	{"2006-01-02 15:04", false},
}

// readMoment reads a value the way a filter or an answer writes one. The zone is the panel's,
// because a day on a board is the reader's day.
func readMoment(value any, loc *time.Location) (time.Time, bool, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed.In(loc), false, true
	case *time.Time:
		if typed == nil {
			return time.Time{}, false, false
		}
		return typed.In(loc), false, true
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "" || value == nil {
		return time.Time{}, false, false
	}
	for _, one := range momentLayouts {
		if parsed, err := time.ParseInLocation(one.layout, text, loc); err == nil {
			return parsed, one.dateOnly, true
		}
	}
	return time.Time{}, false, false
}

func readComparisonMoment(value any, loc *time.Location, storage queryplan.Moment) (time.Time, bool, bool) {
	if moment, day, ok := readMoment(value, loc); ok {
		return moment.In(loc), day, true
	}
	text := fmt.Sprint(value)
	if storage.Layout != "" {
		clock := panelLocation(storage.Zone, "")
		if moment, err := time.ParseInLocation(storage.Layout, text, clock); err == nil && moment.Format(storage.Layout) == text {
			return moment.In(loc), false, true
		}
	}
	if storage.DataType == datasource.TypeNumber && storage.EpochUnit != "" {
		ticks, err := strconv.ParseInt(text, 10, 64)
		if err == nil {
			switch storage.EpochUnit {
			case "s":
				return time.Unix(ticks, 0).In(loc), false, true
			case "ms":
				return time.UnixMilli(ticks).In(loc), false, true
			case "us":
				return time.UnixMicro(ticks).In(loc), false, true
			case "ns":
				return time.Unix(0, ticks).In(loc), false, true
			}
		}
	}
	return time.Time{}, false, false
}

// Drivers can return a date or an unzoned wall time as midnight with the
// connection's offset. Converting it to UTC before shifting may turn the first
// of March into the last day of February. Preserve those calendar components.
func readBucketMoment(value any, loc *time.Location, storage queryplan.Moment) (time.Time, bool) {
	if storage.DataType == datasource.TypeDate ||
		(storage.DataType == datasource.TypeDateTime && storage.Zone == "" && storage.Target == "") {
		var at time.Time
		switch v := value.(type) {
		case time.Time:
			at = v
		case *time.Time:
			if v != nil {
				at = *v
			}
		case string:
			at, _ = time.Parse(time.RFC3339Nano, v)
		}
		if !at.IsZero() {
			return time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), at.Nanosecond(), loc), true
		}
	}
	at, _, ok := readComparisonMoment(value, loc, storage)
	return at, ok
}

// currentSpan reads the period the panel is showing off the conditions on its time column: a
// board's date filter, a panel's own span, a moving `last` window. The two ends are read
// independently and take the intersection, preserving the inclusion of an exact timestamp.
func currentSpan(conditions []panelCondition, field string, now time.Time, loc *time.Location, storage queryplan.Moment) (span, bool) {
	var out span
	var fromDay, toDay bool
	lower := func(at time.Time, dateOnly, exclusive, clock bool) {
		if out.from.IsZero() || at.After(out.from) || at.Equal(out.from) && exclusive && !out.fromExclusive {
			out.from, fromDay, out.fromExclusive, out.fromClock = at, dateOnly, exclusive, clock
		}
	}
	upper := func(at time.Time, dateOnly, inclusive, clock bool) {
		if out.to.IsZero() || at.Before(out.to) || at.Equal(out.to) && !inclusive && out.toInclusive {
			out.to, toDay, out.toInclusive, out.toClock = at, dateOnly, inclusive, clock
		}
	}
	for _, one := range conditions {
		if strings.TrimSpace(one.Field) != field || len(one.Values) == 0 || one.Op == "weekday" {
			continue
		}
		unit, count, moving := movedBy(one.Values[0])
		if moving && (one.Op == "last" || one.Op == domain.OpGte) {
			clock := now
			if storage.DataType == datasource.TypeDate || storage.Zone != "" || storage.Layout != "" || storage.EpochUnit != "" {
				clock = clock.In(panelLocation(storage.Zone, ""))
			}
			if one.Op == "last" && calendarWindow(storage, unit) {
				end := time.Date(clock.Year(), clock.Month(), clock.Day()+1, 0, 0, 0, 0, clock.Location())
				start := queryplan.ClockStep{Unit: unit, Count: -count}.Apply(end)
				lower(start, true, false, true)
				upper(end, true, false, true)
				continue
			}
			lower(queryplan.ClockStep{Unit: unit, Count: -count}.Apply(clock).In(loc), false, false, true)
			if one.Op == "last" {
				upper(now, false, true, true)
			}
			continue
		}
		first, dateOnly, ok := readComparisonMoment(one.Values[0], loc, storage)
		if !ok && (one.Op != "range" || one.Values[0] != "") {
			return span{}, false
		}
		// A DATE has no values between midnight and the following day.
		// Normalize before intersecting or shifting, so equivalent predicates
		// and a range pick the same calendar months, even across February.
		op := one.Op
		if dateOnly && storage.DataType == datasource.TypeDate {
			switch op {
			case domain.OpGt:
				first, op = first.AddDate(0, 0, 1), domain.OpGte
			case domain.OpLte:
				first, op = first.AddDate(0, 0, 1), domain.OpLt
			}
		}
		switch op {
		case domain.OpGte:
			lower(first, dateOnly, false, false)
		case domain.OpGt:
			lower(first, dateOnly, true, false)
		case domain.OpLt:
			upper(first, dateOnly, false, false)
		case domain.OpLte:
			upper(first, dateOnly, true, false)
		case "range":
			if ok {
				lower(first, dateOnly, false, false)
			}
			if len(one.Values) > 1 && one.Values[1] != "" {
				last, lastDateOnly, ok := readComparisonMoment(one.Values[1], loc, storage)
				if !ok {
					return span{}, false
				}
				if lastDateOnly {
					upper(last.AddDate(0, 0, 1), true, false, false)
				} else {
					upper(last, false, true, false)
				}
			}
		case "", domain.OpEq:
			lower(first, dateOnly, false, false)
			if dateOnly && (storage.DataType == "" || storage.DataType == datasource.TypeDate) {
				upper(first.AddDate(0, 0, 1), true, false, false)
			} else {
				upper(first, dateOnly, true, false)
			}
		default:
			// Without a single interval, comparing earlier periods would drop a user filter.
			return span{}, false
		}
	}
	if out.from.IsZero() {
		return span{}, false
	}
	if out.to.IsZero() {
		// A span with no end runs to the end of today: "since the first" means up to now.
		if fromDay {
			day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
			upper(day.AddDate(0, 0, 1), true, false, false)
		} else {
			upper(now, false, true, true)
		}
	}
	out.dateOnly = fromDay && toDay
	if out.to.Before(out.from) || out.to.Equal(out.from) && (out.fromExclusive || !out.toInclusive) {
		return span{}, false
	}
	return out, true
}

// shiftGrain moves a moment by whole buckets of a grain. A week is seven days and a quarter is
// three months, so a bucket lands on the bucket it is compared with.
func shiftGrain(at time.Time, grain string, count int) time.Time {
	if !domain.IsGrain(grain) {
		grain = domain.GrainDay
	}
	return queryplan.ClockStep{Unit: grain, Count: count}.Apply(at)
}

// yearBack moves a moment a year back. A week is compared with the same weekday a year ago — 52
// weeks back — so a Monday is lined up with a Monday rather than with whatever day the date fell
// on last year. A leap day is compared with the 28th of February.
func yearBack(at time.Time, grain string) time.Time {
	if grain == "week" {
		return at.AddDate(0, 0, -364)
	}
	return shiftGrain(at, domain.GrainYear, -1)
}

// wholeMonths is how many calendar months a span covers, when it starts and ends on the first of a
// month. A month is compared with the month before, not with the 30 days before.
func wholeMonths(s span) (int, bool) {
	startOfMonth := func(at time.Time) bool {
		return at.Day() == 1 && at.Hour() == 0 && at.Minute() == 0 && at.Second() == 0 && at.Nanosecond() == 0
	}
	if s.fromExclusive || s.toInclusive || !startOfMonth(s.from) || !startOfMonth(s.to) {
		return 0, false
	}
	months := (s.to.Year()-s.from.Year())*12 + int(s.to.Month()) - int(s.from.Month())
	return months, months > 0
}

// Shift a range of days by its last included day. Shifting the exclusive
// boundary itself can clamp both March 28 and 29 to February 28, excluding
// the very bucket we need. Whole months keep their first-of-month boundaries
// so a short February can still be compared with all of January.
func (s span) shifted(unit string, back func(time.Time) time.Time) span {
	earlier := s
	earlier.from, earlier.to = back(s.from), back(s.to)
	if !s.dateOnly || s.toInclusive || (unit != domain.GrainMonth && unit != domain.GrainQuarter && unit != domain.GrainYear) {
		return earlier
	}
	if _, whole := wholeMonths(s); !whole {
		earlier.to = back(s.to.AddDate(0, 0, -1)).AddDate(0, 0, 1)
	}
	return earlier
}

// previousSpan is the period a kind of comparison reads, and the shift that lines a bucket of the
// current period up with its bucket in that period.
func previousSpan(current span, kind, grain string, grouped bool) (span, func(time.Time) time.Time) {
	if kind == compareYoY {
		back := func(at time.Time) time.Time { return yearBack(at, grain) }
		return current.shifted(domain.GrainYear, back), back
	}
	// Period on period. A panel grouped by time compares each bucket with the bucket before it, so
	// the period moves back one bucket; a panel that folds the period into one row compares the
	// whole period with the one of the same length right before it.
	if grouped || current.from.Equal(current.to) {
		back := func(at time.Time) time.Time { return shiftGrain(at, grain, -1) }
		return current.shifted(grain, back), back
	}
	earlier := current
	earlier.to, earlier.toInclusive, earlier.toClock = current.from, current.fromExclusive, current.fromClock
	if months, ok := wholeMonths(current); ok {
		back := func(at time.Time) time.Time { return shiftGrain(at, domain.GrainMonth, -months) }
		earlier.from = back(current.from)
		return earlier, back
	}
	length := current.to.Sub(current.from)
	if current.dateOnly {
		days := int(math.Round(length.Hours() / 24))
		back := func(at time.Time) time.Time { return at.AddDate(0, 0, -days) }
		earlier.from = back(current.from)
		return earlier, back
	}
	back := func(at time.Time) time.Time { return at.Add(-length) }
	earlier.from = back(current.from)
	return earlier, back
}

// withoutTime is the conditions that do not read the time column: the period is replaced, not
// narrowed, and a `last 7 days` left in place would narrow last year's week to nothing.
func withoutTime(conditions []panelCondition, field string) []panelCondition {
	out := make([]panelCondition, 0, len(conditions))
	for _, one := range conditions {
		if strings.TrimSpace(one.Field) == field && one.Op != "weekday" {
			continue
		}
		out = append(out, one)
	}
	return out
}

func spanConditions(field string, s span) []panelCondition {
	boundary := func(at time.Time, op string, clock bool) panelCondition {
		value := at.Format(time.RFC3339Nano)
		if s.dateOnly && at.Format(time.TimeOnly) == "00:00:00" && at.Nanosecond() == 0 {
			value = at.Format(time.DateOnly)
		}
		out := panelCondition{Field: field, Op: op, Values: []string{value}}
		if clock {
			out.clock = &at
		}
		return out
	}
	fromOp, toOp := domain.OpGte, domain.OpLt
	if s.fromExclusive {
		fromOp = domain.OpGt
	}
	if s.toInclusive {
		toOp = domain.OpLte
	}
	return []panelCondition{
		boundary(s.from, fromOp, s.fromClock),
		boundary(s.to, toOp, s.toClock),
	}
}

// align lines the rows of the period before up with the current rows: same keys, and — for a panel
// grouped by time — the bucket the current one is compared with.
func align(current, previous *domain.QueryResult, keys []string, timeKey string,
	back func(time.Time) time.Time, loc *time.Location, storage queryplan.Moment) [][]any {
	if current == nil {
		return nil
	}
	out := make([][]any, len(current.Rows))
	if previous == nil {
		return out
	}
	index := func(result *domain.QueryResult, name string) int {
		for at, column := range result.Columns {
			if column == name {
				return at
			}
		}
		return -1
	}
	keyOf := func(result *domain.QueryResult, row []any, shift bool) (string, bool) {
		parts := make([]string, 0, len(keys)+1)
		for _, name := range keys {
			if name == timeKey {
				continue
			}
			at := index(result, name)
			if at < 0 || at >= len(row) {
				return "", false
			}
			if row[at] == nil {
				parts = append(parts, "-")
			} else {
				value := fmt.Sprint(row[at])
				parts = append(parts, strconv.Itoa(len(value))+":"+value)
			}
		}
		if timeKey != "" {
			at := index(result, timeKey)
			if at < 0 || at >= len(row) {
				return "", false
			}
			moment, ok := readBucketMoment(row[at], loc, storage)
			if !ok {
				return "", false
			}
			if shift {
				moment = back(moment)
			}
			parts = append(parts, moment.Format(time.RFC3339Nano))
		}
		return strings.Join(parts, "\x00"), true
	}
	byKey := map[string][]any{}
	for _, row := range previous.Rows {
		if key, ok := keyOf(previous, row, false); ok {
			if _, seen := byKey[key]; !seen {
				byKey[key] = row
			}
		}
	}
	// The previous answer's columns are read by name, so a row is handed back in the current
	// answer's column order.
	for at, row := range current.Rows {
		key, ok := keyOf(current, row, true)
		if !ok {
			continue
		}
		found, ok := byKey[key]
		if !ok {
			continue
		}
		ordered := make([]any, len(current.Columns))
		for column, name := range current.Columns {
			if source := index(previous, name); source >= 0 && source < len(found) {
				ordered[column] = found[source]
			}
		}
		out[at] = ordered
	}
	return out
}

func panelConditions(own []domain.DashboardPanelFilter, given []panelCondition) []panelCondition {
	bounds := make([]panelCondition, 0, len(own)+len(given))
	for _, one := range own {
		bounds = append(bounds, panelCondition{Field: one.Field, Op: one.Op, Values: one.Values})
	}
	return append(bounds, given...)
}

func (s *Service) compareStructuredPanel(ctx context.Context, actor *domain.User, groupID string,
	panel structuredPanelQuery, conditions []panelCondition, spec compareSpec, now time.Time) (*compareResult, error) {
	ctx = data.WithDataDefinitionSnapshot(ctx)
	bounds := panelConditions(panel.Filters, conditions)
	field := strings.TrimSpace(spec.TimeField)
	zone := panel.TimeZone
	var storage queryplan.Moment
	if field != "" {
		decl, err := s.declarations.Describe(ctx, actor, panel.Dataset, groupID)
		if err != nil {
			return nil, err
		}
		if column, _, ok := filterableField(decl, field); ok {
			storage = queryplan.MomentOf(column)
			storage.Zone = column.TimeZone()
			storage.Target = panel.TimeZone
			if zone == "" {
				zone = storage.Zone
			}
		}
	}
	return comparePeriods(spec, zone, bounds, now, storage, func(period *span, earlier *comparisonRows) (*domain.QueryResult, error) {
		if earlier == nil {
			// The primary answer is the panel as saved, including open ends and native SQL clocks.
			return s.queryStructuredPanel(ctx, actor, groupID, panel, conditions)
		}
		window := append(withoutTime(bounds, field), spanConditions(field, *period)...)
		periodPanel := panel
		periodPanel.Filters = nil
		periodPanel.baseline = earlier
		return s.queryStructuredPanel(ctx, actor, groupID, periodPanel, window)
	})
}

// comparePeriods calculates and aligns the periods. Its reader receives nil for an unbounded read
// and can choose how to execute the current period separately from shifted periods.
func comparePeriods(spec compareSpec, timezone string, bounds []panelCondition, now time.Time, storage queryplan.Moment,
	query func(period *span, earlier *comparisonRows) (*domain.QueryResult, error)) (*compareResult, error) {
	loc := time.UTC
	if zone := strings.TrimSpace(timezone); zone != "" {
		if found, err := time.LoadLocation(zone); err == nil {
			loc = found
		}
	}
	now = now.In(loc)
	plain := func(reason string) (*compareResult, error) {
		result, err := query(nil, nil)
		if err != nil {
			return nil, err
		}
		return &compareResult{Current: result, Unavailable: reason}, nil
	}

	field := strings.TrimSpace(spec.TimeField)
	if field == "" {
		return plain("time")
	}
	kinds := make([]string, 0, 2)
	for _, kind := range spec.Kinds {
		if (kind == compareYoY || kind == comparePrevious) && !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	if len(kinds) == 0 {
		return plain("kind")
	}
	current, ok := currentSpan(bounds, field, now, loc, storage)
	if !ok {
		return plain("range")
	}

	grain := strings.TrimSpace(spec.Grain)
	if grain == "" {
		grain = "day"
	}
	timeKey := strings.TrimSpace(spec.TimeKey)
	grouped := timeKey != ""
	if spec.Offset != nil && slices.Contains(kinds, comparePrevious) && !spec.Offset.valid(grain, grouped) {
		return plain("offset")
	}

	answer, err := query(&current, nil)
	if err != nil {
		return nil, err
	}
	result := &compareResult{
		Current:  answer,
		Periods:  map[string]comparePeriod{"current": current.period()},
		Previous: map[string][][]any{},
	}
	keys := spec.Keys
	if keys == nil {
		keys = inferKeys(answer, timeKey)
	}
	for _, kind := range kinds {
		earlier, back := previousSpan(current, kind, grain, grouped)
		if offset := spec.Offset; kind == comparePrevious && offset != nil {
			back = func(at time.Time) time.Time { return shiftGrain(at, offset.Unit, -offset.Count) }
			earlier = current.shifted(offset.Unit, back)
		}
		result.Periods[kind] = earlier.period()
		if answer == nil || len(answer.Rows) == 0 {
			result.Previous[kind] = [][]any{}
			continue
		}
		match := &comparisonRows{current: answer, keys: keys, timeKey: timeKey, back: back, loc: loc, storage: storage}
		before, err := query(&earlier, match)
		if err != nil {
			return nil, err
		}
		rows := align(answer, before, keys, timeKey, back, loc, storage)
		if match.incomplete(before, rows) {
			return &compareResult{Current: answer, Unavailable: "limit"}, nil
		}
		result.Previous[kind] = rows
	}
	return result, nil
}

// inferKeys is what names a row of an answer nobody described: every column whose values are not
// numbers, apart from the time bucket. A statement that did not say what its dimensions are is read
// the way a person would read its rows.
func inferKeys(answer *domain.QueryResult, timeKey string) []string {
	if answer == nil {
		return nil
	}
	keys := []string{}
	for at, name := range answer.Columns {
		if name == timeKey {
			continue
		}
		numeric := true
		seen := false
		for _, row := range answer.Rows {
			if at >= len(row) || row[at] == nil {
				continue
			}
			seen = true
			switch typed := row[at].(type) {
			case int, int32, int64, float32, float64:
				continue
			case string:
				if _, err := strconv.ParseFloat(strings.TrimSpace(typed), 64); err == nil {
					continue
				}
			}
			numeric = false
			break
		}
		if seen && !numeric {
			keys = append(keys, name)
		}
	}
	return keys
}
