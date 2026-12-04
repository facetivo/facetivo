package briefs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

const briefMetadata = `id::text, owner_id::text, COALESCE(group_id::text, ''), title, source, applicability,
	COALESCE(to_char(effective_from, 'YYYY-MM-DD'), ''), COALESCE(to_char(effective_until, 'YYYY-MM-DD'), ''),
	published, version, created_at, updated_at`
const briefColumns = briefMetadata + `, body`

// The partial indexes match the two ways of naming a workspace.
const briefHome = `((group_id IS NULL AND $2 = '' AND owner_id = $1::uuid) OR group_id = NULLIF($2, '')::uuid)`
const briefMatch = briefHome + ` AND (NOT $3::boolean OR published) AND ($4 = '' OR
	strpos(lower(title), lower($4)) > 0 OR strpos(lower(body), lower($4)) > 0 OR
	strpos(lower(source), lower($4)) > 0 OR strpos(lower(applicability), lower($4)) > 0)`

type Repo struct{ db platformdb.Conn }

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

type ListResult struct {
	Items    []domain.Brief `json:"items"`
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
}

func (r *Repo) list(ctx context.Context, ownerID, groupID, query string, published bool, page, pageSize int) (ListResult, error) {
	page, pageSize = platformdb.ClampPage(page, pageSize)
	result := ListResult{Page: page, PageSize: pageSize, Items: make([]domain.Brief, 0, pageSize)}
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM workspace_briefs WHERE `+briefMatch,
		ownerID, groupID, published, query).Scan(&result.Total); err != nil {
		return ListResult{}, err
	}
	// Reject an out-of-range page before multiplying a client-supplied offset.
	if result.Total == 0 || page-1 > (result.Total-1)/pageSize {
		return result, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+briefMetadata+` FROM workspace_briefs WHERE `+briefMatch+`
		ORDER BY CASE WHEN $4 <> '' AND strpos(lower(title), lower($4)) > 0 THEN 0 ELSE 1 END,
		updated_at DESC, id LIMIT $5 OFFSET $6`, ownerID, groupID, published, query, pageSize, (page-1)*pageSize)
	if err != nil {
		return ListResult{}, err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanBrief(rows, false)
		if err != nil {
			return ListResult{}, err
		}
		result.Items = append(result.Items, *item)
	}
	return result, rows.Err()
}

func (r *Repo) get(ctx context.Context, id string) (*domain.Brief, error) {
	return scanBrief(r.db.QueryRowContext(ctx, `SELECT `+briefColumns+` FROM workspace_briefs WHERE id = $1`, id), true)
}

func (r *Repo) published(ctx context.Context, ownerID, groupID, id string) (*domain.Brief, error) {
	return scanBrief(r.db.QueryRowContext(ctx, `SELECT `+briefColumns+` FROM workspace_briefs WHERE `+briefHome+
		` AND id = $3 AND published`, ownerID, groupID, id), true)
}

func (r *Repo) create(ctx context.Context, item domain.Brief) (*domain.Brief, error) {
	return scanBrief(r.db.QueryRowContext(ctx, `INSERT INTO workspace_briefs
		(id, owner_id, group_id, title, body, source, applicability, effective_from, effective_until, published, fingerprint)
		VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5, $6, $7, NULLIF($8, '')::date, NULLIF($9, '')::date, $10, $11)
		RETURNING `+briefColumns, item.ID, item.OwnerID, item.GroupID, item.Title, item.Body, item.Source,
		item.Applicability, item.EffectiveFrom, item.EffectiveUntil, item.Published, fingerprint(item)), true)
}

func (r *Repo) update(ctx context.Context, item domain.Brief, expectedVersion int64) (*domain.Brief, error) {
	return scanBrief(r.db.QueryRowContext(ctx, `UPDATE workspace_briefs SET
		title = $2, body = $3, source = $4, applicability = $5, effective_from = NULLIF($6, '')::date,
		effective_until = NULLIF($7, '')::date, published = $8, fingerprint = $9, version = version + 1, updated_at = now()
		WHERE id = $1 AND version = $10 RETURNING `+briefColumns, item.ID, item.Title, item.Body, item.Source,
		item.Applicability, item.EffectiveFrom, item.EffectiveUntil, item.Published, fingerprint(item), expectedVersion), true)
}

func (r *Repo) delete(ctx context.Context, id string, version int64) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM workspace_briefs WHERE id = $1 AND version = $2`, id, version)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return platformdb.ErrConflict
	}
	return nil
}

func (r *Repo) existing(ctx context.Context, ownerID, groupID string, fingerprints []string) (map[string]bool, error) {
	keys, err := json.Marshal(fingerprints)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT encode(fingerprint, 'hex') FROM workspace_briefs WHERE `+briefHome+
		` AND fingerprint IN (SELECT decode(value, 'hex') FROM jsonb_array_elements_text($3::jsonb))`, ownerID, groupID, keys)
	if err != nil {
		return nil, err
	}
	return scanSet(rows)
}

type importEntry struct {
	domain.Brief
	Fingerprint string `json:"fingerprint"`
}

func (r *Repo) importBatch(ctx context.Context, ownerID, groupID string, entries []importEntry) (map[string]bool, error) {
	batch, err := json.Marshal(entries)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `INSERT INTO workspace_briefs
		(id, owner_id, group_id, title, body, source, applicability, effective_from, effective_until, published, fingerprint)
		SELECT id, $1::uuid, NULLIF($2, '')::uuid, title, body, source, applicability,
		"effectiveFrom", "effectiveUntil", published, decode(fingerprint, 'hex')
		FROM jsonb_to_recordset($3::jsonb) AS entries (id uuid, title text, body text, source text, applicability text,
		"effectiveFrom" date, "effectiveUntil" date, published boolean, fingerprint text)
		ON CONFLICT DO NOTHING RETURNING id::text`, ownerID, groupID, batch)
	if err != nil {
		return nil, err
	}
	return scanSet(rows)
}

func scanSet(rows *sql.Rows) (map[string]bool, error) {
	defer rows.Close()
	values := map[string]bool{}
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values[value] = true
	}
	return values, rows.Err()
}

func scanBrief(row interface{ Scan(...any) error }, body bool) (*domain.Brief, error) {
	var item domain.Brief
	values := []any{&item.ID, &item.OwnerID, &item.GroupID, &item.Title, &item.Source, &item.Applicability,
		&item.EffectiveFrom, &item.EffectiveUntil, &item.Published, &item.Version, &item.CreatedAt, &item.UpdatedAt}
	if body {
		values = append(values, &item.Body)
	}
	err := row.Scan(values...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}
