package data

import (
	"context"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// CanQueryDatasource answers the only question a query asks about grants: may this person reach
// this connection.
//
// One statement, because it is on the path of every tool call: a direct grant, or a grant to a
// group the person belongs to. A restricted connection with no matching row is closed, which is
// what "restricted" means — there is no second default to remember.
func (r *Repo) CanQueryDatasource(ctx context.Context, datasourceID, userID string) (bool, error) {
	if userID == "" {
		return false, nil
	}
	var allowed bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM datasource_grants g
			WHERE g.datasource_id = $1
			  AND ((g.principal_type = 'user' AND g.principal_id = $2)
			    OR (g.principal_type = 'group' AND g.principal_id IN (
			          SELECT m.group_id FROM group_members m WHERE m.user_id = $2)))
		)`, datasourceID, userID).Scan(&allowed)
	if err != nil {
		return false, fmt.Errorf("check data source grant: %w", err)
	}
	return allowed, nil
}

// DatasourceGrants is who may query through one connection, with names.
//
// Read for a page rather than for a check, which is why it is allowed to join: a list of uuids
// is a list nobody can act on, and the ids are the only thing the grants table knows.
func (r *Repo) DatasourceGrants(ctx context.Context, datasourceID string) ([]domain.DatasourceGrant, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT g.principal_type, g.principal_id,
			COALESCE(CASE g.principal_type WHEN 'user' THEN u.name ELSE t.name END, '')
		FROM datasource_grants g
		LEFT JOIN users u ON g.principal_type = 'user' AND u.id = g.principal_id
		LEFT JOIN groups t ON g.principal_type = 'group' AND t.id = g.principal_id
		WHERE g.datasource_id = $1
		ORDER BY g.principal_type, 3`, datasourceID)
	if err != nil {
		return nil, fmt.Errorf("list data source grants: %w", err)
	}
	defer rows.Close()

	grants := make([]domain.DatasourceGrant, 0, 4)
	for rows.Next() {
		var grant domain.DatasourceGrant
		if err := rows.Scan(&grant.PrincipalType, &grant.PrincipalID, &grant.Name); err != nil {
			return nil, fmt.Errorf("scan data source grant: %w", err)
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

// ReplaceDatasourceGrants writes the whole list, in one transaction.
//
// Replace rather than add-and-remove: a page showing four names and a request that says "these
// four" is one decision, and expressing it as a diff is how two administrators undo each other.
func (r *Repo) ReplaceDatasourceGrants(ctx context.Context, datasourceID, grantedBy string,
	grants []domain.DatasourceGrant) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin grant replace: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM datasource_grants WHERE datasource_id = $1`, datasourceID); err != nil {
		return fmt.Errorf("clear data source grants: %w", err)
	}

	var author any
	if grantedBy != "" {
		author = grantedBy
	}
	for _, grant := range grants {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO datasource_grants (datasource_id, principal_type, principal_id, granted_by)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (datasource_id, principal_type, principal_id) DO NOTHING`,
			datasourceID, string(grant.PrincipalType), grant.PrincipalID, author); err != nil {
			return fmt.Errorf("grant data source to %s: %w", grant.PrincipalType, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit grant replace: %w", err)
	}
	return nil
}

// CanQueryDatasourceFor answers the same question for a principal rather than a person: a group
// holding the grant, or the person a dataset belongs to. A dataset is used by whoever was granted
// it, so what has to hold the connection's grant is the side the dataset belongs to.
func (r *Repo) CanQueryDatasourceFor(ctx context.Context, datasourceID, principalType,
	principalID string) (bool, error) {
	if principalID == "" {
		return false, nil
	}
	var allowed bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM datasource_grants g
			WHERE g.datasource_id = $1
			  AND g.principal_type = $2
			  AND g.principal_id = $3
		)`, datasourceID, principalType, principalID).Scan(&allowed)
	if err != nil {
		return false, fmt.Errorf("check data source grant: %w", err)
	}
	return allowed, nil
}
