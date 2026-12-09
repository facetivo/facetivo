package queryplan

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
)

func TemporalLiteralLayout(kind, value string) (string, bool) {
	switch kind {
	case datasource.TypeDate:
		return time.DateOnly, true
	case datasource.TypeDateTime:
		if strings.Contains(value, "T") {
			return time.RFC3339Nano, true
		}
		return time.DateTime, true
	case datasource.TypeTime:
		if strings.Count(value, ":") == 1 {
			return "15:04", true
		}
		return time.TimeOnly, true
	}
	return "", false
}

// EncodeTimeBoundary encodes only a constant. A physical time or partition column stays bare.
func EncodeTimeBoundary(literal Expr, at Moment) (Expr, error) {
	layout, typedTime := TemporalLiteralLayout(literal.Type, literal.Value)
	literal.Op = Literal
	if !typedTime {
		// Quoted calendar digits often come from SQL or a structured filter. Only accept a
		// value in the declared layout and preserve its digits when making it a SQL number.
		value, err := time.Parse(at.Layout, literal.Value)
		_, numeric := querylang.NumberLiteral(literal.Value)
		if err != nil || !numeric || value.Format(at.Layout) != literal.Value {
			return literal, fmt.Errorf("use a typed date or timestamp literal or a number in the stored time layout %q", at.Layout)
		}
		literal.Type = at.DataType
		return literal, nil
	}
	if at.Layout == "" && at.EpochUnit == "" {
		if at.DataType == datasource.TypeText {
			literal.Type = datasource.TypeText
			return literal, nil
		}
		return literal, nil
	}
	if literal.Type == datasource.TypeTime {
		return literal, fmt.Errorf("a time-of-day literal cannot identify a date in a stored time column")
	}
	zone := at.Zone
	loc := time.UTC
	if zone != "" {
		var err error
		loc, err = time.LoadLocation(zone)
		if err != nil {
			return literal, fmt.Errorf("the stored time column has an invalid timezone")
		}
	}
	value, err := time.ParseInLocation(layout, literal.Value, loc)
	if err != nil {
		return literal, fmt.Errorf("the time comparison has an invalid literal")
	}
	literal.Type = at.DataType
	if at.Layout != "" {
		encoded := value.In(loc).Format(at.Layout)
		roundTrip, err := time.ParseInLocation(at.Layout, encoded, loc)
		if err != nil || !roundTrip.Equal(value) {
			return literal, fmt.Errorf("the time boundary cannot be represented in the column's storage format")
		}
		literal.Value = encoded
		return literal, nil
	}
	var precision int
	var epoch int64
	switch at.EpochUnit {
	case "s":
		precision, epoch = int(time.Second), value.Unix()
	case "ms":
		precision, epoch = int(time.Millisecond), value.UnixMilli()
	case "us":
		precision, epoch = int(time.Microsecond), value.UnixMicro()
	case "ns":
		precision, epoch = 1, value.UnixNano()
		if !time.Unix(0, epoch).Equal(value) {
			precision = 0
		}
	}
	if precision == 0 || value.Nanosecond()%precision != 0 {
		return literal, fmt.Errorf("the time boundary cannot be represented in the column's epoch precision")
	}
	literal.Value = strconv.FormatInt(epoch, 10)
	return literal, nil
}

// RewriteTime materializes clock expressions in the storage representation selected by binding.
// Each query and its subqueries share the same clock. The caller owns the bound plan.
func RewriteTime(plan Bound, now time.Time) map[string]string {
	return rewriteTime(now, plan.Walk)
}

// RewriteTimeExpression is the expression-only form used to validate a published measure.
func RewriteTimeExpression(expr *Expr, now time.Time) map[string]string {
	return rewriteTime(now, func(visit func(*Expr)) { visit(expr) })
}

func rewriteTime(now time.Time, roots func(func(*Expr))) map[string]string {
	fields := map[string]string{}
	visited := map[*Expr]bool{}
	rewrite := func(node *Expr) {
		if visited[node] {
			return
		}
		visited[node] = true
		if node.Op == ClockLiteral {
			loc, err := time.LoadLocation(node.Moment.Zone)
			if err != nil {
				fields[node.Failure.Path] = node.Failure.Message
				return
			}
			at := now.In(loc)
			for _, step := range node.ClockSteps {
				at = step.Apply(at)
			}
			kind, value, ok := ClockValue(at, node.Moment)
			if !ok {
				fields[node.Failure.Path] = node.Failure.Message
				return
			}
			*node = Expr{Op: Literal, Type: kind, Value: value, Failure: node.Failure}
		}
	}
	roots(func(node *Expr) { node.Walk(rewrite) })
	return fields
}

