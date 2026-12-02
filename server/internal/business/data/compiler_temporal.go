package data

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
)

// analyzeAtZone reads `at_time_zone('Asia/Shanghai', ordered_on)`: the same moment as a wall clock
// reading in another zone. The two kinds of time move in opposite directions, and the column's type
// is what says which one this is: an instant is one moment shown differently, and a reading has to
// be placed in the clock it came from before it can be shown in the new one.
func (r *resolver) analyzeAtZone(e domain.Expr, path string, inside bool) (expression, bool) {
	if len(e.Args) != 2 {
		return r.error(path, "at_time_zone takes a zone and a time")
	}
	zone := e.Args[0]
	if zone.Kind != domain.ExprLiteral || zone.Type != datasource.TypeText || strings.TrimSpace(zone.Value) == "" {
		return r.error(path, "the first argument of at_time_zone is a zone written as text: "+
			"'UTC', 'Asia/Shanghai', 'Etc/GMT+8'")
	}
	value, ok := r.timeValue(e.Args[1], path+".args[1]", inside)
	if !ok {
		return expression{}, false
	}
	// A calendar day and a time of day have no clock to move — the same day is the same day
	// wherever it is read — so a conversion of either is the value itself.
	if value.moment.DataType == datasource.TypeDate || value.moment.DataType == datasource.TypeTime {
		return value, true
	}
	sql, ok := r.dialect.Zone(value.sql, value.moment, zone.Value)
	if !ok {
		return r.error(path, "this database cannot read that time in "+zone.Value)
	}
	// What comes back is that reading, in that zone: a wall time, whichever of the two went in.
	out := value
	out.sql, out.returns, out.countable, out.precedence = sql, datasource.TypeDateTime, false, 100
	out.moment = dialect.Moment{DataType: datasource.TypeDateTime, Zone: zone.Value}
	return out, true
}

// grainWord is the grain an argument names. Every date operation here takes it the same way — as the
// first argument, written as text — so a statement never has to say what a `2` means.
func (r *resolver) grainWord(arg domain.Expr, path, what string) (string, bool) {
	if arg.Kind != domain.ExprLiteral || arg.Type != datasource.TypeText || !domain.IsGrain(arg.Value) {
		r.error(path, "the first argument of "+what+" is a grain written as text: one of "+
			strings.Join(domain.Grains(), ", "))
		return "", false
	}
	return arg.Value, true
}

// timeValue analyzes an argument that has to be a moment, and says so if it is not.
func (r *resolver) timeValue(arg domain.Expr, path string, inside bool) (expression, bool) {
	value, ok := r.analyze(arg, path, inside)
	if !ok {
		return expression{}, false
	}
	if value.returns != datasource.TypeDate && value.returns != datasource.TypeDateTime &&
		value.returns != datasource.TypeInstant {
		return r.error(path, fmt.Sprintf("%q is not a time", value.returns))
	}
	return value, true
}

// analyzeShift reads `date_add('day', 7, ordered_on)` and its subtraction: a time moved by a count of
// grains. The grain is the platform's own vocabulary, so no statement has to say what a bare number
// counts.
func (r *resolver) analyzeShift(e domain.Expr, path string, inside bool) (expression, bool) {
	fn := strings.ToLower(strings.TrimSpace(e.Fn))
	if len(e.Args) != 3 {
		return r.error(path, fn+" takes a grain, a count and a time")
	}
	unit, ok := r.grainWord(e.Args[0], path+".args[0]", fn)
	if !ok {
		return expression{}, false
	}
	amount, ok := r.analyze(e.Args[1], path+".args[1]", inside)
	if !ok {
		return expression{}, false
	}
	if amount.returns != datasource.TypeNumber {
		return r.error(path+".args[1]", "the count is a number")
	}
	value, ok := r.timeValue(e.Args[2], path+".args[2]", inside)
	if !ok {
		return expression{}, false
	}
	// The statement's own clock, moved by a fixed amount, is still a constant — and one constant is
	// worth more than an expression: an engine folds it at plan time, and a partition column compared
	// with it can be pruned. Left as arithmetic, a bare literal is `unknown` to PostgreSQL and
	// `'2026-11-09' - interval` is read as an interval.
	if value.fixed && r.momentOn != nil {
		if moved, ok := movedMoment(value.at, fn, unit, e.Args[1]); ok {
			if literal, ok := momentLiteral(moved, *r.momentOn); ok {
				out := value
				out.sql, out.countable, out.precedence, out.at = literal, false, 100, moved
				return out, true
			}
		}
	}
	sql, ok := r.dialect.Call(fn, []string{unit, operand(amount, 50, false), value.sql}, nil)
	if !ok {
		return r.error(path, "this database cannot move a time by the "+unit)
	}
	out := combine(amount, value)
	out.sql, out.returns, out.moment = sql, value.returns, value.moment
	return out, true
}

