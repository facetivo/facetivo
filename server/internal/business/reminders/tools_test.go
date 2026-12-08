package reminders

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/schedule"
)

func TestReminderToolSchedulesResolvedTime(t *testing.T) {
	for _, tt := range []struct {
		name, now, arguments, wantUTC, wantLocal, wantZone string
	}{
		{"ten elapsed minutes across Shanghai midnight", "2026-12-07T15:55:50Z", `"delayMinutes":10`, "2026-12-07T16:05:50Z", "2026-12-08T00:05:50+08:00", "Asia/Shanghai"},
		{"one elapsed minute with blank time strings", "2026-12-07T15:59:50Z", `"delayMinutes":1,"runAt":"","localTime":"  "`, "2026-12-07T16:00:50Z", "2026-12-08T00:00:50+08:00", "Asia/Shanghai"},
		{"explicit offset converted for display", "2026-12-07T15:55:50Z", `"runAt":"2026-12-08T09:00:00+09:00"`, "2026-12-08T00:00:00Z", "2026-12-08T08:00:00+08:00", "Asia/Shanghai"},
		{"today uses local calendar date", "2026-12-07T17:00:00Z", `"localTime":"09:30","daysFromToday":0,"runAt":" "`, "2026-12-08T01:30:00Z", "2026-12-08T09:30:00+08:00", "Asia/Shanghai"},
		{"tomorrow uses chosen local calendar date", "2026-12-07T02:00:00Z", `"localTime":"09:30","daysFromToday":1,"timeZone":"America/New_York"`, "2026-12-07T14:30:00Z", "2026-12-07T09:30:00-05:00", "America/New_York"},
		{"valid local time adjacent to DST gap", "2026-03-08T05:00:00Z", `"localTime":"03:30","daysFromToday":0,"timeZone":"America/New_York"`, "2026-03-08T07:30:00Z", "2026-03-08T03:30:00-04:00", "America/New_York"},
		{"choose second DST occurrence by explicit offset", "2026-11-01T04:00:00Z", `"runAt":"2026-11-01T01:30:00-05:00","timeZone":"America/New_York"`, "2026-11-01T06:30:00Z", "2026-11-01T01:30:00-05:00", "America/New_York"},
		{"extrapolated zone at the end of a leap year", "2040-12-31T05:00:00Z", `"localTime":"09:30","daysFromToday":0,"timeZone":"America/New_York"`, "2040-12-31T14:30:00Z", "2040-12-31T09:30:00-05:00", "America/New_York"},
		{"exact boundary", "2026-12-07T00:00:00Z", `"delayMinutes":525600,"timeZone":"UTC"`, "2027-12-07T00:00:00Z", "2027-12-07T00:00:00Z", "UTC"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339, tt.now)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			tool := NewReminderTool(func() time.Time { return now }, func(received context.Context, at time.Time, task string) (Reminder, error) {
				calls++
				if received != ctx || at.Location() != time.UTC || at.Format(time.RFC3339Nano) != tt.wantUTC || task != "重新查询华东库存 {{literal}}" {
					t.Fatalf("unexpected scheduler call %v, %s, %q", received, at, task)
				}
				return Reminder{ID: "reminder-7", DueAt: at}, nil
			})
			arguments := json.RawMessage(`{"task":"  重新查询华东库存 {{literal}}  ",` + tt.arguments + `}`)
			got, err := tool.Invoke(ctx, arguments)
			want := reminderResult{ReminderID: "reminder-7", RunAt: tt.wantLocal, TimeZone: tt.wantZone}
			if err != nil || got != want || calls != 1 {
				t.Fatalf("got %+v, %v after %d calls, want %+v", got, err, calls, want)
			}
		})
	}
}

