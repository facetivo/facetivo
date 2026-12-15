package definitions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const dataDefinitionFields = `v.name, v.kind, v.description, v.expression, v.labels, v.version, v.requires`
const dataDefinitionJoin = ` FROM dataset_definitions d JOIN dataset_definition_versions v
	USING (scope_type, scope_id, dataset_id, name)
	WHERE d.scope_type = $1 AND d.scope_id = $2 AND d.dataset_id = $3`

type Scope struct {
	Kind domain.PrincipalType
	ID   string
}

// An empty group means the signed-in person's own workspace.
func ForWorkspace(actor *domain.User, groupID string) Scope {
	if groupID == "" {
		return Scope{domain.PrincipalUser, actor.ID}
	}
	return Scope{domain.PrincipalGroup, groupID}
}

func scanDataDefinition(from interface{ Scan(...any) error }) (domain.DataDefinition, error) {
	var item domain.DataDefinition
	var labels, rule []byte
	if err := from.Scan(&item.Name, &item.Kind, &item.Description, &item.Expression, &labels, &item.Version, &rule); err != nil {
		return item, err
	}
	item.Labels = platformdb.DecodeTextMap(labels)
	if rule != nil {
		if err := json.Unmarshal(rule, &item.Requires); err != nil {
			return item, err
		}
	}
	return item, nil
}

func (r *Repo) List(ctx context.Context, scope Scope, datasetID string) ([]domain.DataDefinition, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT "+dataDefinitionFields+dataDefinitionJoin+
		" AND NOT d.retired AND v.version = d.version ORDER BY v.name", scope.Kind, scope.ID, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.DataDefinition, 0)
	for rows.Next() {
		item, err := scanDataDefinition(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repo) Get(ctx context.Context, scope Scope, datasetID, name string, version int64) (domain.DataDefinition, error) {
	return scanDataDefinition(r.db.QueryRowContext(ctx, "SELECT "+dataDefinitionFields+dataDefinitionJoin+`
		AND d.name = $4 AND (($5::bigint = 0 AND NOT d.retired AND v.version = d.version) OR v.version = $5)`,
		scope.Kind, scope.ID, datasetID, name, version))
}

func (r *Repo) Save(ctx context.Context, scope Scope, datasetID string, item domain.DataDefinition,
	expectedVersion int64) (domain.DataDefinition, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return item, err
	}
	defer tx.Rollback()
	platformLocale, err := contentlanguage.Lock(ctx, tx)
	if err != nil {
		return item, err
	}
	if len(item.Labels) > 0 && platformLocale != "" && item.Labels[platformLocale] == "" {
		return item, httpx.ValidationError(map[string]string{"labels": contentlanguage.MissingTranslation})
	}
	if err := lockDefinitions(ctx, tx, datasetID); err != nil {
		return item, err
	}
	if expectedVersion == 0 {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO dataset_definitions (group_id, owner_id, dataset_id, name, version)
			VALUES (CASE WHEN $1 = 'group' THEN $2::uuid END, CASE WHEN $1 = 'user' THEN $2::uuid END, $3, $4, 1)
			ON CONFLICT (scope_type, scope_id, dataset_id, name) DO UPDATE
			SET version = dataset_definitions.version + 1, retired = false
			WHERE dataset_definitions.retired RETURNING version`,
			scope.Kind, scope.ID, datasetID, item.Name).Scan(&item.Version)
	} else {
		err = tx.QueryRowContext(ctx, `
			UPDATE dataset_definitions SET version = version + 1
			WHERE scope_type = $1 AND scope_id = $2 AND dataset_id = $3
			AND name = $4 AND version = $5 AND NOT retired RETURNING version`,
			scope.Kind, scope.ID, datasetID, item.Name, expectedVersion).Scan(&item.Version)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return item, httpx.ErrConflict
	}
	if err != nil {
		return item, err
	}
	rule, err := prepareRequirements(ctx, tx, scope, datasetID, &item, expectedVersion)
	if err != nil {
		return item, err
	}
	// Clients that omit labels on update keep the display names from the previous revision.
	var labels []byte
	if item.Labels != nil {
		labels = platformdb.EncodeTextMap(item.Labels)
	}
	if err = tx.QueryRowContext(ctx, `
		INSERT INTO dataset_definition_versions (scope_type, scope_id, dataset_id, name, version, kind, description, expression, labels, requires)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, COALESCE($9::jsonb, (
			SELECT labels FROM dataset_definition_versions
			WHERE scope_type = $1 AND scope_id = $2 AND dataset_id = $3 AND name = $4 AND version = $10
		), '{}'::jsonb),$11) RETURNING labels`, scope.Kind, scope.ID, datasetID, item.Name, item.Version, item.Kind,
		item.Description, item.Expression, labels, expectedVersion, rule).Scan(&labels); err != nil {
		return item, err
	}
	item.Labels = platformdb.DecodeTextMap(labels)
	return item, tx.Commit()
}

type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

func (r *Repo) Retire(ctx context.Context, scope Scope, datasetID, name string, expectedVersion int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := lockDefinitions(ctx, tx, datasetID); err != nil {
		return err
	}
	if err := checkDependents(ctx, tx, scope, datasetID, name); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `
        UPDATE dataset_definitions SET retired = true
		WHERE scope_type = $1 AND scope_id = $2 AND dataset_id = $3
		AND name = $4 AND version = $5 AND NOT retired`, scope.Kind, scope.ID, datasetID, name, expectedVersion)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil {
		return err
	} else if count == 0 {
		return httpx.ErrConflict
	}
	return tx.Commit()
}
