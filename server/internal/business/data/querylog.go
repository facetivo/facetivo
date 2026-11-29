package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// StartQuery writes the record before the statement runs.
//
// Before, not after, because the interesting case is the one that never finishes: a query that
// was accepted and then lost — to a deadline, a crash, a caller that stopped waiting — leaves a
// row saying so, rather than leaving nothing. It is also what makes the history useful while it
// is happening instead of only afterwards.
func (r *Repo) StartQuery(ctx context.Context, query domain.Query) (*domain.Query, error) {
	id := platformdb.NewID()
	created := time.Now().UTC()

	// Nullable references: a query is not a reason to keep a conversation or an account alive,
	// and an empty string is not what the foreign keys want.
	nullable := func(value string) any {
		if value == "" {
			return nil
		}
		return value
	}

	slugs := "[]"
	if len(query.DatasetSlugs) > 0 {
		encoded, err := json.Marshal(query.DatasetSlugs)
		if err != nil {
			return nil, err
		}
		slugs = string(encoded)
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO queries (id, datasource_id, datasource_slug, dataset_id, dataset_slug, actor_id,
			conversation_id, source, statement, status, created_at, dataset_ids, dataset_slugs)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9, $10, $11, $12::uuid[], $13::jsonb)`,
		// A question about a table dataset alone has no connection to name: the rows came from here.
		id, nullable(query.DataSourceID), query.DataSourceSlug, query.DatasetID, query.DatasetSlug,
		nullable(query.ActorID), nullable(query.ConversationID),
		query.Source, query.Statement, string(domain.QueryRunning), created, platformdb.UUIDArray(query.DatasetIDs), slugs)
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
func (r *Repo) FinishQuery(ctx context.Context, id string, status domain.QueryStatus,
	failure string, rows int, truncated bool, elapsed time.Duration) error {
	_, err := r.db.ExecContext(ctx, `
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
func (r *Repo) ReachableDataSources(ctx context.Context,
	actorID string, groups []string) ([]domain.DataSourceSummary, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT d.slug, d.name, d.engine, d.database_name
		FROM datasources d
		WHERE d.enabled AND (
			NOT d.restricted
			OR EXISTS (
				SELECT 1 FROM datasource_grants g
				WHERE g.datasource_id = d.id
				  AND ((g.principal_type = 'user' AND g.principal_id = $1)
				    OR (g.principal_type = 'group' AND g.principal_id = ANY($2::uuid[]))))
		)
		ORDER BY d.slug`, actorID, platformdb.UUIDArray(groups))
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
func (r *Repo) DataSourceBySlug(ctx context.Context, slug string) (*domain.DataSource, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+datasourceColumns+` FROM datasources d WHERE d.slug = $1`, slug)
	return scanDataSource(row)
}

// QueryFilter narrows the query trail. The two are read differently on purpose: this trail is
// written once per statement — thousands a day — while a change to a definition is rare. They are
// kept, read and eventually archived on different clocks.
type QueryFilter struct {
	DatasetID    string
	DataSourceID string
	ActorID      string
	Status       string
	// Q is a substring of the statement, read literally: "what touched this table" is a search for
	// a name, and a name that happens to contain `%` is still a name.
	Q string
	// MinElapsedMS is the floor on how long a statement took, zero for no floor. A slow query is the
	// one thing this trail is read for that no other filter expresses: the name is right, the answer
	// is right, it just took nine seconds.
	MinElapsedMS int
	From         time.Time
	To           time.Time
	// Sort names the column the page is read in, and Asc flips it. A log is read down a column —
	// which one took longest, which dataset is busiest — so the order is the reader's, not the
	// writer's. Anything not in the list falls back to newest first.
	Sort string
	Asc  bool
	// MinRows is a floor on how many rows a statement returned, zero for no floor. A statement that
	// returned nothing and a statement that returned a million are both worth finding, and only one
	// of them was expressible before.
	MinRows int
	Limit   int
	Offset  int
}

// queryOrder is the allowlist the sort names go through: the value reaches SQL, so it may only ever
// be one of these.
func queryOrder(sort string, asc bool) string {
	// Every column but the statement itself: it is the widest text in the table and the one nobody
	// sorts a log by. Qualifiers, because the outer statement reads two tables.
	column := "q.created_at"
	switch sort {
	case "dataset":
		column = "COALESCE(NULLIF(q.dataset_slug, ''), q.dataset_slugs ->> 0, '')"
	case "source":
		column = "coalesce(q.datasource_slug, '')"
	case "status":
		column = "q.status"
	case "actor":
		column = "coalesce(u.username, '')"
	case "elapsed":
		column = "q.elapsed_ms"
	case "rows":
		column = "q.row_count"
	}
	if asc {
		return column + " ASC, id"
	}
	return column + " DESC, id"
}

// queryWhere is the narrowing both the page and its count read.
const queryWhere = `($1 = '' OR dataset_id = NULLIF($1, '')::uuid OR dataset_ids @> ARRAY[NULLIF($1, '')::uuid])
		  AND ($2 = '' OR datasource_id = NULLIF($2, '')::uuid)
		  AND ($3 = '' OR actor_id = NULLIF($3, '')::uuid)
		  AND ($4 = '' OR status = $4)
		  AND ($5::timestamptz IS NULL OR created_at >= $5)
		  AND ($6::timestamptz IS NULL OR created_at <= $6)
		  AND ($7 = '' OR position(lower($7) in lower(statement)) > 0)
		  AND ($8::int IS NULL OR elapsed_ms >= $8)
		  AND ($9::int IS NULL OR row_count >= $9)`

// slowSince is the floor as a filter, absent rather than zero: every statement takes at least no time,
// and a floor of zero would be a filter that matches everything while looking like one that matches
// nothing.
func slowSince(milliseconds int) any {
	if milliseconds <= 0 {
		return nil
	}
	return milliseconds
}

// CountQueries is how many statements the filter matches: a trail read by clicking "older" is a trail
// nobody knows the length of.
func (r *Repo) CountQueries(ctx context.Context, filter QueryFilter) (int, error) {
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM queries WHERE `+queryWhere,
		filter.DatasetID, filter.DataSourceID, filter.ActorID, filter.Status,
		zeroToNil(filter.From), zeroToNil(filter.To), filter.Q,
		slowSince(filter.MinElapsedMS), slowSince(filter.MinRows)).Scan(&total); err != nil {
		return 0, fmt.Errorf("count queries: %w", err)
	}
	return total, nil
}

