package dialect

import (
	"strings"
	"testing"
)

// The two kinds move in opposite directions: an instant is one moment shown in another zone, a wall
// time has to be read in the zone it was written in before it can be shown in the new one.
func TestZoneWritesBothKinds(t *testing.T) {
	cases := []struct {
		name string
		zone func(string, Moment, string) (string, bool)
		at   Moment
		want string
	}{
		{"pg instant", pgZone, Moment{Kind: "instant", Zone: "UTC"}, `("t") AT TIME ZONE 'Asia/Shanghai'`},
		{"pg wall", pgZone, Moment{Kind: "wall", Zone: "UTC"}, `("t") AT TIME ZONE 'UTC' AT TIME ZONE 'Asia/Shanghai'`},
		{"mysql instant", mysqlZone, Moment{Kind: "instant", Zone: "UTC"}, "convert_tz(\"t\", 'UTC', 'Asia/Shanghai')"},
		{"mysql wall", mysqlZone, Moment{Kind: "wall", Zone: "America/New_York"}, "convert_tz(\"t\", 'America/New_York', 'Asia/Shanghai')"},
		{"ch instant", chZone, Moment{Kind: "instant", Zone: "UTC"}, `toTimeZone("t", 'Asia/Shanghai')`},
		{"ch wall", chZone, Moment{Kind: "wall", Zone: "UTC"}, `toTimeZone(toDateTime("t", 'UTC'), 'Asia/Shanghai')`},
	}
	for _, one := range cases {
		got, ok := one.zone(`"t"`, one.at, "Asia/Shanghai")
		if !ok || got != one.want {
			t.Errorf("%s: got %q (%v), want %q", one.name, got, ok, one.want)
		}
	}
}

func TestZoneNamesAreValuesNotSQL(t *testing.T) {
	for _, bad := range []string{"", "UTC'); drop table x; --", "Asia/Shanghai'"} {
		if _, ok := zoneName(bad); ok {
			t.Errorf("%q was accepted", bad)
		}
	}
	if got, ok := zoneName("Etc/GMT+8"); !ok || !strings.Contains(got, "Etc/GMT+8") {
		t.Errorf("a legitimate zone was refused: %q %v", got, ok)
	}
}

// A text moment is a slice of a string: moving it between zones is a parse, and a parse is not
// something a bucket can do silently.
func TestInZoneRefusesText(t *testing.T) {
	if _, ok := inZone(`"t"`, "postgresql", Moment{DataType: "text", Kind: "wall", Zone: "UTC", Target: "Asia/Shanghai"}); ok {
		t.Fatal("a text moment was converted")
	}
}
