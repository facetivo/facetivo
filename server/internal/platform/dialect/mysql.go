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
			return sliced(expression, at.Layout, grain)
		case datasource.TypeNumber:
			divisor, ok := divisorOf(at.EpochUnit)
			if !ok {
				return "", false
			}
			return mysqlTrunc("from_unixtime("+expression+" / "+divisor+")", grain)
		}
		return mysqlTrunc(expression, grain)
	},
	Literal: mysqlLiteral,
	Compare: standardCompare,
	Quote:   quoteBacktick,
	Call:    mysqlCall,
}

// mysqlCall covers what MySQL does not have: a percentile (an average is not one) and a collection
// type (a set of members is rows, and rows are `exists`). Everything else is the standard spelling.
func mysqlCall(name string, args, types []string) (string, bool) {
	switch name {
	case "percentile", "array_contains", "bitmap_union", "bitmap_and", "bitmap_or",
		"bitmap_andnot", "bitmap_xor", "bitmap_count", "bitmap_contains", "hll_union", "hll_cardinality":
		return "", false
	}
	return standardCall(name, args)
}
