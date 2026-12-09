package dialect

import "github.com/facetivo/facetivo/server/internal/platform/datasource"

// wholeEpochSeconds preserves the bucket on both sides of zero and at nanosecond precision.
// Remove the positive remainder before division, which can round a decimal near an integer.
func wholeEpochSeconds(value, divisor string) string {
	if divisor == "1" {
		return "floor(" + value + ")"
	}
	remainder := "mod(mod(" + value + ", " + divisor + ") + " + divisor + ", " + divisor + ")"
	return "(" + value + " - " + remainder + ") / " + divisor
}

func epochMoment(expression, engine string, at Moment) (string, bool) {
	divisor, ok := divisorOf(at.EpochUnit)
	if !ok {
		return "", false
	}
	var parsed string
	switch engine {
	case "postgresql":
		parsed = "to_timestamp(" + wholeEpochSeconds("CAST("+expression+" AS numeric)", divisor) + ")"
	case "clickhouse":
		parsed = "toDateTime(intDiv(" + expression + ", " + divisor + "))"
	default:
		wholeSeconds := wholeEpochSeconds("CAST("+expression+" AS DECIMAL(38, 9))", divisor)
		parsed = "from_unixtime(" + wholeSeconds + ")"
		if at.Target != "" {
			// FROM_UNIXTIME reads in the session timezone. Count from a UTC wall
			// timestamp instead, and split the interval into days and seconds so
			// engines with a 32-bit seconds interval also handle dates after 2038.
			days := "truncate(" + wholeSeconds + " / 86400, 0)"
			remainder := "mod(" + wholeSeconds + ", 86400)"
			parsed = "timestampadd(SECOND, " + remainder + ", timestampadd(DAY, " + days +
				", CAST('1970-01-01 00:00:00' AS DATETIME)))"
		}
	}
	return inZone(parsed, engine, Moment{DataType: datasource.TypeInstant, Target: at.Target})
}
