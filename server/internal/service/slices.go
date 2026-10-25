package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/dialect"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// A range is read bucket by bucket, and a bucket is a query. The ceiling is what keeps a question
// from turning into a thousand of them: ten years by day is not a feature, it is an outage waiting
// for somebody to click a year picker.
const maxSliceBuckets = 400

// The grains a range is cut by.
//
// Hour is the floor. Below it a bucket is smaller than anything a person reads — a month by minute is
// forty thousand points and no chart — while the data behind it is partitioned by the day or the hour
// in every engine this platform talks to. Week is left out for a different reason: which day a week
// starts on is a convention the platform does not own, and a window that disagrees with the source's
// `date_trunc` by one day would double-count a bucket instead of failing.
var sliceGrains = map[string]bool{
	domain.GrainHour:    true,
	domain.GrainDay:     true,
	domain.GrainMonth:   true,
	domain.GrainQuarter: true,
	domain.GrainYear:    true,
}

// AskRange answers one question over a window, a bucket at a time.
//
// What makes this worth doing is a property of the question rather than of the cache: the axis is the
// grain the answer is grouped by, so a bucket is computed *whole* inside its own slice. Nothing here
// has to know whether a measure can be added up across slices — `avg` of an average, a percentile, a
// `count_distinct` all come out right, because they are computed inside one bucket and never across
// two. A range cut finer than the grouping would need every measure to declare how it decomposes, and
// would be wrong for the ones that cannot.
func (s *DatasetService) AskRange(ctx context.Context, actor *domain.User, question domain.Question,
	window domain.Range) (*domain.QueryResult, error) {
	started := time.Now()
	asked, err := s.prepare(ctx, actor, question)
	if err != nil {
		return nil, err
	}
	axis := asked.axis
	if axis == nil {
		return nil, httpx.NewError(422, "no_axis",
			"a range is cut along an axis: select the column a window narrows as a `slice`, with the "+
				"grain it is read by")
	}
	if !sliceGrains[axis.grain] {
		return nil, httpx.NewError(422, "grain_not_materialized",
			fmt.Sprintf("a range is cut by the hour at the finest, not by the %s; ask the question "+
				"without a range and it is read once", axis.grain))
	}
	// A range is the buckets it covers, in order. Sorting or limiting it would mean either running
	// every bucket to throw most of them away, or stopping early and getting the first N of each
	// bucket — neither is the answer the question asked for.
	if len(question.Order) > 0 || question.Limit > 0 || question.Offset > 0 {
		return nil, httpx.NewError(422, "range_is_ordered",
			"a range is the buckets it covers, in the order they cover: it cannot also be sorted, "+
				"limited or offset")
	}

	from, to, loc, err := windowBounds(window, axis.grain)
	if err != nil {
		return nil, err
	}
	// The statement shown is the whole window's, not the first bucket's: what somebody checks is
	// the query behind the line. Written here because the loop below narrows it per bucket.
	wholeWindow, windowErr := s.windowStatement(asked, from, to, loc)
	if windowErr != nil {
		wholeWindow = ""
	}

	buckets := make([]*slice, 0, 32)
	index := map[time.Time]*slice{}
	for at := from; at.Before(to); at = advance(at, axis.grain, loc) {
		one := &slice{start: at, end: advance(at, axis.grain, loc)}
		buckets = append(buckets, one)
		index[at] = one
	}
	if len(buckets) == 0 {
		return nil, httpx.NewError(422, "empty_range",
			fmt.Sprintf("%q to %q holds no bucket of the %s", window.From, window.To, axis.grain))
	}
	if len(buckets) > maxSliceBuckets {
		return nil, httpx.NewError(422, "range_too_long",
			fmt.Sprintf("that window is %d buckets of the %s; a range covers %d at most",
				len(buckets), axis.grain, maxSliceBuckets))
	}

	// The slices table is keyed by the question *and* what it resolved against *and* the zone its
	// days are cut in: a bucket computed before somebody changed a measure answered a question that no
	// longer exists, and a bucket of a +08:00 day is not the bucket of a UTC day at the same instant.
	key := sliceKey(answerKey(&question), asked.scope, zoneKey(loc, from))
	stored, err := s.store.SlicesBetween(ctx, key, from, to)
	if err != nil {
		return nil, err
	}
	for _, one := range stored {
		if at, ok := index[one.Start.UTC()]; ok {
			at.rows, at.columns, at.computedAt = one.Rows, one.Columns, one.ComputedAt
		}
	}

	now := time.Now().UTC()
	spans := spansOf(buckets, now)
	var columns []string
	var truncated bool
	var fresh []store.CachedSlice
	for _, span := range spans {
		statement, err := s.windowStatement(asked, span.from, span.to, loc)
		if err != nil {
			return nil, err
		}
		result, err := s.datasources.QueryAsDataset(ctx, actor, asked.source.Slug, statement)
		if err != nil {
			return nil, err
		}
		columns, truncated = firstOf(columns, result.Columns), truncated || result.Truncated
		computedAt := result.ComputedAt
		if computedAt.IsZero() {
			computedAt = time.Now().UTC()
		}
		for _, row := range result.Rows {
			at, ok := bucketOf(row[axis.at], axis.moment, loc)
			if !ok {
				return nil, httpx.NewError(422, "bucket_unreadable",
					"the source returned something that is not a moment where the axis should be")
			}
			one := index[at.UTC()]
			if one == nil {
				// The bucket the source computed is not one this window asked for, which means the
				// source cuts its days somewhere other than the zone the window was cut in. Filing it
				// under the nearest bucket would be a number recorded under the wrong date, so this
				// stops here instead.
				return nil, httpx.NewError(422, "bucket_misaligned",
					fmt.Sprintf("this source reads the %s from %s, which is not a bucket of the window "+
						"asked for: the window is cut in %s and this source is not",
						axis.grain, at.In(loc).Format(time.RFC3339), loc))
			}
			one.rows = append(one.rows, row)
		}
		for _, one := range buckets {
			if !span.covers(one) || !one.computedAt.IsZero() {
				continue
			}
			one.computedAt = computedAt
			one.columns = result.Columns
			one.queryID = result.QueryID
			// Only what the clock has left behind is kept: a bucket still being filled is the one
			// thing a range must not remember.
			if one.closed(now) {
				fresh = append(fresh, store.CachedSlice{
					Start: one.start, Columns: result.Columns, Rows: one.rows, ComputedAt: computedAt,
				})
			}
		}
	}
	// Written after the read succeeded, and in one statement: a range that stored half of itself would
	// leave a window that looks materialized and is not.
	if err := s.store.CacheSlices(ctx, key, fresh); err != nil {
		httpx.Logger(ctx).Warn("could not keep slices", "error", err)
	}

	answer := &domain.QueryResult{
		Columns:   columns,
		Truncated: truncated,
		ElapsedMS: time.Since(started).Milliseconds(),
		Cached:    len(spans) == 0,
		// A range is read one bucket at a time, so the statement shown is the whole window's:
		// what somebody checks is the query behind the line, not sixteen fragments of it.
		SQL:    wholeWindow,
		Source: asked.source.Slug,
	}
	for _, one := range buckets {
		if answer.Columns == nil && one.columns != nil {
			answer.Columns = one.columns
		}
		answer.Rows = append(answer.Rows, one.rows...)
		answer.Slices = append(answer.Slices, domain.Slice{
			Start: one.start, ComputedAt: one.computedAt, QueryID: one.queryID,
		})
	}
	answer.RowCount = len(answer.Rows)
	for _, one := range answer.Slices {
		if answer.ComputedAt.Before(one.ComputedAt) {
			answer.ComputedAt = one.ComputedAt
		}
	}
	return answer, nil
}

