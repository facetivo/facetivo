package timezones

import (
	"reflect"
	"testing"
	"time"
)

// The compiled source keeps one line per zone and one per alias, and a rule line that must not be
// mistaken for either: `R` lines are daylight-saving rules, not names.
func TestZoneLinesAreTheNamesInTheSource(t *testing.T) {
	data := "# version 2026a\n" +
		"Z Asia/Shanghai 8:5:43 - LMT 1901\n" +
		"L Asia/Kolkata Asia/Calcutta\n" +
		"R d 1980 o - O 31 2 0 -\n"
	want := []string{"Asia/Shanghai", "Asia/Calcutta"}
	if got := zoneLines(data); !reflect.DeepEqual(got, want) {
		t.Errorf("zoneLines = %v, want %v", got, want)
	}
}

// The country table is tab-separated and introduced by a comment block.
func TestTableLinesSkipTheComments(t *testing.T) {
	data := "# tz zone table\n#\nCN\t+3114+12128\tAsia/Shanghai\nUS\t+404251-0740023\tAmerica/New_York\n"
	want := []string{"Asia/Shanghai", "America/New_York"}
	if got := tableLines(data); !reflect.DeepEqual(got, want) {
		t.Errorf("tableLines = %v, want %v", got, want)
	}
}

// The list is offered to a form, so every name in it has to be one a statement can be written with,
// and the offset has to be the one that name keeps at the moment asked for.
func TestTheListHoldsNamesTheRuntimeResolves(t *testing.T) {
	at := time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC)
	all := List(at)
	if len(all) == 0 {
		t.Skip("no zone database on this machine")
	}
	byName := make(map[string]string, len(all))
	for _, zone := range all {
		if _, err := time.LoadLocation(zone.Name); err != nil {
			t.Fatalf("%q is offered but does not resolve: %v", zone.Name, err)
		}
		byName[zone.Name] = zone.Offset
	}
	// Northern winter: Berlin is on its standard hour, New York on its own.
	for name, want := range map[string]string{
		"Asia/Shanghai":    "+08:00",
		"Europe/Berlin":    "+01:00",
		"America/New_York": "-05:00",
		"UTC":              "+00:00",
	} {
		if got, ok := byName[name]; !ok {
			t.Errorf("%q is missing from the list", name)
		} else if got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
}
