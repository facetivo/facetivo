package service

import (
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// A bucket boundary is one instant computed one way. A quarter starting in the wrong month, or a
// month that advances by thirty days, is a window that counts one bucket twice and drops the next.
func TestBucketBoundaries(t *testing.T) {
	at := time.Date(2026, 9, 30, 21, 17, 5, 0, time.UTC)
	cases := []struct{ grain, start, next string }{
		{domain.GrainHour, "2026-09-30T21:00:00Z", "2026-09-30T22:00:00Z"},
		{domain.GrainDay, "2026-09-30T00:00:00Z", "2026-10-01T00:00:00Z"},
		{domain.GrainMonth, "2026-09-01T00:00:00Z", "2026-10-01T00:00:00Z"},
		{domain.GrainQuarter, "2026-07-01T00:00:00Z", "2026-10-01T00:00:00Z"},
		{domain.GrainYear, "2026-01-01T00:00:00Z", "2027-01-01T00:00:00Z"},
	}
	for _, one := range cases {
		start := truncate(at, one.grain, time.UTC)
		if got := start.Format(time.RFC3339); got != one.start {
			t.Errorf("%s truncated to %s; want %s", one.grain, got, one.start)
		}
		if got := advance(start, one.grain, time.UTC).Format(time.RFC3339); got != one.next {
			t.Errorf("%s advanced to %s; want %s", one.grain, got, one.next)
		}
	}
	// February is where arithmetic would give the 32nd of January.
	january := truncate(time.Date(2024, 1, 31, 0, 0, 0, 0, time.UTC), domain.GrainMonth, time.UTC)
	if february := advance(january, domain.GrainMonth, time.UTC); february.Month() != time.February {
		t.Errorf("january advanced to %s", february)
	}
	// And the last quarter has to cross the year rather than land back in January of it.
	last := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if got := advance(last, domain.GrainQuarter, time.UTC).Format(time.RFC3339); got != "2027-01-01T00:00:00Z" {
		t.Errorf("the last quarter advanced to %s", got)
	}
}

// A day is not universal: cut in +08:00 it begins eight hours before the same date in UTC, so the
// boundary moves with the zone even though a day is still a day long.
func TestBucketsInAZone(t *testing.T) {
	shanghai := time.FixedZone("+08:00", 8*3600)
	at := time.Date(2026, 9, 1, 2, 0, 0, 0, time.UTC) // 10:00 on the first, in +08:00
	cases := []struct{ grain, start, next string }{
		{domain.GrainHour, "2026-09-01T02:00:00Z", "2026-09-01T03:00:00Z"},
		{domain.GrainDay, "2026-08-31T16:00:00Z", "2026-09-01T16:00:00Z"},
		{domain.GrainMonth, "2026-08-31T16:00:00Z", "2026-09-30T16:00:00Z"},
		{domain.GrainYear, "2025-12-31T16:00:00Z", "2026-12-31T16:00:00Z"},
	}
	for _, one := range cases {
		start := truncate(at, one.grain, shanghai)
		if got := start.Format(time.RFC3339); got != one.start {
			t.Errorf("%s in +08 truncated to %s; want %s", one.grain, got, one.start)
		}
		if got := advance(start, one.grain, shanghai).Format(time.RFC3339); got != one.next {
			t.Errorf("%s in +08 advanced to %s; want %s", one.grain, got, one.next)
		}
	}
}

// A bucket is filed under the frame it was cut in, even when the rows behind it are the same. Two
// zones are two claims about which days the numbers belong to, and merging them would mean deciding
// which claim is true — a semantic argument this cache does not have and does not want. The offset is
// what a window is cut by, so two ways of naming one offset are one frame.
func TestSliceIdentityKeepsTheZone(t *testing.T) {
	shanghai := time.FixedZone("+08:00", 8*3600)
	at := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	if got := zoneKey(shanghai, at); got != "+08:00" {
		t.Errorf("+08:00 came out as %q", got)
	}
	if got := zoneKey(time.UTC, at); got != "+00:00" {
		t.Errorf("UTC came out as %q", got)
	}
	if named, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		if got := zoneKey(named, at); got != "+08:00" {
			t.Errorf("Asia/Shanghai came out as %q", got)
		}
	}
	if sliceKey("q", "s", zoneKey(time.UTC, at)) == sliceKey("q", "s", zoneKey(shanghai, at)) {
		t.Error("two zones share one bucket")
	}
}

// Both ends of a window are bucket boundaries. A caller's own midnight is one only if they said which
// zone it belongs to — otherwise it is refused, and the refusal names the boundary that was meant.
func TestWindowBounds(t *testing.T) {
	from, to, loc, err := windowBounds(domain.Range{From: "2026-09-01", To: "2026-10-01"},
		domain.GrainDay)
	if err != nil {
		t.Fatalf("a window of dates: %v", err)
	}
	if got := from.Format(time.RFC3339) + " .. " + to.Format(time.RFC3339); got != "2026-09-01T00:00:00Z .. 2026-10-01T00:00:00Z" {
		t.Errorf("got %s", got)
	}
	if loc != time.UTC {
		t.Errorf("a window with no zone was cut in %s", loc)
	}

	// The same window, said the way a reader in +08:00 says it: the dates are their dates, and the
	// buckets begin where those dates begin there.
	from, to, loc, err = windowBounds(domain.Range{
		From: "2026-09-01", To: "2026-10-01", Zone: "+08:00",
	}, domain.GrainDay)
	if err != nil {
		t.Fatalf("a window in +08:00: %v", err)
	}
	if got := from.Format(time.RFC3339) + " .. " + to.Format(time.RFC3339); got != "2026-08-31T16:00:00Z .. 2026-09-30T16:00:00Z" {
		t.Errorf("in +08:00 got %s", got)
	}
	if loc.String() != "+08:00" {
		t.Errorf("the zone came back as %s", loc)
	}

	for _, bad := range []domain.Range{
		// Midnight in +08 is 16:00 the day before, in the middle of a UTC day: the zone has to be said.
		{From: "2026-09-01T00:00:00+08:00", To: "2026-10-01T00:00:00+08:00"},
		{From: "2026-09-01T13:00:00Z", To: "2026-10-01T00:00:00Z"},
		{From: "2026-10-01", To: "2026-09-01"},
		{From: "yesterday", To: "today"},
		{From: "2026-09-01", To: "2026-10-01", Zone: "Mars/Olympus"},
	} {
		if _, _, _, err := windowBounds(bad, domain.GrainDay); err == nil {
			t.Errorf("%+v was accepted as a window", bad)
		}
	}
}