// slice is one bucket and what it holds, either from the table or from this request.
type slice struct {
	start      time.Time
	end        time.Time
	rows       [][]any
	columns    []string
	computedAt time.Time
	// queryID is the statement that read it, and only ever set for a bucket read in this request: a
	// bucket read last week was traced by last week's answer.
	queryID string
}

// closed is whether the clock has left this bucket behind. Nothing that happens later belongs in it,
// which is the only reason a bucket is ever worth keeping.
func (s *slice) closed(now time.Time) bool {
	return !s.end.After(now)
}

// windowStatement is the question narrowed to one run of buckets.
//
// The window is added after resolution, to the already-written statement, so that a slice reads
// exactly the question that was checked — and the bounds go through the dialect's comparison and
// instant writers, so an engine that spells either differently, or a column that holds its moments
// another way, still gets a statement it can run.
func (s *DatasetService) windowStatement(asked *askedQuestion, from, to time.Time,
	loc *time.Location) (string, error) {
	written := asked.written
	lower, ok := dialect.Instant(from, asked.axis.moment, loc)
	if !ok {
		return "", httpx.NewError(422, "unsupported",
			"this database cannot write a bound for the column the window narrows")
	}
	upper, ok := dialect.Instant(to, asked.axis.moment, loc)
	if !ok {
		return "", httpx.NewError(422, "unsupported",
			"this database cannot write a bound for the column the window narrows")
	}
	after, ok := written.Compare(asked.axis.column, domain.OpGte, lower)
	if !ok {
		return "", httpx.NewError(422, "unsupported", "this database cannot write a comparison")
	}
	before, ok := written.Compare(asked.axis.column, domain.OpLt, upper)
	if !ok {
		return "", httpx.NewError(422, "unsupported", "this database cannot write a comparison")
	}
	windowed := asked.query
	windowed.Where = append(append([]string{}, asked.query.Where...), after, before)
	return dialect.Render(windowed, written)
}

