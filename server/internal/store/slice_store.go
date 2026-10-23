package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// CachedSlice is one bucket of a range that was computed once and, because the clock has left it
// behind, does not have to be computed again.
type CachedSlice struct {
	Start      time.Time
	Columns    []string
	Rows       [][]any
	ComputedAt time.Time
}

// SlicesBetween reads the buckets of one question that were kept, over a window.
//
// The whole window is one query rather than one per bucket: the index is on (question_key,
// slice_start), so asking thirty times would be thirty round trips for the same three hundred bytes.
func (s *Store) SlicesBetween(ctx context.Context, key string, from, to time.Time) ([]CachedSlice, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT slice_start, columns, rows, computed_at FROM dataset_slices
		WHERE question_key = $1 AND slice_start >= $2 AND slice_start < $3
		ORDER BY slice_start`, key, from, to)
	if err != nil {
		return nil, fmt.Errorf("read slices: %w", err)
	}
	defer rows.Close()

	found := make([]CachedSlice, 0, 32)
	for rows.Next() {
		var one CachedSlice
		var columns, payload []byte
		if err := rows.Scan(&one.Start, &columns, &payload, &one.ComputedAt); err != nil {
			return nil, fmt.Errorf("scan slice: %w", err)
		}
		one.Start, one.ComputedAt = one.Start.UTC(), one.ComputedAt.UTC()
		if err := json.Unmarshal(columns, &one.Columns); err != nil {
			continue
		}
		if err := json.Unmarshal(payload, &one.Rows); err != nil {
			continue
		}
		found = append(found, one)
	}
	return found, rows.Err()
}

// CacheSlices keeps the buckets a run filled, in one statement.
//
// A conflict is left alone rather than replaced: a closed bucket has one right answer and the row
// already there is one, so the second writer has nothing to add. It is also what makes two readers
// asking the same range at the same moment harmless — they both write, one of them wins, and they got
// the same answer anyway.
func (s *Store) CacheSlices(ctx context.Context, key string, slices []CachedSlice) error {
	if len(slices) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cache slices: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, one := range slices {
		columns, err := json.Marshal(one.Columns)
		if err != nil {
			continue
		}
		payload, err := json.Marshal(one.Rows)
		if err != nil {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO dataset_slices (question_key, slice_start, columns, rows, computed_at)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (question_key, slice_start) DO NOTHING`,
			key, one.Start.UTC(), columns, payload, one.ComputedAt.UTC()); err != nil {
			return fmt.Errorf("keep slice %s: %w", one.Start.Format(time.RFC3339), err)
		}
	}
	return tx.Commit()
}

// PruneSlices drops buckets nothing has asked for in a year.
//
// A slice is worth keeping precisely because it does not expire, so this is not a lifetime — it is
// the garbage collection of windows nobody reads any more, and it is slow enough that a dashboard
// opened after a long holiday still finds its history.
func (s *Store) PruneSlices(ctx context.Context) (int, error) {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM dataset_slices WHERE computed_at < now() - interval '400 days'`)
	if err != nil {
		return 0, fmt.Errorf("prune slices: %w", err)
	}
	affected, _ := result.RowsAffected()
	return int(affected), nil
}
