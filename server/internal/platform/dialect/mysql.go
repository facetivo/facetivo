package dialect

import (
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// mysql has no `date_trunc`, so each grain is composed from `date_format` and the answer is text
// where the standard round answers a timestamp. Quarter is absent on purpose: writing it means
// assembling a year, a quarter and a padded month, and a bucket that is one character wrong is a
// bucket nobody notices.
func mysqlTrunc(expression, grain string) (string, bool) {
	switch grain {
	case domain.GrainSecond:
		return "date_format(" + expression + ", '%Y-%m-%d %H:%i:%s')", true
	case domain.GrainMinute:
		return "date_format(" + expression + ", '%Y-%m-%d %H:%i')", true
	case domain.GrainHour:
		return "date_format(" + expression + ", '%Y-%m-%d %H:00:00')", true
	case domain.GrainDay:
		return "date(" + expression + ")", true
	case domain.GrainWeek:
		// Monday, as ISO counts it: back up from the weekday this date falls on.
		return "date_sub(date(" + expression + "), interval weekday(" + expression + ") day)", true
	case domain.GrainMonth:
		return "date_format(" + expression + ", '%Y-%m-01')", true
	case domain.GrainYear:
		return "date_format(" + expression + ", '%Y-01-01')", true
	}
	return "", false
}

var mysql = Dialect{
	Name: "mysql",
	Round: func(expression string, at Moment, grain string) (string, bool) {
		switch at.DataType {
		case datasource.TypeText:
			if at.Target != "" {
				return "", false
			}
			return sliced(expression, at.Layout, grain)
		case datasource.TypeNumber:
			if at.Layout != "" {
				return roundCalendarNumber(expression, "mysql", at, grain, mysqlTrunc)
			}
			moment, ok := epochMoment(expression, "mysql", at)
			if !ok {
				return "", false
			}
			return mysqlTrunc(moment, grain)
		}
		moment, ok := inZone(expression, "mysql", at)
		if !ok {
			return "", false
		}
		return mysqlTrunc(moment, grain)
	},
	Literal: mysqlLiteral,
	Compare: standardCompare,
	Zone:    mysqlZone,

	Quote: quoteBacktick,
	Call:  mysqlCall,
}

// mysqlCall covers what MySQL does not have: a percentile (an average is not one) and a collection
// type (a set of members is rows, and rows are `exists`). Everything else is the standard spelling.
func mysqlCall(name string, args, types []string) (string, bool) {
	switch name {
	case "text_contains":
		return textContains("instr", args)
	case "length":
		if len(args) != 1 {
			return "", false
		}
		return "char_length(" + args[0] + ")", true
	case "trunc":
		// This family has no one-argument trunc: `truncate(x, 0)` is the same question.
		switch len(args) {
		case 1:
			return "truncate(" + args[0] + ", 0)", true
		case 2:
			return "truncate(" + args[0] + ", " + args[1] + ")", true
		}
		return "", false
	case "percentile", "array_contains", "bitmap_union", "bitmap_and", "bitmap_or",
		"bitmap_andnot", "bitmap_xor", "bitmap_count", "bitmap_contains", "bitmap_intersects",
		"bitmap_intersect_count", "hll_union", "hll_cardinality":
		return "", false
	}
	if sql, ok := mysqlTimeCall(name, args); ok {
		return sql, true
	}
	return standardCall(name, args)
}

// mysqlTimeCall is the date vocabulary MySQL and the StarRocks family share: a unit after `interval`,
// and `timestampdiff` for the distance between two moments.
func mysqlTimeCall(name string, args []string) (string, bool) {
	switch name {
	case "date_add", "date_sub":
		if len(args) != 3 {
			return "", false
		}
		return name + "(" + args[2] + ", interval " + args[1] + " " + args[0] + ")", true
	case "date_diff":
		if len(args) != 3 {
			return "", false
		}
		switch args[0] {
		case "day":
			return "datediff(" + args[2] + ", " + args[1] + ")", true
		case "week":
			return "floor(datediff(" + args[2] + ", " + args[1] + ") / 7)", true
		}
		return "timestampdiff(" + args[0] + ", " + args[1] + ", " + args[2] + ")", true
	case "to_date":
		if len(args) != 1 {
			return "", false
		}
		return "date(" + args[0] + ")", true
	}
	return "", false
}