// span is a run of neighbouring buckets that are missing for the same reason: all of them left behind
// by the clock, or the one the clock is inside. One statement reads a whole run, which is what keeps
// a month that has never been read to a single query instead of thirty.
type span struct {
	from, to time.Time
	closed   bool
}

func (s span) covers(one *slice) bool {
	return !one.start.Before(s.from) && one.start.Before(s.to)
}

// spansOf is the missing buckets, grouped into the fewest queries that fill them.
func spansOf(buckets []*slice, now time.Time) []span {
	found := make([]span, 0, 4)
	for _, one := range buckets {
		if !one.computedAt.IsZero() {
			continue
		}
		closed := one.closed(now)
		if last := len(found) - 1; last >= 0 && found[last].closed == closed &&
			found[last].to.Equal(one.start) {
			found[last].to = one.end
			continue
		}
		found = append(found, span{from: one.start, to: one.end, closed: closed})
	}
	return found
}

// zoneOf is the zone a window's days are cut in.
//
// An offset is read here rather than through the zone database, because a container without one still
// has to be able to say +08:00 — and an offset is the only thing a caller can state without knowing
// which name their platform happens to use for it.
func zoneOf(window domain.Range) (*time.Location, error) {
	zone := strings.TrimSpace(window.Zone)
	switch zone {
	case "", "UTC", "Z", "z":
		return time.UTC, nil
	}
	if offset, ok := offsetOf(zone); ok {
		return time.FixedZone(zone, offset), nil
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, httpx.NewError(422, "bad_zone",
			fmt.Sprintf("%q is not a zone this build knows: write an offset like +08:00, or a name "+
				"like Asia/Shanghai", window.Zone))
	}
	return loc, nil
}

// offsetOf reads `+08:00`, `+0800` and `+08`: the three ways to name a zone without a zone database.
func offsetOf(zone string) (int, bool) {
	if len(zone) < 3 || (zone[0] != '+' && zone[0] != '-') {
		return 0, false
	}
	digits := strings.ReplaceAll(zone[1:], ":", "")
	if len(digits) != 2 && len(digits) != 4 {
		return 0, false
	}
	hours, err := strconv.Atoi(digits[:2])
	if err != nil {
		return 0, false
	}
	minutes := 0
	if len(digits) == 4 {
		if minutes, err = strconv.Atoi(digits[2:]); err != nil {
			return 0, false
		}
	}
	if hours > 14 || minutes > 59 {
		return 0, false
	}
	offset := hours*3600 + minutes*60
	if zone[0] == '-' {
		offset = -offset
	}
	return offset, true
}