// analyzeDiff reads `date_diff('day', started_at, ended_at)`: how many of a fixed grain lie between
// two moments. Months and years are not fixed — a month is 28 to 31 days — so a difference in them is
// refused rather than answered with a number that looks like the others and is not.
func (r *resolver) analyzeDiff(e domain.Expr, path string, inside bool) (expression, bool) {
	if len(e.Args) != 3 {
		return r.error(path, "date_diff takes a grain and two times")
	}
	unit, ok := r.grainWord(e.Args[0], path+".args[0]", "date_diff")
	if !ok {
		return expression{}, false
	}
	switch unit {
	case domain.GrainMonth, domain.GrainQuarter, domain.GrainYear:
		return r.error(path, "a "+unit+" is not a fixed number of days: ask for the difference in "+
			"days and read the time at the "+unit+" instead")
	}
	from, ok := r.timeValue(e.Args[1], path+".args[1]", inside)
	if !ok {
		return expression{}, false
	}
	to, ok := r.timeValue(e.Args[2], path+".args[2]", inside)
	if !ok {
		return expression{}, false
	}
	sql, ok := r.dialect.Call("date_diff", []string{unit, from.sql, to.sql}, nil)
	if !ok {
		return r.error(path, "this database cannot tell the "+unit+" between two times")
	}
	out := combine(from, to)
	out.sql, out.returns = sql, datasource.TypeNumber
	return out, true
}

// analyzeToDate reads `to_date(<time>)`: the day a moment falls on, without a clock.
func (r *resolver) analyzeToDate(e domain.Expr, path string, inside bool) (expression, bool) {
	if len(e.Args) != 1 {
		return r.error(path, "to_date takes one time")
	}
	value, ok := r.timeValue(e.Args[0], path+".args[0]", inside)
	if !ok {
		return expression{}, false
	}
	sql, ok := r.dialect.Call("to_date", []string{value.sql}, nil)
	if !ok {
		return r.error(path, "this database has no way to take the day of a time")
	}
	out := value
	out.sql, out.returns, out.countable, out.precedence = sql, datasource.TypeDate, false, 100
	return out, true
}

