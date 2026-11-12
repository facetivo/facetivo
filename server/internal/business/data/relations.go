package data

import (
	"context"
	"fmt"
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Relate records that two datasets may be joined. Relating a pair that is already related is a
// no-op: the decision is the same decision.
func (r *Repo) Relate(ctx context.Context, low, high, actor string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO dataset_relations (low_dataset, high_dataset, created_by)
		 VALUES ($1, $2, $3)
		 ON CONFLICT (low_dataset, high_dataset) DO NOTHING`,
		low, high, actor)
	if err != nil {
		return fmt.Errorf("record a relation: %w", err)
	}
	return nil
}

// Unrelate forgets one, which is the only way a pair stops being joinable.
func (r *Repo) Unrelate(ctx context.Context, low, high string) error {
	_, err := r.db.ExecContext(ctx,
		`DELETE FROM dataset_relations WHERE low_dataset = $1 AND high_dataset = $2`, low, high)
	if err != nil {
		return fmt.Errorf("remove a relation: %w", err)
	}
	return nil
}

// Relations lists what one dataset is joined with, in either direction.
func (r *Repo) Relations(ctx context.Context, id string) ([]domain.DatasetRelation, error) {
	// The names travel with the pair: a panel that shows two uuids is a panel nobody can check a
	// relation in.
	rows, err := r.db.QueryContext(ctx,
		`SELECT r.low_dataset, r.high_dataset, r.created_at::text, low.name, high.name
		   FROM dataset_relations r
		   JOIN datasets low ON low.id = r.low_dataset
		   JOIN datasets high ON high.id = r.high_dataset
		  WHERE r.low_dataset = $1 OR r.high_dataset = $1
		  ORDER BY r.created_at DESC`, id)
	if err != nil {
		return nil, fmt.Errorf("list relations: %w", err)
	}
	defer rows.Close()
	found := make([]domain.DatasetRelation, 0, 4)
	for rows.Next() {
		var one domain.DatasetRelation
		if err := rows.Scan(&one.Low, &one.High, &one.CreatedAt, &one.LowName, &one.HighName); err != nil {
			return nil, err
		}
		found = append(found, one)
	}
	return found, rows.Err()
}

// Related reports whether two datasets may be joined: a relation naming the pair, or one of the two
// declared open.
//
// One row per pair, so the answer does not depend on which side the question named first. The open
// flag is one-sided: a dimension table says anybody may read it, not that it may read anybody.
func (r *Repo) Related(ctx context.Context, a, b string) (bool, error) {
	low, high := a, b
	if low > high {
		low, high = high, low
	}
	var found bool
	err := r.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM dataset_relations
		                 WHERE low_dataset = $1 AND high_dataset = $2)
		     OR EXISTS (SELECT 1 FROM datasets
		                 WHERE id IN ($1, $2) AND open_to_join)`, low, high).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("read a relation: %w", err)
	}
	return found, nil
}

// Relate is the service side: both datasets have to be readable by this person, and a dataset is
// never related to itself.
//
// Addressed by id, not by slug: the relation is stored against ids, and a slug is a thing that gets
// renamed.
func (s *DatasetService) Relate(ctx context.Context, actor *domain.User, id, other string) error {
	one, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	two, err := s.Get(ctx, other)
	if err != nil {
		return err
	}
	if one.ID == two.ID {
		return httpx.NewError(http.StatusBadRequest, "invalid_input", "A dataset cannot be related to itself.")
	}
	low, high := one.ID, two.ID
	if low > high {
		low, high = high, low
	}
	return s.repo.Relate(ctx, low, high, actor.ID)
}

// Unrelate removes one pair.
func (s *DatasetService) Unrelate(ctx context.Context, actor *domain.User, id, other string) error {
	one, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	two, err := s.Get(ctx, other)
	if err != nil {
		return err
	}
	low, high := one.ID, two.ID
	if low > high {
		low, high = high, low
	}
	return s.repo.Unrelate(ctx, low, high)
}

// Relations is what one dataset may be joined with.
func (s *DatasetService) Relations(ctx context.Context, actor *domain.User, id string) ([]domain.DatasetRelation, error) {
	one, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.repo.Relations(ctx, one.ID)
}