// ListQueries reads the trail newest first. It reads the database only: rows older than the hot
// window are in the archive.
func (r *Repo) ListQueries(ctx context.Context, filter QueryFilter) ([]domain.Query, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT q.id, coalesce(q.datasource_id::text, ''), q.datasource_slug,
			coalesce(q.dataset_id::text, ''), q.dataset_slug, q.dataset_slugs, coalesce(q.actor_id::text, ''),
			coalesce(u.username, ''),
			coalesce(q.conversation_id::text, ''), q.source, q.statement, q.status, q.error,
			q.row_count, q.truncated, q.elapsed_ms, q.created_at, q.finished_at
		FROM (SELECT * FROM queries WHERE `+queryWhere+`) q
		LEFT JOIN users u ON u.id = q.actor_id
		ORDER BY `+queryOrder(filter.Sort, filter.Asc)+`
		LIMIT $10 OFFSET $11`,
		filter.DatasetID, filter.DataSourceID, filter.ActorID, filter.Status,
		zeroToNil(filter.From), zeroToNil(filter.To), filter.Q,
		slowSince(filter.MinElapsedMS), slowSince(filter.MinRows), limit, filter.Offset)
	if err != nil {
		return nil, fmt.Errorf("list queries: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Query, 0, limit)
	for rows.Next() {
		var item domain.Query
		var status string
		var slugs []byte
		var finished sql.NullTime
		if err := rows.Scan(&item.ID, &item.DataSourceID, &item.DataSourceSlug, &item.DatasetID,
			&item.DatasetSlug, &slugs, &item.ActorID, &item.ActorName, &item.ConversationID, &item.Source, &item.Statement,
			&status, &item.Error, &item.RowCount, &item.Truncated, &item.ElapsedMS,
			&item.CreatedAt, &finished); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(slugs, &item.DatasetSlugs); err != nil {
			return nil, fmt.Errorf("scan query datasets: %w", err)
		}
		item.Status = domain.QueryStatus(status)
		if finished.Valid {
			at := finished.Time
			item.FinishedAt = &at
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// PruneQueries drops statement records older than the hot window.
//
// The query trail is a log: thousands of rows a day, read for "what touched this table" and not for
// "who decided this". It is the one that gets deleted for age. The audit trail next door is not —
// deleting the head of a digest chain is deleting the proof that the rest of it is intact, and it
// grows by a handful of rows a week, which Postgres can hold for years.
func (r *Repo) PruneQueries(ctx context.Context, before time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `DELETE FROM queries WHERE created_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("prune queries: %w", err)
	}
	return result.RowsAffected()
}
