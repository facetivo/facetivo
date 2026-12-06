package promquery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/facetivo/facetivo/server/internal/domain"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type repo struct{ db db.Conn }

type ConnectionRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const connectionColumns = `c.id,c.name,c.base_url,c.auth,c.credential IS NOT NULL,c.restricted,
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object('principalType',kind,'principalId',id,'name',name) ORDER BY kind, lower(name), id)
		FROM (
			SELECT 'group' AS kind, g.id, g.name FROM prometheus_connection_groups cg
			JOIN groups g ON g.id=cg.group_id WHERE cg.connection_id=c.id
			UNION ALL
			SELECT 'user' AS kind, u.id, coalesce(nullif(u.name,''),u.username) FROM prometheus_connection_users cu
			JOIN users u ON u.id=cu.user_id AND u.deleted_at IS NULL WHERE cu.connection_id=c.id
		) principals
	),'[]'), c.allow_personal,c.version`

const scopePredicate = `(NOT c.restricted OR CASE WHEN $1::text = '' THEN c.allow_personal OR EXISTS
	(SELECT 1 FROM prometheus_connection_users WHERE connection_id=c.id AND user_id=$2::uuid)
	ELSE EXISTS (SELECT 1 FROM prometheus_connection_groups WHERE connection_id=c.id AND group_id=NULLIF($1,'')::uuid) END)`

func scanConnection(row interface{ Scan(...any) error }, withSecret bool) (Connection, error) {
	var item Connection
	var auth, groups []byte
	fields := []any{&item.ID, &item.Name, &item.BaseURL, &auth, &item.HasCredential, &item.Restricted, &groups, &item.AllowPersonal, &item.Version}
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
	err := json.Unmarshal(groups, &item.Grants)
	return item, err
}

func (r repo) connection(ctx context.Context, id string) (Connection, error) {
	return scanConnection(r.db.QueryRowContext(ctx,
		`SELECT `+connectionColumns+`,credential FROM prometheus_connections c WHERE c.id=$1`, id), true)
}

func (r repo) scopedConnection(ctx context.Context, groupID, actorID, id string) (Connection, error) {
	return scanConnection(r.db.QueryRowContext(ctx, `SELECT `+connectionColumns+`,credential
		FROM prometheus_connections c WHERE `+scopePredicate+` AND c.id=$3`, groupID, actorID, id), true)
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

func (r repo) scopedConnections(ctx context.Context, groupID, actorID string) ([]ConnectionRef, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,name FROM prometheus_connections c WHERE `+scopePredicate+` ORDER BY lower(name),id`, groupID, actorID)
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

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Connection{}, err
	}
	defer tx.Rollback()
	args := []any{item.Name, item.BaseURL, auth, item.credential, item.AllowPersonal, item.Restricted}
	var row *sql.Row
	if id == "" {
		row = tx.QueryRowContext(ctx, `INSERT INTO prometheus_connections (name,base_url,auth,credential,allow_personal,restricted)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id,version,(credential IS NOT NULL)`, args...)
	} else {
		row = tx.QueryRowContext(ctx, `UPDATE prometheus_connections SET
			name=$1,base_url=$2,auth=$3,credential=$4,allow_personal=$5,restricted=$6,version=version+1
			WHERE id=$7 AND version=$8 RETURNING id,version,(credential IS NOT NULL)`, append(args, id, version)...)
	}
	if err := row.Scan(&item.ID, &item.Version, &item.HasCredential); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Connection{}, httpx.ErrConflict
		}
		return Connection{}, err
	}
	if err := replaceConnectionGrants(ctx, tx, item.ID, item.Grants); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23503" {
			return Connection{}, httpx.ValidationError(map[string]string{"grants": "One of the people or teams no longer exists."})
		}
		return Connection{}, err
	}
	saved, err := scanConnection(tx.QueryRowContext(ctx,
		`SELECT `+connectionColumns+` FROM prometheus_connections c WHERE c.id=$1`, item.ID), false)
	if err != nil {
		return Connection{}, err
	}
	return saved, tx.Commit()
}

func replaceConnectionGrants(ctx context.Context, tx *sql.Tx, connectionID string, grants []domain.DatasourceGrant) error {
	for _, target := range []struct{ kind, table, column string }{
		{"group", "prometheus_connection_groups", "group_id"},
		{"user", "prometheus_connection_users", "user_id"},
	} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+target.table+` WHERE connection_id=$1`, connectionID); err != nil {
			return err
		}
		var ids []string
		for _, grant := range grants {
			if string(grant.PrincipalType) == target.kind {
				ids = append(ids, grant.PrincipalID)
			}
		}
		if len(ids) > 0 {
			result, err := tx.ExecContext(ctx, `INSERT INTO `+target.table+` (connection_id,`+target.column+`)
				SELECT $1,id FROM unnest($2::uuid[]) AS selected(id)
				WHERE $3 <> 'user' OR EXISTS (SELECT 1 FROM users WHERE users.id=selected.id AND deleted_at IS NULL)`,
				connectionID, db.UUIDArray(ids), target.kind)
			if err != nil {
				return err
			}
			inserted, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if inserted != int64(len(ids)) {
				return httpx.ValidationError(map[string]string{"grants": "One of the selected users no longer exists."})
			}
		}
	}
	return nil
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
