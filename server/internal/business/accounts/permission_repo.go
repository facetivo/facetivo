package accounts

import (
	"context"
	"fmt"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func (r *Repo) ListPermissions(ctx context.Context) ([]domain.Permission, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT key, name, description, category, sort_order
		FROM permissions ORDER BY category ASC, sort_order ASC, key ASC`)
	if err != nil {
		return nil, fmt.Errorf("list permissions: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Permission, 0, 8)
	for rows.Next() {
		var item domain.Permission
		if err := rows.Scan(&item.Key, &item.Name, &item.Description,
			&item.Category, &item.SortOrder); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// RolePermissionOverrides returns only the rows that differ from the platform
// default. Callers resolve the rest from domain.DefaultGrant.
func (r *Repo) RolePermissionOverrides(ctx context.Context, roleKey string) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT permission_key, granted FROM role_permissions WHERE role_key = $1`, roleKey)
	if err != nil {
		return nil, fmt.Errorf("read role permission overrides: %w", err)
	}
	defer rows.Close()

	overrides := make(map[string]bool, 8)
	for rows.Next() {
		var (
			key     string
			granted bool
		)
		if err := rows.Scan(&key, &granted); err != nil {
			return nil, err
		}
		overrides[key] = granted
	}
	return overrides, rows.Err()
}

// SetRolePermissionOverrides replaces the override set. The caller has already
// dropped every entry that matches the role's default, which is what keeps a
// built-in role picking up new capabilities automatically.
func (r *Repo) SetRolePermissionOverrides(ctx context.Context, roleKey string, overrides map[string]bool, expectedVersion int64) (*domain.RoleInfo, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin permission update: %w", err)
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx,
		`UPDATE roles SET version = version + 1, updated_at = $1 WHERE key = $2 AND version = $3`,
		time.Now().UTC(), roleKey, expectedVersion)
	if err != nil {
		return nil, fmt.Errorf("bump role version: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		if _, err := r.GetRole(ctx, roleKey); err != nil {
			return nil, err
		}
		return nil, platformdb.ErrConflict
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_key = $1`, roleKey); err != nil {
		return nil, fmt.Errorf("clear role permissions: %w", err)
	}
	for permission, granted := range overrides {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO role_permissions (role_key, permission_key, granted) VALUES ($1, $2, $3)`,
			roleKey, permission, granted); err != nil {
			if platformdb.IsForeignKeyViolation(err) {
				return nil, fmt.Errorf("unknown permission %q: %w", permission, platformdb.ErrNotFound)
			}
			return nil, fmt.Errorf("store permission override: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit permission update: %w", err)
	}
	return r.GetRole(ctx, roleKey)
}

// RoleMembers pages the accounts currently on a role.
func (r *Repo) RoleMembers(ctx context.Context, roleKey string, page, pageSize int) (ListResult, error) {
	return r.List(ctx, ListParams{Role: roleKey, Page: page, PageSize: pageSize})
}
