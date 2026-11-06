package dialect

import (
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// Zone names are IANA names: `Asia/Shanghai`, `UTC`, `Etc/GMT+8`. A zone is a value written by a
// reader, so it is checked as a name and quoted as a literal rather than pasted into a statement.
// A name made of anything else is refused, not escaped into something that happens to run.
func zoneName(zone string) (string, bool) {
	if zone == "" {
		return "", false
	}
	for _, r := range zone {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			strings.ContainsRune("_+/-:", r) {
			continue
		}
		return "", false
	}
	return quote(zone), true
}

// pgZone writes the two directions Postgres knows. An instant is one moment: `AT TIME ZONE` takes
// it to a wall reading in that zone. A wall time first has to be read as an instant in the zone it
// was written in, and only then expressed in the target one.
func pgZone(expression string, at Moment, target string) (string, bool) {
	to, ok := zoneName(target)
	if !ok {
		return "", false
	}
	switch at.DataType {
	case datasource.TypeInstant:
		return "(" + expression + ") AT TIME ZONE " + to, true
	case datasource.TypeDateTime:
		if at.Zone == "" {
			return expression, true
		}
		from, ok := zoneName(at.Zone)
		if !ok {
			return "", false
		}
		return "(" + expression + ") AT TIME ZONE " + from + " AT TIME ZONE " + to, true
	}
	return "", false
}

// mysqlZone is shared by the MySQL and StarRocks family. `convert_tz` needs the engine's timezone
// tables for named zones; that is an installation requirement, not a statement this build can fix.
func mysqlZone(expression string, at Moment, target string) (string, bool) {
	to, ok := zoneName(target)
	if !ok {
		return "", false
	}
	from := quote("UTC")
	switch at.DataType {
	case datasource.TypeDateTime:
		if at.Zone == "" {
			return expression, true
		}
		from, ok = zoneName(at.Zone)
		if !ok {
			return "", false
		}
	case datasource.TypeInstant:
	default:
		return "", false
	}
	return "convert_tz(" + expression + ", " + from + ", " + to + ")", true
}

// chZone tags a naive DateTime with the zone it was written in and then shows the same moment in the
// target zone. A DateTime that already carries a zone only needs the second step.
func chZone(expression string, at Moment, target string) (string, bool) {
	to, ok := zoneName(target)
	if !ok {
		return "", false
	}
	switch at.DataType {
	case datasource.TypeInstant:
		return "toTimeZone(" + expression + ", " + to + ")", true
	case datasource.TypeDateTime:
		if at.Zone == "" {
			return expression, true
		}
		from, ok := zoneName(at.Zone)
		if !ok {
			return "", false
		}
		return "toTimeZone(toDateTime(" + expression + ", " + from + "), " + to + ")", true
	}
	return "", false
}

// zoneOf is the conversion an engine can write, kept on the Dialect so a caller never has to know
// which of the three families it is talking to.
func zoneOf(engine string) func(string, Moment, string) (string, bool) {
	switch engine {
	case "postgresql":
		return pgZone
	case "clickhouse":
		return chZone
	default:
		return mysqlZone
	}
}

// inZone moves a moment into the zone a question is being read in before a grain is taken from it.
// Only a column that holds a moment can be moved. A calendar day and a time of day cannot: the same
// day is the same day wherever it is read, so the bucket is the value itself. A text moment is
// refused — slicing a string cannot move it between zones, and a bucket one hour off is a bucket
// nobody notices.
func inZone(expression, engine string, at Moment) (string, bool) {
	if at.Target == "" || at.Target == at.Zone {
		return expression, true
	}
	switch at.DataType {
	case datasource.TypeDate, datasource.TypeTime:
		return expression, true
	case datasource.TypeInstant, datasource.TypeDateTime:
		return zoneOf(engine)(expression, at, at.Target)
	}
	return "", false
}