// analyzeGrain reads `date_trunc('day', <value>)` when the value is not a bare column — the clock,
// or a time the statement computed. A column carries its own grain (the parser puts it there); this
// is the same operation over something that has no declaration to consult, so the engine's word for
// the bucket is what is left to decide.
func (r *resolver) analyzeGrain(e domain.Expr, path string, inside bool) (expression, bool) {
	if r.dialect.Round == nil {
		return r.error(path, "time bucketing requires a database connection")
	}
	if len(e.Args) != 2 {
		return r.error(path, "date_trunc takes a grain and a value")
	}
	unit := e.Args[0]
	if unit.Kind != domain.ExprLiteral || unit.Type != datasource.TypeText || !domain.IsGrain(unit.Value) {
		return r.error(path, "the first argument of date_trunc is a grain written as text: one of "+strings.Join(domain.Grains(), ", "))
	}
	value, ok := r.analyze(e.Args[1], path+".args[1]", inside)
	if !ok {
		return expression{}, false
	}
	if value.field != nil {
		column := value.field.column
		if !column.Temporal || !grainFits(column, unit.Value) {
			return r.error(path, "this declared field is not a time that can be read at that grain")
		}
	} else {
		switch value.returns {
		case datasource.TypeDate, datasource.TypeDateTime, datasource.TypeInstant:
		case datasource.TypeText:
			// A text moment is sliced by the layout its declaration gives it, and a value that is not a
			// column has no declaration here.
			return r.error(path, "a text value has no layout to read at a grain: give the column the "+
				"grain instead, or hold the moment as a time")
		case datasource.TypeNumber:
			return r.error(path, "a number carries no unit here, so it cannot be read at a grain")
		default:
			return r.error(path, fmt.Sprintf("%q is not a time", value.returns))
		}
	}
	at := value.moment
	if at.DataType == "" {
		at.DataType = value.returns
	}
	sql, ok := r.dialect.Round(value.sql, at, unit.Value)
	if !ok {
		return r.error(path, "this database cannot read that value by the "+unit.Value)
	}
	out := value
	out.sql, out.countable, out.precedence, out.field = sql, false, 100, nil
	if out.returns != datasource.TypeText {
		// A bucket is a reading of the clock it was cut in — the target zone when one was named, the
		// value's own otherwise — and it is a timestamp: a day gains the hours it did not have, and
		// an epoch gains a date.
		held := at.Zone
		if at.Target != "" {
			held = at.Target
		}
		out.returns, out.moment = datasource.TypeDateTime, dialect.Moment{DataType: datasource.TypeDateTime, Zone: held}
	}
	return out, true
}

// movedMoment moves a moment by a fixed amount — the whole arithmetic a window does. It is Go's
// calendar rather than the engine's so that the answer is the same everywhere: a month is a month,
// not thirty days.
func movedMoment(when time.Time, fn, unit string, count domain.Expr) (time.Time, bool) {
	if count.Kind != domain.ExprLiteral || count.Type != datasource.TypeNumber {
		return time.Time{}, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(count.Value))
	if err != nil || n < 0 || n > 100000 {
		return time.Time{}, false
	}
	if fn == "date_sub" {
		n = -n
	}
	switch unit {
	case "second":
		return when.Add(time.Duration(n) * time.Second), true
	case "minute":
		return when.Add(time.Duration(n) * time.Minute), true
	case "hour":
		return when.Add(time.Duration(n) * time.Hour), true
	case "day":
		return when.AddDate(0, 0, n), true
	case "week":
		return when.AddDate(0, 0, 7*n), true
	case "month":
		return when.AddDate(0, n, 0), true
	case "quarter":
		return when.AddDate(0, 3*n, 0), true
	case "year":
		return when.AddDate(0, 12*n, 0), true
	}
	return time.Time{}, false
}

// momentLiteral writes the moment a statement runs at as a constant of the column's own kind, in the
// column's own clock.
//
// A bare `now()` is exact, but no optimizer can fold it into a constant, and a partition column
// compared against it cannot be pruned. A literal can — but only when the column says which clock
// its values are: without one there is no wall clock to write, and a literal guessed in the wrong
// zone is a boundary that is hours off. So a column that has not declared a zone keeps `now()`.
func momentLiteral(when time.Time, at dialect.Moment) (string, bool) {
	if at.Zone == "" {
		return "", false
	}
	loc, err := time.LoadLocation(at.Zone)
	if err != nil {
		return "", false
	}
	switch at.DataType {
	case datasource.TypeDate, datasource.TypeDateTime, datasource.TypeText, datasource.TypeNumber:
		return dialect.Instant(when, at, loc)
	}
	// An instant carries its own zone in the value, so `now()` is already unambiguous there, and an
	// offset literal is read differently by the engines that have one.
	return "", false
}
