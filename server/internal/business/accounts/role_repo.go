package accounts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/facetivo/facetivo/server/internal/domain"
)

var (
	ErrRoleKeyTaken = errors.New("role key already in use")
	ErrRoleBuiltin  = errors.New("built-in roles cannot be deleted")
	ErrRoleInUse    = errors.New("role still has members")
)

// roleColumns carries every translation at once. The console renders one role in
// several languages without re-querying, and the API fills the display name from
// the caller's locale afterwards.
const roleColumns = `r.key, r.rank, r.builtin, r.is_default,
	(SELECT COUNT(1) FROM users u WHERE u.role_key = r.key AND u.deleted_at IS NULL),
	r.version,
	COALESCE((
		SELECT jsonb_object_agg(t.locale, jsonb_build_object('name', t.name, 'description', t.description))
		FROM role_translations t WHERE t.role_key = r.key
	), '{}'::jsonb)`

func (r *Repo) GetRole(ctx context.Context, key string) (*domain.RoleInfo, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+roleColumns+` FROM roles r WHERE r.key = $1`, key)
	return scanRole(row)
}

// DefaultRole is what a new account gets when the caller does not name one.
func (r *Repo) DefaultRole(ctx context.Context) (*domain.RoleInfo, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+roleColumns+` FROM roles r WHERE r.is_default LIMIT 1`)
	return scanRole(row)
}

// CreateRole appends the role after every existing one and records the text in
// the language its author was using. Rank is the position, so it is derived, not
// supplied.
func (r *Repo) CreateRole(ctx context.Context, key, locale, name, description string) (*domain.RoleInfo, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin role create: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO roles (key, rank, builtin, is_default, version, created_at, updated_at)
		VALUES ($1, (SELECT COALESCE(MAX(rank), 0) + 1 FROM roles), false, false, 1, $2, $2)`,
		key, now)
	if err != nil {
		if roleConflict(err) == "roles_pkey" {
			return nil, ErrRoleKeyTaken
		}
		return nil, fmt.Errorf("create role: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO role_translations (role_key, locale, name, description)
		VALUES ($1, $2, $3, $4)`, key, locale, name, description); err != nil {
		return nil, fmt.Errorf("create role translation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit role create: %w", err)
	}
	return r.GetRole(ctx, key)
}

// UpdateRole edits one locale at a time: changing the Chinese name must not blank
// the English one.
func (r *Repo) UpdateRole(ctx context.Context, key, locale string, name, description *string, isDefault *bool, expectedVersion int64) (*domain.RoleInfo, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin role update: %w", err)
	}
	defer tx.Rollback()

	if isDefault != nil && *isDefault {
		if _, err := tx.ExecContext(ctx, `UPDATE roles SET is_default = false WHERE is_default`); err != nil {
			return nil, fmt.Errorf("clear default role: %w", err)
		}
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE roles SET
			is_default = COALESCE($1, is_default),
			version    = version + 1,
			updated_at = $2
		WHERE key = $3 AND version = $4`,
		isDefault, time.Now().UTC(), key, expectedVersion)
	if err != nil {
		return nil, fmt.Errorf("update role: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		if _, err := r.GetRole(ctx, key); err != nil {
			return nil, err
		}
		return nil, platformdb.ErrConflict
	}

	if name != nil || description != nil {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO role_translations (role_key, locale, name, description)
			VALUES ($1, $2, COALESCE($3, ''), COALESCE($4, ''))
			ON CONFLICT (role_key, locale) DO UPDATE SET
				name        = COALESCE($3, role_translations.name),
				description = COALESCE($4, role_translations.description)`,
			key, locale, name, description); err != nil {
			return nil, fmt.Errorf("update role translation: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit role update: %w", err)
	}
	return r.GetRole(ctx, key)
}

// DeleteRole refuses built-ins and any role that still has members: the foreign
// key from users would fail anyway, but an explicit check produces a message
// that says what to do instead of a constraint violation.
func (r *Repo) DeleteRole(ctx context.Context, key string, expectedVersion int64) error {
	current, err := r.GetRole(ctx, key)
	if err != nil {
		return err
	}
	if current.Builtin {
		return ErrRoleBuiltin
	}
	if current.MemberCount > 0 {
		return ErrRoleInUse
	}

	result, err := r.db.ExecContext(ctx, `DELETE FROM roles WHERE key = $1 AND version = $2`, key, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete role: %w", err)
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

func scanRole(row scanner) (*domain.RoleInfo, error) {
	var (
		role         domain.RoleInfo
		translations []byte
	)
	err := row.Scan(&role.Key, &role.Rank, &role.Builtin, &role.IsDefault,
		&role.MemberCount, &role.Version, &translations)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan role: %w", err)
	}

	role.Translations = map[string]domain.RoleTranslation{}
	if len(translations) > 0 {
		if err := json.Unmarshal(translations, &role.Translations); err != nil {
			return nil, fmt.Errorf("decode role translations: %w", err)
		}
	}
	return &role, nil
}

func roleConflict(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return pgErr.ConstraintName
	}
	return ""
}
