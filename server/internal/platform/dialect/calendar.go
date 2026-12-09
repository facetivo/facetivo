package dialect

import "github.com/facetivo/facetivo/server/internal/platform/datasource"

// roundCalendarNumber reads a compact calendar value in its storage clock before bucketing.
// The missing fields are the start of the year, month, day, hour or minute that was stored.
func roundCalendarNumber(expression, engine string, at Moment, grain string, round func(string, string) (string, bool)) (string, bool) {
	suffix, ok := map[string]string{
		"2006":           "0101000000",
		"200601":         "01000000",
		"20060102":       "000000",
		"2006010215":     "0000",
		"200601021504":   "00",
		"20060102150405": "",
	}[at.Layout]
	if !ok {
		return "", false
	}
	zone := at.Zone
	if zone == "" {
		zone = "UTC"
	}
	clock := Moment{DataType: datasource.TypeDateTime, Zone: zone, Target: at.Target}
	var parsed string
	switch engine {
	case "postgresql":
		// Parse with an explicit zero offset, then get the original wall reading as a
		// timestamp without time zone. The connection clock cannot change the stored hour.
		value := "CAST(" + expression + " AS TEXT) || " + quote(suffix+"+00:00")
		parsed = "to_timestamp(" + value + ", 'YYYYMMDDHH24MISSTZH:TZM') AT TIME ZONE 'UTC'"
	case "clickhouse":
		from, ok := zoneName(zone)
		if !ok {
			return "", false
		}
		value := "concat(toString(" + expression + "), " + quote(suffix) + ")"
		parsed = "parseDateTimeOrNull(" + value + ", '%Y%m%d%H%i%S', " + from + ")"
		clock.DataType = datasource.TypeInstant
	default:
		textType := "STRING"
		if engine == "mysql" {
			textType = "CHAR"
		}
		value := "concat(CAST(" + expression + " AS " + textType + "), " + quote(suffix) + ")"
		parsed = "str_to_date(" + value + ", '%Y%m%d%H%i%s')"
	}
	moment, ok := inZone(parsed, engine, clock)
	if !ok {
		return "", false
	}
	return round(moment, grain)
}
