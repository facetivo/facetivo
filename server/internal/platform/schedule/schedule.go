// Package schedule compiles one-time and recurring calendar schedules.
package schedule

import (
	"errors"
	"fmt"
	"math/bits"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Spec is a schedule as stored and exchanged by callers.
type Spec struct {
	Mode     string     `json:"mode"`
	Cron     string     `json:"cron,omitempty"`
	RunAt    *time.Time `json:"runAt,omitempty"`
	Timezone string     `json:"timezone"`
}

// Plan is the calendar compiled from a schedule specification.
type Plan struct {
	once                                *time.Time
	location                            *time.Location
	minutes, hours, dates, months, days uint64
	eitherDay                           bool
}

// Compile validates a schedule specification and prepares it for evaluation.
func Compile(in Spec) (Plan, error) {
	loc, err := time.LoadLocation(in.Timezone)
	if err != nil || in.Timezone == "" || in.Timezone == "Local" {
		return Plan{}, errors.New("choose a valid IANA time zone")
	}
	plan := Plan{location: loc}
	if in.Mode == "once" {
		if in.RunAt == nil || in.RunAt.IsZero() {
			return plan, errors.New("choose the date and time to run")
		}
		plan.once = in.RunAt
		return plan, nil
	}
	fields := strings.Fields(in.Cron)
	if in.Mode != "cron" || len(fields) != 5 || len(in.Cron) > 256 {
		return plan, errors.New("enter five crontab fields: minute, hour, day, month and weekday")
	}
	slots := []struct {
		name     string
		min, max int
		names    []string
		out      *uint64
	}{
		{"minute", 0, 59, nil, &plan.minutes}, {"hour", 0, 23, nil, &plan.hours}, {"day of month", 1, 31, nil, &plan.dates},
		{"month", 1, 12, strings.Fields("JAN FEB MAR APR MAY JUN JUL AUG SEP OCT NOV DEC"), &plan.months},
		{"weekday", 0, 7, strings.Fields("SUN MON TUE WED THU FRI SAT"), &plan.days},
	}
	for i, f := range slots {
		if values, ok := cronValues(fields[i], f.min, f.max, f.names); ok {
			*f.out = values
		} else {
			return plan, fmt.Errorf("invalid crontab %s", f.name)
		}
	}
	if hasValue(plan.days, 7) {
		plan.days |= 1
	}
	plan.eitherDay = !strings.HasPrefix(fields[2], "*") && !strings.HasPrefix(fields[4], "*")
	return plan, nil
}

func cronValues(field string, min, max int, names []string) (uint64, bool) {
	read := func(raw string) (int, bool) {
		for i, name := range names {
			if strings.EqualFold(name, raw) {
				return min + i, true
			}
		}
		if raw == "" || strings.IndexFunc(raw, func(ch rune) bool { return ch < '0' || ch > '9' }) >= 0 {
			return 0, false
		}
		n, err := strconv.Atoi(raw)
		return n, err == nil && n >= min && n <= max
	}
	var values uint64
	for _, item := range strings.Split(field, ",") {
		raw, stepRaw, stepping := strings.Cut(item, "/")
		step := 1
		if stepping {
			var err error
			step, err = strconv.Atoi(stepRaw)
			if err != nil || step < 1 || strings.HasPrefix(stepRaw, "+") {
				return 0, false
			}
		}
		lo, hi := min, max
		if raw != "*" {
			first, last, ranged := strings.Cut(raw, "-")
			var ok bool
			lo, ok = read(first)
			if !ok || stepping && !ranged {
				return 0, false
			}
			hi = lo
			if ranged {
				hi, ok = read(last)
				if !ok || hi < lo {
					return 0, false
				}
			}
		}
		for n := lo; ; n += step {
			values |= uint64(1) << n
			if hi-n < step {
				break
			}
		}
	}
	return values, true
}

func hasValue(bits uint64, value int) bool { return bits&(uint64(1)<<value) != 0 }

func (s Plan) calendar(at time.Time) bool {
	if !hasValue(s.months, int(at.Month())) {
		return false
	}
	dom, dow := hasValue(s.dates, at.Day()), hasValue(s.days, int(at.Weekday()))
	if s.eitherDay {
		return dom || dow
	}
	return dom && dow
}

// Matches reports whether the instant belongs to a matching local minute of a recurring schedule.
func (s Plan) Matches(at time.Time) bool {
	loc := at.In(s.location)
	return s.calendar(loc) && hasValue(s.hours, loc.Hour()) && hasValue(s.minutes, loc.Minute())
}

// Next returns up to limit scheduled instants in UTC, strictly after the given time.
func (s Plan) Next(after time.Time, limit int) []time.Time {
	results := make([]time.Time, 0, limit)
	if s.once != nil {
		if s.once.After(after) {
			results = append(results, s.once.UTC())
		}
		return results
	}
	// Walk zone segments in UTC. A wall minute in a gap is never reached; each real
	// instant in a repeated wall hour is considered by its own segment.
	day := 24 * time.Hour
	first := after.UTC().Truncate(day)
	end := first.AddDate(8, 0, 0)
	for start := first; start.Before(end); start = start.Add(day) {
		if !s.calendar(start.Add(-day)) && !s.calendar(start) && !s.calendar(start.Add(day)) {
			continue
		}
		stop := start.Add(day)
		daily := make([]time.Time, 0)
		for low := start; low.Before(stop); {
			at := low.In(s.location)
			_, offset := at.Zone()
			_, high := at.ZoneBounds()
			if !high.IsZero() && !high.After(low) {
				// A POSIX rule may report a previous bound at the end of a leap year.
				high = low.Add(time.Hour)
			}
			if high.IsZero() || high.After(stop) {
				high = stop
			}
			shift := time.Duration(offset) * time.Second
			wallLow, wallHigh := low.Add(shift).UTC(), high.Add(shift).UTC()
			for midnight := wallLow.Truncate(day); midnight.Before(wallHigh); midnight = midnight.Add(day) {
				if !s.calendar(midnight) {
					continue
				}
				for hour := 0; hour < 24; hour++ {
					if !hasValue(s.hours, hour) {
						continue
					}
					for minute := 0; minute < 60; minute++ {
						if !hasValue(s.minutes, minute) {
							continue
						}
						candidate := midnight.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute - shift)
						if !candidate.Before(low) && candidate.Before(high) && candidate.After(after) {
							daily = append(daily, candidate)
						}
					}
				}
			}
			low = high
		}
		sort.Slice(daily, func(i, j int) bool { return daily[i].Before(daily[j]) })
		for _, candidate := range daily {
			results = append(results, candidate)
			if len(results) == limit {
				return results
			}
		}
	}
	return results
}

// Location returns the time zone used to evaluate the schedule.
func (s Plan) Location() *time.Location { return s.location }

// Once returns the scheduled instant for a one-time plan and nil for a recurring plan.
func (s Plan) Once() *time.Time { return s.once }

// HasSingleTimeOfDay reports whether a recurring plan selects exactly one local hour and minute.
func (s Plan) HasSingleTimeOfDay() bool {
	return bits.OnesCount64(s.minutes) == 1 && bits.OnesCount64(s.hours) == 1
}