// windowBounds reads the two ends of a window and holds them to the buckets that cover it.
//
// Both ends are bucket boundaries of the window's own zone, and that is not a convenience: a window
// that started at 13:00 would either round down — and answer with rows from before the window, in a
// bucket labelled with the day it does not fully cover — or round up and drop most of the day it was
// asked about. So it is refused, and the refusal names the boundary that was meant, which is also how
// a caller in another zone finds out they meant a day somewhere else.
func windowBounds(window domain.Range, grain string) (time.Time, time.Time, *time.Location, error) {
	loc, err := zoneOf(window)
	if err != nil {
		return time.Time{}, time.Time{}, nil, err
	}
	from, ok := momentIn(window.From, loc)
	if !ok {
		return time.Time{}, time.Time{}, nil, httpx.NewError(422, "bad_range",
			fmt.Sprintf("%q is not a moment", window.From))
	}
	to, ok := momentIn(window.To, loc)
	if !ok {
		return time.Time{}, time.Time{}, nil, httpx.NewError(422, "bad_range",
			fmt.Sprintf("%q is not a moment", window.To))
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, nil, httpx.NewError(422, "bad_range",
			"a window ends after it starts")
	}
	if edge := truncate(from, grain, loc); !edge.Equal(from) {
		return time.Time{}, time.Time{}, nil, notABoundary(window, window.From, from, edge, grain, loc)
	}
	if edge := truncate(to, grain, loc); !edge.Equal(to) {
		return time.Time{}, time.Time{}, nil, notABoundary(window, window.To, to, edge, grain, loc)
	}
	return from, to, loc, nil
}

func notABoundary(window domain.Range, raw string, at, edge time.Time, grain string,
	loc *time.Location) error {
	message := fmt.Sprintf("%q is %s in %s, and a window ends on a bucket boundary: the %s it falls "+
		"in starts at %s", raw, at.In(loc).Format(time.RFC3339), loc, grain,
		edge.In(loc).Format(time.RFC3339))
	if strings.TrimSpace(window.Zone) == "" {
		message += ". This window is cut in UTC; give the range a `zone` if those are days somewhere else"
	}
	return httpx.NewError(422, "bad_range", message)
}

// momentIn reads the shapes a caller writes a moment in. A moment that carries an offset is already an
// instant, and a date is a day in the window's own zone — which is why the zone is a parameter: the
// first of a month in +08:00 is not the first of the month in UTC.
func momentIn(value string, loc *time.Location) (time.Time, bool) {
	if at, err := time.Parse(time.RFC3339, value); err == nil {
		return at.UTC(), true
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
		if at, err := time.ParseInLocation(layout, value, loc); err == nil {
			return at.UTC(), true
		}
	}
	return time.Time{}, false
}

// truncate drops a moment to the start of the bucket it is in, in the window's zone. The answer is
// still an instant in UTC, because that is what a bucket is compared and stored by; the zone only
// decides where the boundaries fall.
func truncate(at time.Time, grain string, loc *time.Location) time.Time {
	local := at.In(loc)
	year, month, day := local.Date()
	switch grain {
	case domain.GrainHour:
		return time.Date(year, month, day, local.Hour(), 0, 0, 0, loc).UTC()
	case domain.GrainDay:
		return time.Date(year, month, day, 0, 0, 0, 0, loc).UTC()
	case domain.GrainMonth:
		return time.Date(year, month, 1, 0, 0, 0, 0, loc).UTC()
	case domain.GrainQuarter:
		return time.Date(year, time.Month((int(month)-1)/3*3+1), 1, 0, 0, 0, 0, loc).UTC()
	case domain.GrainYear:
		return time.Date(year, time.January, 1, 0, 0, 0, 0, loc).UTC()
	}
	return at.UTC()
}

// advance is the next bucket in the same zone. Calendar arithmetic, not thirty days: a month is a
// month, and a day in a zone that moves its clock is still one day.
func advance(at time.Time, grain string, loc *time.Location) time.Time {
	local := at.In(loc)
	year, month, day := local.Date()
	switch grain {
	case domain.GrainHour:
		return local.Add(time.Hour).UTC()
	case domain.GrainDay:
		return time.Date(year, month, day+1, 0, 0, 0, 0, loc).UTC()
	case domain.GrainMonth:
		return time.Date(year, month+1, 1, 0, 0, 0, 0, loc).UTC()
	case domain.GrainQuarter:
		return time.Date(year, month+3, 1, 0, 0, 0, 0, loc).UTC()
	case domain.GrainYear:
		return time.Date(year+1, time.January, 1, 0, 0, 0, 0, loc).UTC()
	}
	return at.UTC()
}

