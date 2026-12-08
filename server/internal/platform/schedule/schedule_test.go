package schedule

import (
	"testing"
	"time"
)

func TestScheduleCivilTimeAndCalendar(t *testing.T) {
	for _, c := range []struct{ cron, zone, start, want string }{
		{"30 9 * * 3,5", "Asia/Shanghai", "2026-12-02T01:30:00Z", "2026-12-04T01:30:00Z"},
		{"30 9 31 * *", "Asia/Shanghai", "2026-04-01T00:00:00Z", "2026-05-31T01:30:00Z"},
		{"30 9 15 * MON", "Asia/Shanghai", "2026-12-13T00:00:00Z", "2026-12-14T01:30:00Z"},
		{"30 1 * * *", "America/New_York", "2026-11-01T05:30:00Z", "2026-11-01T06:30:00Z"},
		{"30 2 * * *", "America/New_York", "2026-03-08T05:00:00Z", "2026-03-09T06:30:00Z"},
		{"30 1 * * *", "America/New_York", "2040-12-31T05:00:00Z", "2040-12-31T06:30:00Z"},
		{"0 0 29 FEB *", "UTC", "2025-01-01T00:00:00Z", "2028-02-29T00:00:00Z"},
	} {
		t.Run(c.cron+" "+c.start, func(t *testing.T) {
			plan, err := Compile(Spec{Mode: "cron", Cron: c.cron, Timezone: c.zone})
			if err != nil {
				t.Fatal(err)
			}
			start, _ := time.Parse(time.RFC3339, c.start)
			want, _ := time.Parse(time.RFC3339, c.want)
			got := plan.Next(start, 1)
			if len(got) != 1 || !want.Equal(got[0]) || !plan.Matches(got[0]) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
	for _, bad := range []string{"@weekly", "* 0 * * 8", "0 0 0 * *", "61 0 * * *", "*/0 * * * *", "0 9 * * SAT-SUN"} {
		if _, err := Compile(Spec{Mode: "cron", Cron: bad, Timezone: "UTC"}); err == nil {
			t.Errorf("accepted invalid %q", bad)
		}
	}
}