func TestReminderRejectsInvalidTimingBeforeScheduling(t *testing.T) {
	for _, tt := range []struct {
		name, now, arguments, message string
	}{
		{"no time form", "", `{"task":"Check inventory"}`, "exactly one"},
		{"blank time fields are not a time", "", `{"task":"Check inventory","runAt":" ","localTime":""}`, "exactly one"},
		{"relative mixed with an explicit timestamp", "", `{"task":"Check inventory","runAt":"2026-12-08T09:30:00+08:00","delayMinutes":5}`, "Conflicting time fields"},
		{"relative mixed with local date", "", `{"task":"Check inventory","delayMinutes":5,"daysFromToday":0}`, "exactly one"},
		{"fractional delay", "", `{"task":"Check inventory","delayMinutes":1.5}`, "do not match"},
		{"zero delay", "", `{"task":"Check inventory","delayMinutes":0}`, "positive delay"},
		{"negative delay", "", `{"task":"Check inventory","delayMinutes":-1}`, "positive delay"},
		{"delay overflows duration", "", `{"task":"Check inventory","delayMinutes":1000000000000}`, "at most 365"},
		{"absolute time without offset", "", `{"task":"Check inventory","runAt":"2026-12-08T09:30:00"}`, "UTC offset"},
		{"invalid explicit offset", "", `{"task":"Check inventory","runAt":"2026-12-08T09:30:00+24:00"}`, "UTC offset"},
		{"invalid calendar date", "", `{"task":"Check inventory","runAt":"2027-02-30T09:30:00Z"}`, "RFC3339"},
		{"absolute time in past", "", `{"task":"Check inventory","runAt":"2026-12-06T12:00:00Z"}`, "in the future"},
		{"absolute time now", "", `{"task":"Check inventory","runAt":"2026-12-07T00:00:00Z"}`, "in the future"},
		{"absolute time beyond horizon", "", `{"task":"Check inventory","runAt":"2027-12-07T00:00:01Z"}`, "within the next 365 days"},
		{"local time needs explicit day count", "", `{"task":"Check inventory","localTime":"09:30"}`, "together with daysFromToday"},
		{"local day needs time", "", `{"task":"Check inventory","daysFromToday":0}`, "together with daysFromToday"},
		{"negative days", "", `{"task":"Check inventory","localTime":"09:30","daysFromToday":-1}`, "from 0 to 365"},
		{"invalid local time", "", `{"task":"Check inventory","localTime":"9:30","daysFromToday":0}`, "HH:MM"},
		{"nonexistent DST hour", "2026-03-08T05:00:00Z", `{"task":"Check inventory","localTime":"02:30","daysFromToday":0,"timeZone":"America/New_York"}`, "does not occur"},
		{"repeated DST hour", "2026-11-01T04:00:00Z", `{"task":"Check inventory","localTime":"01:30","daysFromToday":0,"timeZone":"America/New_York"}`, "occurs more than once"},
		{"invalid zone", "", `{"task":"Check inventory","localTime":"09:30","daysFromToday":0,"timeZone":"Somewhere"}`, "IANA time zone"},
		{"process-local zone rejected", "", `{"task":"Check inventory","delayMinutes":10,"timeZone":"Local"}`, "IANA time zone"},
		{"empty task", "", `{"task":"  ","delayMinutes":10}`, "self-contained"},
		{"oversized task", "", `{"task":"` + strings.Repeat("提醒", 1334) + `","delayMinutes":10}`, "8,000 bytes"},
		{"recurrence unsupported", "", `{"task":"Check inventory","cron":"0 9 * * *"}`, "unknown field"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			clock := tt.now
			if clock == "" {
				clock = "2026-12-07T00:00:00Z"
			}
			now, err := time.Parse(time.RFC3339, clock)
			if err != nil {
				t.Fatal(err)
			}
			tool := NewReminderTool(func() time.Time { return now }, func(context.Context, time.Time, string) (Reminder, error) {
				t.Fatal("invalid request reached the scheduler")
				return Reminder{}, nil
			})
			got, err := tool.Invoke(context.Background(), json.RawMessage(tt.arguments))
			if got != nil || err == nil || !strings.Contains(err.Error(), tt.message) {
				t.Fatalf("got %+v, %v, want an error containing %q", got, err, tt.message)
			}
		})
	}
}

