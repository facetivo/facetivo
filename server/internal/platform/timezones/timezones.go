// Package timezones lists the zone names this build can resolve.
//
// The names come from the zone database on disk — the same one `time.LoadLocation` reads a value
// with — so a name offered in a form is a name that works. Two files carry them: `tzdata.zi` is the
// compiled source of the release (a `Z` line per zone, an `L` line per alias) and `zone.tab` is the
// older country table. Either is read once, on the first request that asks.
package timezones

import (
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Zone is one name and the offset it keeps at the moment the list was asked for. The offset is a
// reading of the name, not a second name: it moves with daylight saving, and the name is what a
// statement is given.
type Zone struct {
	Name   string `json:"name"`
	Offset string `json:"offset"`
}

// The two files that list names, newest format first. A build with neither answers with an empty
// list, and the form stays a plain text field.
const (
	compiled = "/usr/share/zoneinfo/tzdata.zi"
	country  = "/usr/share/zoneinfo/zone.tab"
)

var (
	once  sync.Once
	names []string
)

func Names() []string {
	once.Do(func() {
		names = read(compiled, zoneLines)
		if len(names) == 0 {
			names = read(country, tableLines)
		}
	})
	return names
}

// read parses one file with the given line reader, keeping only names the runtime resolves. A name
// it cannot resolve would be a suggestion that fails the moment somebody picks it.
func read(path string, lines func(string) []string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	seen := make(map[string]bool)
	var found []string
	for _, name := range lines(string(data)) {
		if seen[name] {
			continue
		}
		if _, err := time.LoadLocation(name); err != nil {
			continue
		}
		seen[name] = true
		found = append(found, name)
	}
	sort.Strings(found)
	return found
}

// zoneLines reads `tzdata.zi`: `Z <name> …` defines a zone, `L <target> <name>` adds another name
// for one. Both are the first two fields of the line, which is why this is not a parser.
func zoneLines(data string) []string {
	var found []string
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "Z":
			found = append(found, fields[1])
		case "L":
			if len(fields) > 2 {
				found = append(found, fields[2])
			}
		}
	}
	return found
}

// tableLines reads `zone.tab`, where each row is country, coordinates, name, separated by tabs and
// introduced by a comment block.
func tableLines(data string) []string {
	var found []string
	for _, line := range strings.Split(data, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 3 {
			continue
		}
		found = append(found, strings.TrimSpace(fields[2]))
	}
	return found
}

// List is every zone this build knows, with the offset each one keeps at `at`.
func List(at time.Time) []Zone {
	all := Names()
	out := make([]Zone, 0, len(all))
	for _, name := range all {
		zone, err := time.LoadLocation(name)
		if err != nil {
			continue
		}
		out = append(out, Zone{Name: name, Offset: at.In(zone).Format("-07:00")})
	}
	return out
}
