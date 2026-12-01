package dashboards

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Year-on-year and period-on-period are computed here, not stored anywhere.
//
// A reader asks "how does this compare with last week" and should not have to have built a column
// for it first. The answer is the same question asked twice: once over the period the board is
// showing, once over the period before it. Nothing about the question changes but the span of
// time it reads — the select, the grouping, the conditions and the permission checks are the
// panel's own, and both statements go through the same door every panel goes through.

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
}

type panelCompareBody struct {
	Panel      domain.DashboardPanel `json:"panel"`
	GroupID    string                `json:"groupId"`
	Conditions []panelCondition      `json:"conditions,omitempty"`
	Compare    compareSpec           `json:"compare"`
}

// comparePeriod is a half-open span: From is included, To is not.
type comparePeriod struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// compareResult is the answer for the period on the board, and for each comparison the rows of
// the period before it, lined up with the current rows one for one. A row with nothing to compare
// with is null rather than a row of zeros: zero is a statement the earlier period never made.
type compareResult struct {
	Current  *domain.QueryResult      `json:"current"`
	Periods  map[string]comparePeriod `json:"periods,omitempty"`
	Previous map[string][][]any       `json:"previous,omitempty"`
	// Unavailable says why there is nothing to compare: `time` when the panel names no time
	// column, `range` when nothing on the board or the panel bounds the period.
	Unavailable string `json:"unavailable,omitempty"`
}

// span is a resolved period, with how it was written: a period of whole days is written back as
// days, and a moment as a moment, so a date column is compared with dates.
type span struct {
	from, to time.Time
	dateOnly bool
}

func (s span) period() comparePeriod {
	return comparePeriod{From: writeMoment(s.from, s.dateOnly), To: writeMoment(s.to, s.dateOnly)}
}