func TestReminderToolPropagatesSchedulerFailure(t *testing.T) {
	want := errors.New("reminder could not be queued")
	tool := NewReminderTool(nil, func(context.Context, time.Time, string) (Reminder, error) {
		return Reminder{}, want
	})
	result, err := tool.Invoke(context.Background(), json.RawMessage(`{"task":"Check again","delayMinutes":10}`))
	if result != nil || !errors.Is(err, want) {
		t.Fatalf("got %+v, %v, want the scheduler's failure", result, err)
	}
}

func TestRoutineToolProposesCanonicalSchedule(t *testing.T) {
	for _, tt := range []struct {
		name, now, arguments, cron, zone, first string
	}{
		{"daily strictly after the current minute", "2026-12-07T01:00:00Z", `"frequency":"daily","localTime":"09:00"`,
			"0 9 * * *", "Asia/Shanghai", "2026-12-08T09:00:00+08:00"},
		{"weekdays skip the weekend", "2026-12-05T01:30:00Z", `"frequency":"weekdays","localTime":"09:00"`,
			"0 9 * * MON-FRI", "Asia/Shanghai", "2026-12-07T09:00:00+08:00"},
		{"weekly dates are canonical", "2026-12-07T01:30:00Z", `"frequency":"weekly","localTime":"09:15","daysOfWeek":["FRI","MON"]`,
			"15 9 * * MON,FRI", "Asia/Shanghai", "2026-12-11T09:15:00+08:00"},
		{"time zone skips the missing DST minute", "2026-03-08T05:00:00Z", `"frequency":"weekly","localTime":"02:30","daysOfWeek":["SUN"],"timeZone":"America/New_York"`,
			"30 2 * * SUN", "America/New_York", "2026-03-15T02:30:00-04:00"},
		{"hourly cron strictly after the current minute", "2026-12-07T01:00:00Z", `"cron":"0 * * * *"`,
			"0 * * * *", "Asia/Shanghai", "2026-12-07T10:00:00+08:00"},
		{"cron with work hours, minute steps, and time zone", "2026-12-07T17:02:30Z", `"cron":"*/15 9-17 * * MON-FRI","timeZone":"UTC"`,
			"*/15 9-17 * * MON-FRI", "UTC", "2026-12-07T17:15:00Z"},
		{"monthly cron with unused fields left blank", "2026-12-07T01:00:00Z", `"cron":"0 9 1 * *","frequency":"","localTime":""`,
			"0 9 1 * *", "Asia/Shanghai", "2027-01-01T09:00:00+08:00"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339, tt.now)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			tool := NewRoutineTool(func() time.Time { return now }, func(received context.Context, spec schedule.Spec, task string) (string, error) {
				calls++
				want := schedule.Spec{Mode: "cron", Cron: tt.cron, Timezone: tt.zone}
				if received != ctx || spec != want || task != "重新查询华东库存 {{literal}}" {
					t.Fatalf("proposed %+v with task %q, want %+v", spec, task, want)
				}
				return "routine-7", nil
			}, func(id string) string { return "confirm " + id })
			arguments := json.RawMessage(`{"task":"  重新查询华东库存 {{literal}}  ",` + tt.arguments + `}`)
			got, err := tool.Invoke(ctx, arguments)
			want := routineResult{ProposalID: "routine-7", NextRunAt: tt.first, TimeZone: tt.zone,
				ConfirmationCommand: "confirm routine-7", Status: "pending_confirmation"}
			if err != nil || got != want || calls != 1 {
				t.Fatalf("got %+v, %v after %d calls, want %+v", got, err, calls, want)
			}
		})
	}
}

