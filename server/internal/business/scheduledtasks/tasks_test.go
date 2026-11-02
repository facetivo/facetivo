package scheduledtasks

import (
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestNextTaskTime(t *testing.T) {
	cases := []struct {
		name         string
		after        string
		zone         string
		hour, minute int
		days         []int
		want         string
	}{
		{"every day at ten in Shanghai", "2026-10-26T01:59:00Z", "Asia/Shanghai", 10, 0, []int{0, 1, 2, 3, 4, 5, 6}, "2026-10-26T02:00:00Z"},
		{"skip to next selected weekday", "2026-10-26T02:01:00Z", "Asia/Shanghai", 10, 0, []int{1}, "2026-11-02T02:00:00Z"},
		{"same minute is next week", "2026-10-26T02:00:00Z", "Asia/Shanghai", 10, 0, []int{1}, "2026-11-02T02:00:00Z"},
		{"spring forward skips missing hour", "2026-03-07T12:00:00Z", "America/New_York", 2, 30, []int{0}, "2026-03-15T06:30:00Z"},
		{"fall back takes first occurrence", "2026-10-31T12:00:00Z", "America/New_York", 1, 30, []int{0}, "2026-11-01T05:30:00Z"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			after, _ := time.Parse(time.RFC3339, c.after)
			got := NextTaskTime(after, c.zone, c.hour, c.minute, c.days)
			if got.Format(time.RFC3339) != c.want {
				t.Fatalf("next=%s want %s", got.Format(time.RFC3339), c.want)
			}
		})
	}
}

func TestNextScheduledCronTime(t *testing.T) {
	start := time.Date(2026, 10, 26, 1, 59, 0, 0, time.UTC) // 09:59 in Shanghai
	cases := []struct {
		expression string
		want       time.Time
	}{
		{"0 10 * * *", time.Date(2026, 10, 26, 2, 0, 0, 0, time.UTC)},
		{"0 10 * * 1-5", time.Date(2026, 10, 26, 2, 0, 0, 0, time.UTC)},
		{"*/15 10 * * *", time.Date(2026, 10, 26, 2, 0, 0, 0, time.UTC)},
		{"0 9 1 * *", time.Date(2026, 11, 1, 1, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		got, err := nextScheduledTime(start, &domain.ScheduledTask{Timezone: "Asia/Shanghai", CronExpression: tc.expression})
		if err != nil || !got.Equal(tc.want) {
			t.Errorf("%q: got %v, err %v, want %v", tc.expression, got, err, tc.want)
		}
	}
	legacy, err := nextScheduledTime(start, &domain.ScheduledTask{Timezone: "Asia/Shanghai", Hour: 10, Minute: 0, Weekdays: []int{0, 1, 2, 3, 4, 5, 6}})
	if err != nil || !legacy.Equal(cases[0].want) {
		t.Errorf("legacy schedule got %v, err %v", legacy, err)
	}
}

func TestScheduledCronDST(t *testing.T) {
	start := time.Date(2026, 11, 1, 5, 0, 0, 0, time.UTC) // before fall-back in New York
	next, err := nextScheduledTime(start, &domain.ScheduledTask{Timezone: "America/New_York", CronExpression: "30 1 * * *"})
	if err != nil || !next.After(start) || next.In(time.FixedZone("EDT", -4*3600)).Hour() != 1 {
		t.Fatalf("DST next=%v err=%v", next, err)
	}
	second, err := nextScheduledTime(next, &domain.ScheduledTask{Timezone: "America/New_York", CronExpression: "30 1 * * *"})
	want := time.Date(2026, 11, 2, 6, 30, 0, 0, time.UTC)
	if err != nil || !second.Equal(want) {
		t.Fatalf("DST next day=%v err=%v want=%v", second, err, want)
	}
	afterFirstHour := time.Date(2026, 11, 1, 5, 45, 0, 0, time.UTC)
	step, err := nextScheduledTime(afterFirstHour, &domain.ScheduledTask{Timezone: "America/New_York", CronExpression: "*/15 1 * * *"})
	wantStep := time.Date(2026, 11, 2, 6, 0, 0, 0, time.UTC)
	if err != nil || !step.Equal(wantStep) {
		t.Fatalf("repeated hour next=%v err=%v want=%v", step, err, wantStep)
	}
}

func TestInvalidScheduledCron(t *testing.T) {
	for _, expr := range []string{"* * * *", "* * * * * *", "@every 1h", "0 25 * * *", "0 10 31 2 *", strings.Repeat("1", 257) + " * * * *"} {
		if next, err := nextScheduledTime(time.Now(), &domain.ScheduledTask{Timezone: "Asia/Shanghai", CronExpression: expr}); err == nil || !next.IsZero() {
			t.Errorf("expression %q should fail, got %v err=%v", expr, next, err)
		}
	}
	if _, err := nextScheduledTime(time.Now(), &domain.ScheduledTask{Timezone: "No/SuchZone", CronExpression: "0 10 * * *"}); err == nil {
		t.Error("invalid time zone accepted")
	}
}

func TestInvalidTaskTimeZone(t *testing.T) {
	if got := NextTaskTime(time.Now(), "Bad/TimeZone", 10, 0, []int{1}); !got.IsZero() {
		t.Fatalf("unexpected next run in invalid zone: %s", got)
	}
}
