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
			return sliced(expression, at.Layout, grain)
		case datasource.TypeNumber:
			divisor, ok := divisorOf(at.EpochUnit)
			if !ok {
				return "", false
			}
			return chTrunc("toDateTime("+expression+" / "+divisor+")", grain)
		}
		return chTrunc(expression, grain)
	},
	Literal: binaryStringLiteral,
	Compare: standardCompare,
	Quote:   quoteDouble,
	Call:    clickHouseCall,
}

// clickHouseCall translates platform names, preserving bitmap states without HLL approximations.
func clickHouseCall(name string, args, types []string) (string, bool) {
	switch name {
	case "count_distinct":
		if len(args) != 1 {
			return "", false
		}
		return "uniqExact(" + args[0] + ")", true
	case "percentile":
		if len(args) != 2 {
			return "", false
		}
		return "quantileExact(" + args[1] + ")(" + args[0] + ")", true
	case "substr":
		if len(args) != 3 {
			return "", false
		}
		return "substring(" + strings.Join(args, ", ") + ")", true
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
