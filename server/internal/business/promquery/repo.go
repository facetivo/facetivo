package promquery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type repo struct{ db db.Conn }

type ConnectionRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const connectionColumns = `c.id,c.name,c.base_url,c.auth,c.credential IS NOT NULL,
	COALESCE((SELECT jsonb_agg(group_id ORDER BY group_id) FROM prometheus_connection_groups WHERE connection_id=c.id),'[]'),
	c.allow_personal,c.version`
const scopePredicate = `(CASE WHEN $1::text = '' THEN c.allow_personal ELSE EXISTS
	(SELECT 1 FROM prometheus_connection_groups WHERE connection_id=c.id AND group_id=NULLIF($1,'')::uuid) END)`

func scanConnection(row interface{ Scan(...any) error }, withSecret bool) (Connection, error) {
	var item Connection
	var auth, groups []byte
	fields := []any{&item.ID, &item.Name, &item.BaseURL, &auth, &item.HasCredential, &groups, &item.AllowPersonal, &item.Version}
	if withSecret {
		fields = append(fields, &item.credential)
	}
	if err := row.Scan(fields...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Connection{}, httpx.ErrNotFound
		}
		return Connection{}, err
	}
	if err := json.Unmarshal(auth, &item.Auth); err != nil {
		return Connection{}, err
	}
	err := json.Unmarshal(groups, &item.GroupIDs)
	return item, err
}

func (r repo) connection(ctx context.Context, id string) (Connection, error) {
	return scanConnection(r.db.QueryRowContext(ctx,
		`SELECT `+connectionColumns+`,credential FROM prometheus_connections c WHERE c.id=$1`, id), true)
}

func (r repo) scopedConnection(ctx context.Context, groupID, id string) (Connection, error) {
	return scanConnection(r.db.QueryRowContext(ctx, `SELECT `+connectionColumns+`,credential
		FROM prometheus_connections c WHERE `+scopePredicate+` AND c.id=$2`, groupID, id), true)
}

func (r repo) listConnections(ctx context.Context) ([]Connection, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+connectionColumns+` FROM prometheus_connections c ORDER BY lower(name),id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Connection{}
	for rows.Next() {
		item, err := scanConnection(rows, false)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r repo) scopedConnections(ctx context.Context, groupID string) ([]ConnectionRef, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,name FROM prometheus_connections c WHERE `+scopePredicate+` ORDER BY lower(name),id`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ConnectionRef{}
	for rows.Next() {
		var item ConnectionRef
		if err := rows.Scan(&item.ID, &item.Name); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r repo) saveConnection(ctx context.Context, id string, item Connection, version int64) (Connection, error) {
	auth, err := json.Marshal(item.Auth)
	if err != nil {
		return Connection{}, err
	}
	groups, err := json.Marshal(item.GroupIDs)
	if err != nil {
		return Connection{}, err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Connection{}, err
	}
	defer tx.Rollback()
	args := []any{item.Name, item.BaseURL, auth, item.credential, item.AllowPersonal}
	var row *sql.Row
	if id == "" {
		row = tx.QueryRowContext(ctx, `INSERT INTO prometheus_connections (name,base_url,auth,credential,allow_personal)
			VALUES ($1,$2,$3,$4,$5) RETURNING id,version,(credential IS NOT NULL)`, args...)
	} else {
		row = tx.QueryRowContext(ctx, `UPDATE prometheus_connections SET
			name=$1,base_url=$2,auth=$3,credential=$4,allow_personal=$5,version=version+1
			WHERE id=$6 AND version=$7 RETURNING id,version,(credential IS NOT NULL)`, append(args, id, version)...)
	}
	if err := row.Scan(&item.ID, &item.Version, &item.HasCredential); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Connection{}, httpx.ErrConflict
		}
		return Connection{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM prometheus_connection_groups WHERE connection_id=$1`, item.ID); err != nil {
		return Connection{}, err
	}
	if len(item.GroupIDs) > 0 {
		_, err := tx.ExecContext(ctx, `INSERT INTO prometheus_connection_groups (connection_id,group_id)
			SELECT $1,value::uuid FROM jsonb_array_elements_text($2::jsonb)`, item.ID, groups)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23503" {
			return Connection{}, httpx.ValidationError(map[string]string{"groupIds": "One of these workspaces no longer exists."})
		}
		if err != nil {
			return Connection{}, err
		}
	}
	return item, tx.Commit()
}

func (r repo) deleteConnection(ctx context.Context, id string, version int64) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM prometheus_connections c WHERE c.id=$1 AND version=$2`, id, version)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err == nil && affected == 0 {
		return httpx.ErrConflict
	}
	return err
}