// CanEncodeClock reports whether a comparison can express the query clock in the column's format.
func CanEncodeClock(at Moment) bool {
	if at.DataType == datasource.TypeInstant {
		return false
	}
	// Date-only and encoded comparisons use UTC when no zone is supplied.
	// Native wall times with no declared clock keep the database's time expression.
	if at.Zone == "" && at.DataType != datasource.TypeDate && at.Layout == "" && at.EpochUnit == "" {
		return false
	}
	loc, err := time.LoadLocation(at.Zone)
	if err != nil {
		return false
	}
	_, _, ok := ClockValue(time.Date(2000, 1, 1, 0, 0, 0, 0, loc), at)
	return ok
}

func ClockValue(when time.Time, at Moment) (string, string, bool) {
	var value string
	switch at.DataType {
	case datasource.TypeDate:
		value = when.Format(time.DateOnly)
	case datasource.TypeDateTime, datasource.TypeInstant:
		value = when.Format(time.DateTime)
	case datasource.TypeText:
		if at.Layout != "" {
			value = when.Format(at.Layout)
		}
	case datasource.TypeNumber:
		switch {
		case at.Layout != "":
			value = when.Format(at.Layout)
			if _, ok := querylang.NumberLiteral(value); !ok {
				return "", "", false
			}
		case at.EpochUnit == "s":
			value = strconv.FormatInt(when.Unix(), 10)
		case at.EpochUnit == "ms":
			value = strconv.FormatInt(when.UnixMilli(), 10)
		case at.EpochUnit == "us":
			value = strconv.FormatInt(when.UnixMicro(), 10)
		case at.EpochUnit == "ns":
			value = strconv.FormatInt(when.UnixNano(), 10)
		}
	}
	return at.DataType, value, value != ""
}

type ClockStep struct {
	Unit     string
	Count    int
	Truncate bool
}

func (s ClockStep) Apply(at time.Time) time.Time {
	if s.Truncate {
		return truncateClock(at, s.Unit)
	}
	n := s.Count
	switch s.Unit {
	case "second":
		return at.Add(time.Duration(n) * time.Second)
	case "minute":
		return at.Add(time.Duration(n) * time.Minute)
	case "hour":
		return at.Add(time.Duration(n) * time.Hour)
	case "day":
		return at.AddDate(0, 0, n)
	case "week":
		return at.AddDate(0, 0, 7*n)
	case "month":
		return shiftMonths(at, n)
	case "quarter":
		return shiftMonths(at, 3*n)
	case "year":
		return shiftMonths(at, 12*n)
	}
	return at
}

// Shift by calendar months and keep the day within the requested month.
func shiftMonths(at time.Time, months int) time.Time {
	year, month, day := at.Date()
	first := time.Date(year, month, 1, at.Hour(), at.Minute(), at.Second(), at.Nanosecond(), at.Location())
	landed := first.AddDate(0, months, 0)
	last := landed.AddDate(0, 1, -1).Day()
	return landed.AddDate(0, 0, min(day, last)-1)
}

func truncateClock(at time.Time, unit string) time.Time {
	fraction := time.Duration(at.Nanosecond())
	switch unit {
	case "second":
		return at.Add(-fraction)
	case "minute":
		return at.Add(-time.Duration(at.Second())*time.Second - fraction)
	case "hour":
		return at.Add(-time.Duration(at.Minute())*time.Minute - time.Duration(at.Second())*time.Second - fraction)
	}
	year, month, day := at.Date()
	switch unit {
	case "day":
	case "week":
		day -= (int(at.Weekday()) + 6) % 7
	case "month":
		day = 1
	case "quarter":
		month, day = month-(month-1)%3, 1
	case "year":
		month, day = time.January, 1
	default:
		return at
	}
	return time.Date(year, month, day, 0, 0, 0, 0, at.Location())
}
