package dialect

import (
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// chTrunc rounds a moment ClickHouse already holds as one. Rounding is a family of functions rather
// than one with a unit, and the week starts on the day it is told to: 1 is Monday, because 0 would be
// Sunday and a week that starts on the wrong day is a week nobody can compare with anyone else's.
func chTrunc(expression, grain string) (string, bool) {
	switch grain {
	case domain.GrainSecond:
		return "toStartOfSecond(" + expression + ")", true
	case domain.GrainMinute:
		return "toStartOfMinute(" + expression + ")", true
	case domain.GrainHour:
		return "toStartOfHour(" + expression + ")", true
	case domain.GrainDay:
		return "toDate(" + expression + ")", true
	case domain.GrainWeek:
		return "toStartOfWeek(" + expression + ", 1)", true
	case domain.GrainMonth:
		return "toStartOfMonth(" + expression + ")", true
	case domain.GrainQuarter:
		return "toStartOfQuarter(" + expression + ")", true
	case domain.GrainYear:
		return "toStartOfYear(" + expression + ")", true
	}
	return "", false
}

var clickHouse = Dialect{
	Name: "clickhouse",
	Round: func(expression string, at Moment, grain string) (string, bool) {
		switch at.DataType {
		case datasource.TypeText:
			if at.Target != "" {
				return "", false
			}
			return sliced(expression, at.Layout, grain)
		case datasource.TypeNumber:
			if at.Layout != "" {
				return roundCalendarNumber(expression, "clickhouse", at, grain, chTrunc)
			}
			moment, ok := epochMoment(expression, "clickhouse", at)
			if !ok {
				return "", false
			}
			return chTrunc(moment, grain)
		}
		moment, ok := inZone(expression, "clickhouse", at)
		if !ok {
			return "", false
		}
		return chTrunc(moment, grain)
	},
	Literal: binaryStringLiteral,
	Compare: standardCompare,
	Zone:    chZone,

	Quote: quoteDouble,
	Call:  clickHouseCall,
	Unnest: func(array, alias, element string) (string, string) {
		field := quoteDouble(alias + ".__facetivo_unnest." + element)
		return "ARRAY JOIN " + array + " AS " + field, field
	},
	Field: func(base, field string) (string, bool) {
		literal, ok := binaryStringLiteral(datasource.TypeText, field)
		return "tupleElement(" + base + ", " + literal + ")", ok
	},
}

// clickHouseCall translates platform names, preserving bitmap states without HLL approximations.
func clickHouseCall(name string, args, types []string) (string, bool) {
	switch name {
	case "text_contains":
		return textContains("position", args)
	case "length", "sum", "avg", "min", "max":
		if len(args) != 1 {
			return "", false
		}
		if name == "length" {
			return "lengthUTF8(" + args[0] + ")", true
		}
		return name + "OrNull(" + args[0] + ")", true
	case "trunc":
		// ClickHouse rounds toward zero with `truncate`, and its second argument is optional.
		if len(args) == 1 {
			return "truncate(" + args[0] + ")", true
		}
		if len(args) == 2 {
			return "truncate(" + args[0] + ", " + args[1] + ")", true
		}
		return "", false
	case "percentile":
		if len(args) != 2 {
			return "", false
		}
		return "quantileExactInclusiveOrNull(" + args[1] + ")(" + args[0] + ")", true
	case "substr":
		if len(args) != 3 {
			return "", false
		}
		return "substring(" + strings.Join(args, ", ") + ")", true
	case "date_add", "date_sub":
		if len(args) != 3 || chInterval(args[0]) == "" {
			return "", false
		}
		sign := "+"
		if name == "date_sub" {
			sign = "-"
		}
		return "(" + args[2] + ") " + sign + " toInterval" + chInterval(args[0]) + "(" + args[1] + ")", true
	case "date_diff":
		if len(args) != 3 {
			return "", false
		}
		if args[0] == "week" {
			return "floor(dateDiff('day', " + args[1] + ", " + args[2] + ") / 7)", true
		}
		return "dateDiff('" + args[0] + "', " + args[1] + ", " + args[2] + ")", true
	case "to_date":
		if len(args) != 1 {
			return "", false
		}
		return "toDate(" + args[0] + ")", true
	case "bitmap_union":
		if len(args) != 1 {
			return "", false
		}
		// Merge bitmap states into a state, not a cardinality.
		return "groupBitmapMergeState(" + args[0] + ")", true
	case "bitmap_count":
		if len(args) != 1 {
			return "", false
		}
		return "bitmapCardinality(" + args[0] + ")", true
	case "bitmap_intersects", "bitmap_intersect_count":
		if len(args) != 2 {
			return "", false
		}
		// No predicate of its own: the intersection is a set, and a set is asked its size.
		cardinality := "bitmapCardinality(bitmapAnd(" + args[0] + ", " + args[1] + "))"
		if name == "bitmap_intersects" {
			return cardinality + " > 0", true
		}
		return cardinality, true
	case "bitmap_and", "bitmap_or", "bitmap_xor", "bitmap_andnot", "bitmap_contains", "array_contains":
		if len(args) != 2 {
			return "", false
		}
		switch name {
		case "bitmap_and":
			name = "bitmapAnd"
		case "bitmap_or":
			name = "bitmapOr"
		case "bitmap_xor":
			name = "bitmapXor"
		case "bitmap_andnot":
			name = "bitmapAndnot"
		case "bitmap_contains":
			name = "bitmapContains"
		case "array_contains":
			name = "has"
		}
		return name + "(" + strings.Join(args, ", ") + ")", true
	case "hll_union", "hll_cardinality":
		return "", false
	}
	return standardCall(name, args)
}

// chInterval is the word ClickHouse puts after `toInterval`, or empty for a grain that is not one.
// Its intervals are functions rather than a unit after a number, which is the whole difference here.
func chInterval(grain string) string {
	switch grain {
	case "second":
		return "Second"
	case "minute":
		return "Minute"
	case "hour":
		return "Hour"
	case "day":
		return "Day"
	case "week":
		return "Week"
	case "month":
		return "Month"
	case "quarter":
		return "Quarter"
	case "year":
		return "Year"
	}
	return ""
}
