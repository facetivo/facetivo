package store

import (
	"context"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// StartQuery writes the record before the statement runs.
//
// Before, not after, because the interesting case is the one that never finishes: a query that
// was accepted and then lost — to a deadline, a crash, a caller that stopped waiting — leaves a
// row saying so, rather than leaving nothing. It is also what makes the history useful while it
// is happening instead of only afterwards.
func (s *Store) StartQuery(ctx context.Context, query domain.Query) (*domain.Query, error) {
	id := newID()
	created := time.Now().UTC()

	// Nullable references: a query is not a reason to keep a conversation or an account alive,
	// and an empty string is not what the foreign keys want.
	nullable := func(value string) any {
		if value == "" {
			return nil
		}
		return value
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO queries (id, datasource_id, actor_id, conversation_id, source, statement,
			status, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, query.DataSourceID, nullable(query.ActorID), nullable(query.ConversationID),
		query.Source, query.Statement, string(domain.QueryRunning), created)
	if err != nil {
		return nil, fmt.Errorf("start query: %w", err)
	}
	query.ID = id
	query.Status = domain.QueryRunning
	query.CreatedAt = created
	return &query, nil
}

// FinishQuery writes the outcome onto the record that was already there. One statement, no
// transaction: it either lands or the row is left saying `running`, which is the truth.
func (s *Store) FinishQuery(ctx context.Context, id string, status domain.QueryStatus,
	failure string, rows int, truncated bool, elapsed time.Duration) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE queries
		SET status = $2, error = $3, row_count = $4, truncated = $5, elapsed_ms = $6,
			finished_at = now()
		WHERE id = $1`,
		id, string(status), failure, rows, truncated, elapsed.Milliseconds())
	if err != nil {
		return fmt.Errorf("finish query: %w", err)
	}
	return nil
}

// ReachableDataSources is what this person may query, as `datasource_list` hands it over.
//
// Filtered by the same rule the query itself is checked against: the list may not name a
// connection the run would then be refused. Not cached and not paged — a caller that asks what it
// can reach is asking a question with a short answer.
func (s *Store) ReachableDataSources(ctx context.Context,
	actorID string) ([]domain.DataSourceSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.slug, d.name, d.engine, d.database_name
		FROM datasources d
		WHERE d.enabled AND (
			NOT d.restricted
			OR EXISTS (
				SELECT 1 FROM datasource_grants g
				WHERE g.datasource_id = d.id
				  AND ((g.principal_type = 'user' AND g.principal_id = $1)
				    OR (g.principal_type = 'group' AND g.principal_id IN (
				          SELECT m.group_id FROM group_members m WHERE m.user_id = $1))))
		)
		ORDER BY d.slug`, actorID)
	if err != nil {
		return nil, fmt.Errorf("list reachable data sources: %w", err)
	}
	defer rows.Close()

	items := make([]domain.DataSourceSummary, 0, 8)
	for rows.Next() {
		var item domain.DataSourceSummary
		if err := rows.Scan(&item.Slug, &item.Name, &item.Engine, &item.Database); err != nil {
			return nil, fmt.Errorf("scan reachable data source: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// DataSourceBySlug resolves what a model named. A slug is what travels in a prompt and in a
// tool call: an id is a uuid, and nobody types one into a statement.
func (s *Store) DataSourceBySlug(ctx context.Context, slug string) (*domain.DataSource, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+datasourceColumns+` FROM datasources d WHERE d.slug = $1`, slug)
	return scanDataSource(row)
}
