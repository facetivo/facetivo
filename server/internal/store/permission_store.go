package store

import (
	"context"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func (s *Store) ListPermissions(ctx context.Context) ([]domain.Permission, error) {
	rows, err := s.db.QueryContext(ctx, `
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

func (s *Store) RolePermissions(ctx context.Context, roleKey string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT permission_key FROM role_permissions WHERE role_key = $1 ORDER BY permission_key`, roleKey)
	if err != nil {
		return nil, fmt.Errorf("list role permissions: %w", err)
	}
	defer rows.Close()

	keys := make([]string, 0, 4)
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

// HasCapability answers the only question the authorization layer asks.
func (s *Store) HasCapability(ctx context.Context, roleKey, permission string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM role_permissions
			WHERE role_key = $1 AND permission_key = $2
		)`, roleKey, permission).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check capability: %w", err)
	}
	return exists, nil
}

// SetRolePermissions replaces the whole grant set for a role. It is a set, not a
// list of toggles, so the caller sends the desired end state; the role's version
// guards it the same way it guards a rename.
func (s *Store) SetRolePermissions(ctx context.Context, roleKey string, permissions []string, expectedVersion int64) (*domain.RoleInfo, error) {
	tx, err := s.db.BeginTx(ctx, nil)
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
		if _, err := s.GetRole(ctx, roleKey); err != nil {
			return nil, err
		}
		return nil, ErrConflict
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_key = $1`, roleKey); err != nil {
		return nil, fmt.Errorf("clear role permissions: %w", err)
	}
	for _, permission := range permissions {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO role_permissions (role_key, permission_key) VALUES ($1, $2)`,
			roleKey, permission); err != nil {
			if isForeignKeyViolation(err) {
				return nil, fmt.Errorf("unknown permission %q: %w", permission, ErrNotFound)
			}
			return nil, fmt.Errorf("grant permission: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit permission update: %w", err)
	}
	return s.GetRole(ctx, roleKey)
}

// RoleMembers pages the accounts currently on a role.
func (s *Store) RoleMembers(ctx context.Context, roleKey string, page, pageSize int) (ListResult, error) {
	return s.List(ctx, ListParams{Role: roleKey, Page: page, PageSize: pageSize})
}
