package answers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// CachedAnswer is the answer to this question if one was computed recently enough to still be true.
//
// A miss and a failure are deliberately the same answer to the caller ("no"), because a cache that
// cannot read itself must not be able to fail a question: the worst a broken cache may do is cost
// the query it was meant to save.
func (r *Repo) CachedAnswer(ctx context.Context, key string) (*domain.QueryResult, error) {
	var payload []byte
	var computedAt time.Time
	err := r.db.QueryRowContext(ctx, `
		SELECT answer, computed_at FROM dataset_answers
		WHERE question_key = $1 AND expires_at > now()`, key).Scan(&payload, &computedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read cached answer: %w", err)
	}
	var answer domain.QueryResult
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&answer); err != nil {
		return nil, nil
	}
	answer.ComputedAt = computedAt.UTC()
	answer.Cached = true
	return &answer, nil
}

// CacheAnswer writes it back.
//
// An answer older than the one already stored is dropped rather than written. It used to be true
// that this could not happen — the caller had just computed it — and it stopped being true when a
// flight could be given up on: the run that was given up on may still be alive, and it finishes
// later holding an answer computed earlier. Ordering is the database's to enforce here, because it
// is the only thing that sees both writes.
func (r *Repo) CacheAnswer(ctx context.Context, key string, answer domain.QueryResult,
	bytes int, computedAt, expiresAt time.Time) error {
	payload, err := json.Marshal(answer)
	if err != nil {
		return fmt.Errorf("encode answer: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO dataset_answers (question_key, answer, bytes, computed_at, expires_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (question_key) DO UPDATE SET
			answer      = EXCLUDED.answer,
			bytes       = EXCLUDED.bytes,
			computed_at = EXCLUDED.computed_at,
			expires_at  = EXCLUDED.expires_at
		WHERE dataset_answers.computed_at < EXCLUDED.computed_at`,
		key, payload, bytes, computedAt, expiresAt)
	if err != nil {
		return fmt.Errorf("cache answer: %w", err)
	}
	return nil
}

// PruneAnswers drops what expired a while ago. A grace period rather than "expired": a row that
// expires between the read and the delete would be deleted twice, and the second delete is a scan
// of the index for nothing.
//
// It is also the only thing that cleans up after a dataset that no longer exists: a cache row is not
// bound to one, so nothing cascades — and nothing needs to, because the row stops being readable the
// moment it expires and stops existing a few minutes after that.
func (r *Repo) PruneAnswers(ctx context.Context) (int, error) {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM dataset_answers WHERE expires_at < now() - interval '10 minutes'`)
	if err != nil {
		return 0, fmt.Errorf("prune cached answers: %w", err)
	}
	affected, _ := result.RowsAffected()
	return int(affected), nil
}
