package data

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// CanQueryDataset answers whether this person may ask this dataset anything, in one workspace.
//
// A personal workspace asks about the person's own grant; a group's asks about a grant to that group.
// The caller checks workspace membership. Both the catalog and execution use the same data policy.
func (r *Repo) CanQueryDataset(ctx context.Context, dataset *domain.Dataset, userID, groupID string) (bool, error) {
	if userID == "" {
		return false, nil
	}
	var allowed bool
	clause, args := datasetListWhere(DatasetListParams{Home: &groupID, VisibleTo: userID})
	err := r.db.QueryRowContext(ctx, platformdb.Parametrize(`
		SELECT EXISTS (SELECT 1 FROM datasets d `+clause+` AND d.id = ? AND d.version = ?)`), append(args, dataset.ID, dataset.Version)...).Scan(&allowed)
	if err != nil {
		return false, fmt.Errorf("check dataset grant: %w", err)
	}
	return allowed, nil
}

// DatasetGrants is who may query one dataset, with names rather than uuids.
func (r *Repo) DatasetGrants(ctx context.Context, datasetID string) ([]domain.DatasourceGrant, error) {
	return readResourceGrants(ctx, r.db, "dataset_grants", "dataset_id", datasetID)
}

type rowsReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readResourceGrants(ctx context.Context, reader rowsReader, table, key, id string) ([]domain.DatasourceGrant, error) {
	rows, err := reader.QueryContext(ctx, `
		SELECT g.principal_type, g.principal_id,
			COALESCE(CASE g.principal_type WHEN 'user' THEN u.name ELSE t.name END, '')
		FROM `+table+` g
		LEFT JOIN users u ON g.principal_type = 'user' AND u.id = g.principal_id
		LEFT JOIN groups t ON g.principal_type = 'group' AND t.id = g.principal_id
		WHERE g.`+key+` = $1
		ORDER BY g.principal_type, 3, g.principal_id`, id)
	if err != nil {
		return nil, fmt.Errorf("list dataset grants: %w", err)
	}
	defer rows.Close()

	grants := make([]domain.DatasourceGrant, 0, 4)
	for rows.Next() {
		var grant domain.DatasourceGrant
		if err := rows.Scan(&grant.PrincipalType, &grant.PrincipalID, &grant.Name); err != nil {
			return nil, fmt.Errorf("scan dataset grant: %w", err)
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

// ReplaceDatasetGrants writes the whole list, for the same reason the connection's list is
// written whole: the page shows four names and the request says "these four".
func (r *Repo) ReplaceDatasetGrants(ctx context.Context, datasetID, grantedBy string,
	grants []domain.DatasourceGrant) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin dataset grant replace: %w", err)
	}
	defer tx.Rollback()

	if err := writeResourceGrants(ctx, tx, "dataset_grants", "dataset_id", datasetID, grantedBy, grants); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit dataset grant replace: %w", err)
	}
	return nil
}

// table and key are internal identifiers supplied by the dataset and domain grant repositories.
func writeResourceGrants(ctx context.Context, tx *sql.Tx, table, key, id, grantedBy string, grants []domain.DatasourceGrant) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM `+table+` WHERE `+key+` = $1`, id); err != nil {
		return fmt.Errorf("clear dataset grants: %w", err)
	}

	var author any
	if grantedBy != "" {
		author = grantedBy
	}
	for _, grant := range grants {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO `+table+` (`+key+`, principal_type, principal_id, granted_by)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (`+key+`, principal_type, principal_id) DO NOTHING`,
			id, string(grant.PrincipalType), grant.PrincipalID, author); err != nil {
			return fmt.Errorf("grant dataset to %s: %w", grant.PrincipalType, err)
		}
	}
	return nil
}