// bucketOf is the moment a row says its bucket is. A bucket is a moment however the column holds it —
// a date, a timestamp, the text a text column writes, the count an epoch column keeps — and the zone
// turns that reading into the instant the bucket stands for.
func bucketOf(value any, at dialect.Moment, loc *time.Location) (time.Time, bool) {
	reading, ok := bucketReading(value, at)
	if !ok {
		return time.Time{}, false
	}
	return wallClock(reading, loc), true
}

// bucketReading is what the row said, read the way the source wrote it and taken as UTC.
//
// The source cuts its own days; what comes back is the day it cut, written the way its column writes
// a moment. Reading it as UTC is not a claim about where it happened — it is taking the label at face
// value, so that the zone can then say which instant that label stands for.
func bucketReading(value any, at dialect.Moment) (time.Time, bool) {
	switch found := value.(type) {
	case time.Time:
		return found.UTC(), true
	case *time.Time:
		if found == nil {
			return time.Time{}, false
		}
		return found.UTC(), true
	case string:
		return bucketText(found, at)
	case []byte:
		return bucketText(string(found), at)
	case int64:
		return epochMoment(found, at.EpochUnit), true
	case float64:
		return epochMoment(int64(found), at.EpochUnit), true
	}
	return time.Time{}, false
}

// wallClock is a bucket's value read as the wall clock it holds, placed in the window's zone.
//
// This is naming, not re-cutting. A bucket is `date_trunc` on a column, and only the source computes
// it: what comes back is the day the source cut, in the source's own frame. A day there is the same
// day here — the rows behind it do not move — so all the zone decides is the instant that day stands
// for, which is what a stored slice is filed under and what `slices[].start` reports. Making the
// source itself cut in another zone would mean changing the bucket expression, which is a different
// thing entirely and is not what this does.
func wallClock(value time.Time, loc *time.Location) time.Time {
	if loc == nil || loc == time.UTC {
		return value.UTC()
	}
	utc := value.UTC()
	year, month, day := utc.Date()
	hour, minute, second := utc.Clock()
	return time.Date(year, month, day, hour, minute, second, 0, loc).UTC()
}

// bucketText reads a bucket a text column wrote: its own layout first, which is the shape the column
// declared, and a moment second, which is what a timestamp column's text looks like.
func bucketText(value string, at dialect.Moment) (time.Time, bool) {
	if at.Layout != "" {
		if parsed, err := time.ParseInLocation(at.Layout, value, time.UTC); err == nil {
			return parsed.UTC(), true
		}
	}
	return momentIn(value, time.UTC)
}

// epochMoment is the reverse of what a window bound is written as, for a column that counts.
func epochMoment(value int64, unit string) time.Time {
	switch unit {
	case "ms":
		return time.UnixMilli(value).UTC()
	case "us":
		return time.UnixMicro(value).UTC()
	case "ns":
		return time.Unix(0, value).UTC()
	}
	return time.Unix(value, 0).UTC()
}

// zoneKey is the frame a window is cut in, as the identity a stored bucket is filed under: the offset
// it is at. Two ways of naming the same offset — `+08:00` and `Asia/Shanghai` — are the same frame at
// that moment and must not store the same buckets twice, while a zone that moves its clocks is a
// different frame in winter than in summer, which its offset at the window's start already says.
func zoneKey(loc *time.Location, at time.Time) string {
	_, offset := at.In(loc).Zone()
	minutes := offset / 60
	sign := "+"
	if minutes < 0 {
		sign, minutes = "-", -minutes
	}
	return fmt.Sprintf("%s%02d:%02d", sign, minutes/60, minutes%60)
}

// sliceKey is the question, what it resolved against, and the zone its days are cut in — together.
// None of them alone is the identity of a stored bucket: the text without the definitions cannot tell
// that a measure changed, the definitions without the text are not a question, and a bucket of a
// +08:00 day is not the bucket of a UTC day that starts at the same instant.
func sliceKey(questionKey, scope, zone string) string {
	sum := sha256.Sum256([]byte(questionKey + "|" + scope + "|" + zone))
	return hex.EncodeToString(sum[:])
}

func firstOf(columns, fallback []string) []string {
	if len(columns) > 0 {
		return columns
	}
	return fallback
}
