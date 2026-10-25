package store

import (
	"context"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// CanQueryDataset answers whether this person may ask this dataset anything.
//
// A dataset gate is checked after the connection's, never instead of it: a restricted dataset
// narrows who may look at one table, and it cannot widen who may reach the database it lives in.
// A direct grant, or a grant to a group the person belongs to — same rule as the connection.
// CanQueryDataset answers for one workspace: a personal one asks about the person's own grant, a
// group's asks about that group's. A grant held by the person does not travel into a group.
func (s *Store) CanQueryDataset(ctx context.Context, datasetID, userID, groupID string) (bool, error) {
	if userID == "" {
		return false, nil
	}
	var allowed bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM dataset_grants g
			WHERE g.dataset_id = $1
			  AND (($3 = '' AND g.principal_type = 'user' AND g.principal_id = $2)
			    OR ($3 <> '' AND g.principal_type = 'group'
			        AND g.principal_id = NULLIF($3, '')::uuid))
		)`, datasetID, userID, groupID).Scan(&allowed)
	if err != nil {
		return false, fmt.Errorf("check dataset grant: %w", err)
	}
	return allowed, nil
}

// DatasetGrants is who may query one dataset, with names rather than uuids.
func (s *Store) DatasetGrants(ctx context.Context, datasetID string) ([]domain.DatasourceGrant, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.principal_type, g.principal_id,
			COALESCE(CASE g.principal_type WHEN 'user' THEN u.name ELSE t.name END, '')
		FROM dataset_grants g
		LEFT JOIN users u ON g.principal_type = 'user' AND u.id = g.principal_id
		LEFT JOIN groups t ON g.principal_type = 'group' AND t.id = g.principal_id
		WHERE g.dataset_id = $1
		ORDER BY g.principal_type, 3`, datasetID)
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
func (s *Store) ReplaceDatasetGrants(ctx context.Context, datasetID, grantedBy string,
	grants []domain.DatasourceGrant) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin dataset grant replace: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM dataset_grants WHERE dataset_id = $1`, datasetID); err != nil {
		return fmt.Errorf("clear dataset grants: %w", err)
	}

	var author any
	if grantedBy != "" {
		author = grantedBy
	}
	for _, grant := range grants {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO dataset_grants (dataset_id, principal_type, principal_id, granted_by)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (dataset_id, principal_type, principal_id) DO NOTHING`,
			datasetID, string(grant.PrincipalType), grant.PrincipalID, author); err != nil {
			return fmt.Errorf("grant dataset to %s: %w", grant.PrincipalType, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit dataset grant replace: %w", err)
	}
	return nil
}