func TestRoutineToolRejectsInvalidTimingBeforeProposing(t *testing.T) {
	for _, tt := range []struct {
		name, arguments, message string
	}{
		{"missing frequency", `{"localTime":"09:00"}`, "Choose daily, weekdays, or weekly"},
		{"invalid frequency", `{"localTime":"09:00","frequency":"monthly"}`, "Choose daily, weekdays, or weekly"},
		{"invalid time", `{"localTime":"9:00","frequency":"daily"}`, "HH:MM"},
		{"end of day syntax", `{"localTime":"24:00","frequency":"daily"}`, "HH:MM"},
		{"seconds unsupported", `{"localTime":"09:00:05","frequency":"daily"}`, "HH:MM"},
		{"a weekly schedule needs days", `{"localTime":"09:00","frequency":"weekly"}`, "distinct days"},
		{"duplicate days", `{"localTime":"09:00","frequency":"weekly","daysOfWeek":["MON","MON"]}`, "distinct weekday codes"},
		{"full weekday unsupported", `{"localTime":"09:00","frequency":"weekly","daysOfWeek":["Monday"]}`, "distinct weekday codes"},
		{"raw cron not accepted as days", `{"localTime":"09:00","frequency":"weekly","daysOfWeek":["MON-FRI"]}`, "distinct weekday codes"},
		{"daily with explicit days", `{"localTime":"09:00","frequency":"daily","daysOfWeek":["MON"]}`, "only when frequency is weekly"},
		{"weekdays with explicit empty days", `{"localTime":"09:00","frequency":"weekdays","daysOfWeek":[]}`, "only when frequency is weekly"},
		{"invalid zone", `{"localTime":"09:00","frequency":"daily","timeZone":"Somewhere"}`, "IANA time zone"},
		{"server zone unsupported", `{"localTime":"09:00","frequency":"daily","timeZone":"Local"}`, "IANA time zone"},
		{"missing schedule", `{"cron":""}`, "Provide a five-field cron expression"},
		{"cron conflicts with the preset", `{"localTime":"09:00","frequency":"daily","cron":"0 * * * *"}`, "omit frequency, localTime, and daysOfWeek"},
		{"cron conflicts with days", `{"cron":"0 * * * *","daysOfWeek":["MON"]}`, "omit frequency, localTime, and daysOfWeek"},
		{"cron does not take a seconds field", `{"cron":"0 0 * * * *"}`, "five crontab fields"},
		{"cron minute outside its range", `{"cron":"60 * * * *"}`, "invalid crontab minute"},
		{"cron has no matching date", `{"cron":"0 9 30 2 *"}`, "No upcoming time matches this expression"},
		{"cron has an invalid zone", `{"cron":"0 * * * *","timeZone":"Somewhere"}`, "IANA time zone"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tool := NewRoutineTool(nil, func(context.Context, schedule.Spec, string) (string, error) {
				t.Fatal("invalid schedule reached the proposal callback")
				return "", nil
			}, nil)
			arguments := json.RawMessage(`{"task":"Check inventory",` + strings.TrimPrefix(tt.arguments, "{"))
			got, err := tool.Invoke(context.Background(), arguments)
			if got != nil || err == nil || !strings.Contains(err.Error(), tt.message) {
				t.Fatalf("got %+v, %v, want an error containing %q", got, err, tt.message)
			}
		})
	}
}

func TestRoutineToolContractAndFailedProposal(t *testing.T) {
	want := errors.New("proposal could not be saved")
	tool := NewRoutineTool(nil, func(context.Context, schedule.Spec, string) (string, error) { return "", want }, nil)
	if tool.Name() != "schedule_routine" || !strings.Contains(tool.Description(), "pending confirmation") {
		t.Fatalf("unexpected recurrence tool %s %q", tool.Name(), tool.Description())
	}
	schema := tool.Schema()
	required := schema["required"].([]string)
	properties := schema["properties"].(map[string]any)
	frequency := properties["frequency"].(map[string]any)
	forms := schema["oneOf"].([]map[string]any)
	if !slices.Equal(required, []string{"task"}) || len(forms) != 2 || properties["cron"].(map[string]any)["type"] != "string" ||
		!slices.Equal(forms[0]["required"].([]string), []string{"cron"}) ||
		!slices.Equal(forms[1]["required"].([]string), []string{"frequency", "localTime"}) ||
		!slices.Equal(frequency["enum"].([]string), []string{"daily", "weekdays", "weekly"}) {
		t.Fatalf("unexpected recurrence schema %+v", schema)
	}
	got, err := tool.Invoke(context.Background(), json.RawMessage(`{"task":"Check inventory","localTime":"09:00","frequency":"daily"}`))
	if got != nil || !errors.Is(err, want) {
		t.Fatalf("got %+v, %v, want the proposal failure", got, err)
	}
}
