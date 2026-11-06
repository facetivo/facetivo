package dialect

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// The two kinds move in opposite directions — and the column's type is what names them: an instant
// is one moment shown in another zone, a reading has to be placed in the zone it was written in
// before it can be shown in the new one.
func TestZoneWritesBothKinds(t *testing.T) {
	cases := []struct {
		name string
		zone func(string, Moment, string) (string, bool)
		at   Moment
		want string
	}{
		{"pg instant", pgZone, Moment{DataType: datasource.TypeInstant}, `("t") AT TIME ZONE 'Asia/Shanghai'`},
		{"pg reading", pgZone, Moment{DataType: datasource.TypeDateTime, Zone: "UTC"}, `("t") AT TIME ZONE 'UTC' AT TIME ZONE 'Asia/Shanghai'`},
		{"mysql instant", mysqlZone, Moment{DataType: datasource.TypeInstant}, "convert_tz(\"t\", 'UTC', 'Asia/Shanghai')"},
		{"mysql reading", mysqlZone, Moment{DataType: datasource.TypeDateTime, Zone: "America/New_York"}, "convert_tz(\"t\", 'America/New_York', 'Asia/Shanghai')"},
		{"ch instant", chZone, Moment{DataType: datasource.TypeInstant}, `toTimeZone("t", 'Asia/Shanghai')`},
		{"ch reading", chZone, Moment{DataType: datasource.TypeDateTime, Zone: "UTC"}, `toTimeZone(toDateTime("t", 'UTC'), 'Asia/Shanghai')`},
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
	if _, ok := inZone(`"t"`, "postgresql",
		Moment{DataType: datasource.TypeText, Zone: "UTC", Target: "Asia/Shanghai"}); ok {
		t.Fatal("a text moment was converted")
	}
}

// A calendar day and a time of day have no clock to move: the same day is the same day wherever it
// is read, so the bucket is the value itself rather than a refusal.
func TestInZoneLeavesADayAlone(t *testing.T) {
	for _, one := range []string{datasource.TypeDate, datasource.TypeTime} {
		got, ok := inZone(`"t"`, "postgresql", Moment{DataType: one, Target: "Asia/Shanghai"})
		if !ok || got != `"t"` {
			t.Errorf("%s: got %q (%v), want the expression untouched", one, got, ok)
		}
	}
}

// A type that is not a moment at all — a count of seconds nobody declared as one — is refused
// rather than guessed at.
func TestInZoneRefusesANumber(t *testing.T) {
	if _, ok := inZone(`"t"`, "postgresql",
		Moment{DataType: datasource.TypeNumber, EpochUnit: "s", Target: "Asia/Shanghai"}); ok {
		t.Fatal("a number was converted")
	}
}
