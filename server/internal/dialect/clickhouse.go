package dialect

import (
	"strings"

	"github.com/facetivo/facetivo/server/internal/datasource"
	"github.com/facetivo/facetivo/server/internal/domain"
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
	Literal: standardLiteral,
	Compare: standardCompare,
	Quote:   quoteDouble,
	Call:    clickHouseCall,
}

// clickHouseCall: `quantileExact` takes its fraction as a parameter *of the aggregate*, written
// before the value; distinct is a function of its own; and a substring is spelled out.
func clickHouseCall(name string, args, types []string) (string, bool) {
	switch name {
	case "count_distinct":
		return "uniqExact(" + args[0] + ")", true
	case "percentile":
		return "quantileExact(" + args[1] + ")(" + args[0] + ")", true
	case "substr":
		return "substring(" + strings.Join(args, ", ") + ")", true
	case "contains":
		if len(types) == 0 {
			return "", false
		}
		switch types[0] {
		case datasource.TypeBitmap:
			return "bitmapContains(" + args[0] + ", " + args[1] + ")", true
		case datasource.TypeArray:
			return "has(" + args[0] + ", " + args[1] + ")", true
		}
		return "", false
	}
	return standardCall(name, args)
}