func writeMoment(at time.Time, dateOnly bool) string {
	if dateOnly {
		return at.Format("2006-01-02")
	}
	return at.Format("2006-01-02 15:04:05")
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

// currentSpan reads the period the panel is showing off the conditions on its time column: a
// board's date filter, a panel's own span, a moving `last` window. The two ends are read
// independently and the result is half-open, whatever the conditions wrote.
func currentSpan(conditions []panelCondition, field string, now time.Time, loc *time.Location) (span, bool) {
	var out span
	var hasFrom, hasTo bool
	step := func(at time.Time, dateOnly bool) time.Time {
		if dateOnly {
			return at.AddDate(0, 0, 1)
		}
		return at.Add(time.Second)
	}
	for _, one := range conditions {
		if strings.TrimSpace(one.Field) != field || len(one.Values) == 0 {
			continue
		}
		if one.Op == "last" {
			unit, count, ok := movedBy(one.Values[0])
			if !ok {
				continue
			}
			out.from, hasFrom = moveBack(now, unit, count), true
			out.to, hasTo = now, true
			out.dateOnly = false
			continue
		}
		first, dateOnly, ok := readMoment(one.Values[0], loc)
		if !ok {
			continue
		}
		switch one.Op {
		case domain.OpGte:
			out.from, hasFrom, out.dateOnly = first, true, dateOnly
		case domain.OpGt:
			out.from, hasFrom, out.dateOnly = step(first, dateOnly), true, dateOnly
		case domain.OpLt:
			out.to, hasTo = first, true
			out.dateOnly = out.dateOnly || (dateOnly && !hasFrom)
		case domain.OpLte:
			out.to, hasTo = step(first, dateOnly), true
		case "range":
			out.from, hasFrom, out.dateOnly = first, true, dateOnly
			if len(one.Values) > 1 {
				if last, lastDateOnly, ok := readMoment(one.Values[1], loc); ok {
					// `between` includes its upper end; the span written back does not.
					out.to, hasTo = step(last, lastDateOnly), true
				}
			}
		case "", domain.OpEq:
			out.from, hasFrom, out.dateOnly = first, true, dateOnly
			out.to, hasTo = step(first, dateOnly), true
		}
	}
	if !hasFrom {
		return span{}, false
	}
	if !hasTo {
		// A span with no end runs to the end of today: "since the first" means up to now.
		if out.dateOnly {
			day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
			out.to = day.AddDate(0, 0, 1)
		} else {
			out.to = now
		}
	}
	if !out.to.After(out.from) {
		return span{}, false
	}
	return out, true
}

func moveBack(now time.Time, unit string, count int) time.Time {
	switch unit {
	case "hour":
		return now.Add(-time.Duration(count) * time.Hour)
	case "week":
		return now.AddDate(0, 0, -7*count)
	case "month":
		return now.AddDate(0, -count, 0)
	}
	return now.AddDate(0, 0, -count)
}

// shiftGrain moves a moment by whole buckets of a grain. A week is seven days and a quarter is
// three months, so a bucket lands on the bucket it is compared with.
func shiftGrain(at time.Time, grain string, count int) time.Time {
	switch grain {
	case "hour":
		return at.Add(time.Duration(count) * time.Hour)
	case "week":
		return at.AddDate(0, 0, 7*count)
	case "month":
		return addMonths(at, count)
	case "quarter":
		return addMonths(at, 3*count)
	case "year":
		return addMonths(at, 12*count)
	}
	return at.AddDate(0, 0, count)
}

// addMonths moves a moment by calendar months and keeps it in the month it lands in: the 31st of
// March a month back is the last day of February, not the 3rd of March, and the 29th of February
// a year back is the 28th. `AddDate` normalises an overflowing day into the month after.
func addMonths(at time.Time, months int) time.Time {
	year, month, day := at.Date()
	first := time.Date(year, month, 1, at.Hour(), at.Minute(), at.Second(), at.Nanosecond(), at.Location())
	landed := first.AddDate(0, months, 0)
	last := landed.AddDate(0, 1, -1).Day()
	if day > last {
		day = last
	}
	return landed.AddDate(0, 0, day-1)
}

// yearBack moves a moment a year back. A week is compared with the same weekday a year ago — 52
// weeks back — so a Monday is lined up with a Monday rather than with whatever day the date fell
// on last year. A leap day is compared with the 28th of February.
func yearBack(at time.Time, grain string) time.Time {
	if grain == "week" {
		return at.AddDate(0, 0, -364)
	}
	return addMonths(at, -12)
}

// wholeMonths is how many calendar months a span covers, when it starts and ends on the first of a
// month. A month is compared with the month before, not with the 30 days before.
func wholeMonths(s span) (int, bool) {
	startOfMonth := func(at time.Time) bool {
		return at.Day() == 1 && at.Hour() == 0 && at.Minute() == 0 && at.Second() == 0
	}
	if !startOfMonth(s.from) || !startOfMonth(s.to) {
		return 0, false
	}
	months := (s.to.Year()-s.from.Year())*12 + int(s.to.Month()) - int(s.from.Month())
	return months, months > 0
}

// previousSpan is the period a kind of comparison reads, and the shift that lines a bucket of the
// current period up with its bucket in that period.
func previousSpan(current span, kind, grain string, grouped bool) (span, func(time.Time) time.Time) {
	switch kind {
	case compareYoY:
		back := func(at time.Time) time.Time { return yearBack(at, grain) }
		return span{from: back(current.from), to: back(current.to), dateOnly: current.dateOnly}, back
	}
	// Period on period. A panel grouped by time compares each bucket with the bucket before it, so
	// the period moves back one bucket; a panel that folds the period into one row compares the
	// whole period with the one of the same length right before it.
	if grouped {
		back := func(at time.Time) time.Time { return shiftGrain(at, grain, -1) }
		return span{from: back(current.from), to: back(current.to), dateOnly: current.dateOnly}, back
	}
	if months, ok := wholeMonths(current); ok {
		back := func(at time.Time) time.Time { return addMonths(at, -months) }
		return span{from: back(current.from), to: current.from, dateOnly: current.dateOnly}, back
	}
	length := current.to.Sub(current.from)
	if current.dateOnly {
		days := int(math.Round(length.Hours() / 24))
		back := func(at time.Time) time.Time { return at.AddDate(0, 0, -days) }
		return span{from: back(current.from), to: current.from, dateOnly: true}, back
	}
	back := func(at time.Time) time.Time { return at.Add(-length) }
	return span{from: back(current.from), to: current.from}, back
}

// withoutTime is the conditions that do not read the time column: the period is replaced, not
// narrowed, and a `last 7 days` left in place would narrow last year's week to nothing.
func withoutTime(conditions []panelCondition, field string) []panelCondition {
	out := make([]panelCondition, 0, len(conditions))
	for _, one := range conditions {
		if strings.TrimSpace(one.Field) == field {
			continue
		}
		out = append(out, one)
	}
	return out
}

func spanConditions(field string, s span) []panelCondition {
	period := s.period()
	return []panelCondition{
		{Field: field, Op: domain.OpGte, Values: []string{period.From}},
		{Field: field, Op: domain.OpLt, Values: []string{period.To}},
	}
}

// wrapStatement narrows a statement by a column of its own answer. The statement is not rewritten
// — it is the panel's, and reading it back into a tree would be a second opinion about it — so the
// period is a condition on the rows it returns.
func wrapStatement(statement, field string, s span) string {
	inner := strings.TrimRight(strings.TrimSpace(statement), "; \n\t")
	period := s.period()
	column := `"answer".` + quoteIdent(field)
	return "SELECT * FROM (" + inner + ") AS \"answer\" WHERE " +
		column + " >= " + quoteText(period.From) + " AND " + column + " < " + quoteText(period.To)
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func quoteText(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// align lines the rows of the period before up with the current rows: same keys, and — for a panel
// grouped by time — the bucket the current one is compared with.
func align(current, previous *domain.QueryResult, keys []string, timeKey string,
	back func(time.Time) time.Time, loc *time.Location) [][]any {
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
			parts = append(parts, fmt.Sprint(row[at]))
		}
		if timeKey != "" {
			at := index(result, timeKey)
			if at < 0 || at >= len(row) {
				return "", false
			}
			moment, _, ok := readMoment(row[at], loc)
			if !ok {
				return "", false
			}
			if shift {
				moment = back(moment)
			}
			parts = append(parts, moment.Format(time.RFC3339))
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

// statementError is a panel that could not be written as a statement: a column its dataset does not
// have, a question that selects nothing. It is the panel's mistake and is said as one.
type statementError struct{ err error }

func (e *statementError) Error() string { return e.err.Error() }
func (e *statementError) Unwrap() error { return e.err }

// statementFor writes the panel for one period: its own question with the period's two bounds in
// place of whatever bounded the time column before.
func (s *Service) statementFor(ctx context.Context, actor *domain.User, body panelCompareBody,
	period *span) (string, error) {
	field := strings.TrimSpace(body.Compare.TimeField)
	if strings.TrimSpace(body.Panel.SQL) != "" {
		if period == nil {
			return body.Panel.SQL, nil
		}
		return wrapStatement(body.Panel.SQL, field, *period), nil
	}
	panel := body.Panel
	conditions := body.Conditions
	if period != nil {
		own := make([]domain.DashboardPanelFilter, 0, len(panel.Filters))
		for _, one := range panel.Filters {
			if strings.TrimSpace(one.Field) != field {
				own = append(own, one)
			}
		}
		panel.Filters = own
		conditions = append(withoutTime(conditions, field), spanConditions(field, *period)...)
	}
	statement, err := s.panelStatement(ctx, actor, strings.TrimSpace(body.GroupID), panel, conditions)
	if err != nil {
		var apiError *httpx.Error
		if errors.As(err, &apiError) {
			return "", err
		}
		return "", &statementError{err: err}
	}
	return statement, nil
}

// ComparePanel answers a panel for the period on the board and for the periods it is compared with.
func (s *Service) ComparePanel(ctx context.Context, actor *domain.User, body panelCompareBody,
	now time.Time) (*compareResult, error) {
	if strings.Contains(body.Panel.SQL, "@") {
		pinned, err := s.declarations.PinDataDefinitions(ctx, actor, strings.TrimSpace(body.GroupID),
			strings.TrimSpace(body.Panel.DomainID), body.Panel.SQL)
		if err != nil {
			return nil, err
		}
		body.Panel.SQL = pinned
	}
	loc := time.UTC
	if zone := strings.TrimSpace(body.Panel.TimeZone); zone != "" {
		if found, err := time.LoadLocation(zone); err == nil {
			loc = found
		}
	}
	now = now.In(loc)
	ask := func(statement string) (*domain.QueryResult, error) {
		return s.declarations.AskSQLInDomain(ctx, actor, strings.TrimSpace(body.GroupID), strings.TrimSpace(body.Panel.DomainID), statement)
	}
	plain := func(reason string) (*compareResult, error) {
		statement, err := s.statementFor(ctx, actor, body, nil)
		if err != nil {
			return nil, err
		}
		result, err := ask(statement)
		if err != nil {
			return nil, err
		}
		return &compareResult{Current: result, Unavailable: reason}, nil
	}

	field := strings.TrimSpace(body.Compare.TimeField)
	if field == "" {
		return plain("time")
	}
	kinds := make([]string, 0, 2)
	for _, kind := range body.Compare.Kinds {
		if kind == compareYoY || kind == comparePrevious {
			kinds = append(kinds, kind)
		}
	}
	if len(kinds) == 0 {
		return plain("kind")
	}
	// The panel's own bound on the time column comes before the board's, the same order a panel is
	// narrowed in.
	bounds := make([]panelCondition, 0, len(body.Panel.Filters)+len(body.Conditions))
	for _, one := range body.Panel.Filters {
		bounds = append(bounds, panelCondition{Field: one.Field, Op: one.Op, Values: one.Values})
	}
	bounds = append(bounds, body.Conditions...)
	current, ok := currentSpan(bounds, field, now, loc)
	if !ok {
		return plain("range")
	}

	grain := strings.TrimSpace(body.Compare.Grain)
	if grain == "" {
		grain = "day"
	}
	timeKey := strings.TrimSpace(body.Compare.TimeKey)
	grouped := timeKey != ""

	statement, err := s.statementFor(ctx, actor, body, &current)
	if err != nil {
		return nil, err
	}
	answer, err := ask(statement)
	if err != nil {
		return nil, err
	}
	result := &compareResult{
		Current:  answer,
		Periods:  map[string]comparePeriod{"current": current.period()},
		Previous: map[string][][]any{},
	}
	keys := body.Compare.Keys
	if keys == nil {
		keys = inferKeys(answer, timeKey)
	}
	for _, kind := range kinds {
		earlier, back := previousSpan(current, kind, grain, grouped)
		statement, err := s.statementFor(ctx, actor, body, &earlier)
		if err != nil {
			return nil, err
		}
		before, err := ask(statement)
		if err != nil {
			return nil, err
		}
		result.Periods[kind] = earlier.period()
		result.Previous[kind] = align(answer, before, keys, timeKey, back, loc)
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
