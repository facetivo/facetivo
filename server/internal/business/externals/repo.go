package externals

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const columns = `id,owner_id,COALESCE(group_id::text,''),name,kind,endpoint,spec,auth,credential,operations,version,auth_version`

type row interface{ Scan(...any) error }

func scan(row row) (Connection, error) {
	var item Connection
	var auth, operations []byte
	err := row.Scan(&item.ID, &item.ownerID, &item.groupID, &item.Name, &item.Kind, &item.Endpoint, &item.spec,
		&auth, &item.sealed, &operations, &item.Version, &item.authVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return item, httpx.ErrNotFound
	}
	if err != nil {
		return item, err
	}
	item.HasCredential = len(item.sealed) > 0
	item.HasSpec = item.spec != ""
	item.Auth, err = readJSON[Auth](auth)
	if err == nil {
		item.Operations, err = readJSON[[]Operation](operations)
	}
	if item.Operations == nil {
		item.Operations = []Operation{}
	}
	return item, err
}

func (s *Service) load(ctx context.Context, id string) (Connection, error) {
	return scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM external_tool_connections WHERE id=$1`, id))
}

func (s *Service) list(ctx context.Context, actor *domain.User, group string) ([]Connection, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM external_tool_connections
		WHERE ($2='' AND group_id IS NULL AND owner_id=$1)
		   OR ($2<>'' AND group_id::text=$2)
		ORDER BY lower(name),id`, actor.ID, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Connection{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Service) save(ctx context.Context, item Connection, create bool) (Connection, error) {
	auth, err := jsonBytes(item.Auth)
	if err != nil {
		return Connection{}, err
	}
	ops, err := jsonBytes(item.Operations)
	if err != nil {
		return Connection{}, err
	}
	if create {
		return scan(s.db.QueryRowContext(ctx, `INSERT INTO external_tool_connections
			(id,owner_id,group_id,name,kind,endpoint,spec,auth,credential,operations)
			VALUES ($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9,$10)
			RETURNING `+columns, platformdb.NewID(), item.ownerID, item.groupID, item.Name, item.Kind, item.Endpoint, item.spec, auth, item.sealed, ops))
	}
	saved, err := scan(s.db.QueryRowContext(ctx, `UPDATE external_tool_connections
		SET name=$2,endpoint=$3,spec=$4,auth=$5,credential=$6,operations=$7,auth_version=$8,version=version+1
		WHERE id=$1 AND version=$9 RETURNING `+columns, item.ID, item.Name, item.Endpoint, item.spec, auth, item.sealed, ops, item.authVersion, item.Version))
	if errors.Is(err, httpx.ErrNotFound) {
		err = httpx.ErrConflict
	}
	return saved, err
}

func expectChanged(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return httpx.ErrConflict
	}
	return err
}

type grant struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	GroupID   string    `json:"groupId,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type oauthSession struct {
	ConnectionID string
	UserID       string
	CallID       string
	CallVersion  int64
	AuthVersion  int64
	Verifier     []byte
}
