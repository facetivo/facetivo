package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

const groupColumns = `g.id, g.name, g.description, COALESCE(g.created_by::text, ''),
	g.version, g.created_at, g.updated_at,
	(SELECT COUNT(1) FROM group_members m JOIN users u ON u.id = m.user_id
	  WHERE m.group_id = g.id AND u.deleted_at IS NULL)`

type GroupListParams struct {
	Query string
	// Mine narrows the list to the groups this account is in. A group is a place, and the list of
	// places somebody works is not the list of every place the deployment has.
	Mine     string
	Page     int
	PageSize int
}

type GroupListResult struct {
	Items    []domain.Group
	Total    int
	Page     int
	PageSize int
}

func (s *Store) ListGroups(ctx context.Context, p GroupListParams) (GroupListResult, error) {
	var (
		where string
		args  []any
	)
	var clauses []string
	if q := strings.TrimSpace(p.Query); q != "" {
		like := "%" + strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(q, "%", `\%`), "_", `\_`)) + "%"
		clauses = append(clauses, `(lower(g.name) LIKE ? ESCAPE '\' OR lower(g.description) LIKE ? ESCAPE '\')`)
		args = append(args, like, like)
	}
	if mine := strings.TrimSpace(p.Mine); mine != "" {
		clauses = append(clauses, `EXISTS (SELECT 1 FROM group_members m WHERE m.group_id = g.id AND m.user_id = ?)`)
		args = append(args, mine)
	}
	if len(clauses) > 0 {
		where = "WHERE " + strings.Join(clauses, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx,
		parametrize(`SELECT COUNT(1) FROM groups g `+where), args...).Scan(&total); err != nil {
		return GroupListResult{}, fmt.Errorf("count groups: %w", err)
	}

	page, pageSize := clampPage(p.Page, p.PageSize)
	rows, err := s.db.QueryContext(ctx, parametrize(
		`SELECT `+groupColumns+` FROM groups g `+where+` ORDER BY lower(g.name) ASC LIMIT ? OFFSET ?`),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return GroupListResult{}, fmt.Errorf("list groups: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Group, 0, pageSize)
	for rows.Next() {
		group, err := scanGroup(rows)
		if err != nil {
			return GroupListResult{}, err
		}
		items = append(items, *group)
	}
	if err := rows.Err(); err != nil {
		return GroupListResult{}, err
	}
	return GroupListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s *Store) GetGroup(ctx context.Context, id string) (*domain.Group, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+groupColumns+` FROM groups g WHERE g.id = $1`, id)
	return scanGroup(row)
}

// MemberGroups is the spaces one person may write into: membership, which is the same rule a page
// follows, and the reason a preset does not need a permission of its own.
func (s *Store) MemberGroups(ctx context.Context, userID string) ([]domain.Group, error) {
	rows, err := s.db.QueryContext(ctx, parametrize(
		`SELECT `+groupColumns+` FROM groups g
		   JOIN group_members m ON m.group_id = g.id AND m.user_id = ?
		  ORDER BY lower(g.name) ASC`), userID)
	if err != nil {
		return nil, fmt.Errorf("list member groups: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Group, 0, 4)
	for rows.Next() {
		group, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *group)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Store) CountGroups(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM groups`).Scan(&count); err != nil {
		return 0, fmt.Errorf("count groups: %w", err)
	}
	return count, nil
}

func (s *Store) CreateGroup(ctx context.Context, name, description, createdBy string) (*domain.Group, error) {
	now := time.Now().UTC().Truncate(time.Second)
	id := newID()
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO groups (id, name, description, created_by, version, created_at, updated_at)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, 1, $5, $5)`,
		id, strings.TrimSpace(name), strings.TrimSpace(description), createdBy, now,
	); err != nil {
		if uniqueViolationConstraint(err) == "groups_name_lower_uniq" {
			return nil, ErrGroupNameTaken
		}
		return nil, fmt.Errorf("create group: %w", err)
	}
	return s.GetGroup(ctx, id)
}

// UpdateGroup bumps the version so two admins editing the same group cannot
// silently overwrite each other.
func (s *Store) UpdateGroup(ctx context.Context, id string, name, description *string, expectedVersion int64) (*domain.Group, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE groups SET
			name        = COALESCE($1, name),
			description = COALESCE($2, description),
			version     = version + 1,
			updated_at  = $3
		WHERE id = $4 AND version = $5`,
		nullableString(name, strings.TrimSpace), nullableString(description, strings.TrimSpace),
		time.Now().UTC(), id, expectedVersion)
	if err != nil {
		if uniqueViolationConstraint(err) == "groups_name_lower_uniq" {
			return nil, ErrGroupNameTaken
		}
		return nil, fmt.Errorf("update group: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		current, err := s.GetGroup(ctx, id)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: current version is %d", ErrConflict, current.Version)
	}
	return s.GetGroup(ctx, id)
}

func (s *Store) DeleteGroup(ctx context.Context, id string, expectedVersion int64) error {
	// Membership rows go with the group through ON DELETE CASCADE; accounts stay. A grant is a
	// row about a principal, and a principal that no longer exists is a grant that matches
	// nobody — it is removed here rather than left to be drawn as a nameless entry.
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM datasource_grants WHERE principal_type = 'group' AND principal_id = $1`, id); err != nil {
		return fmt.Errorf("drop the group's data source grants: %w", err)
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM groups WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete group: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := s.GetGroup(ctx, id); err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

func (s *Store) ListGroupMembers(ctx context.Context, groupID string) ([]domain.User, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+userColumns+`
		FROM users
		JOIN group_members m ON m.user_id = users.id AND m.group_id = $1
		WHERE users.deleted_at IS NULL
		ORDER BY lower(users.name) ASC, users.id ASC`, groupID)
	if err != nil {
		return nil, fmt.Errorf("list group members: %w", err)
	}
	defer rows.Close()

	members := make([]domain.User, 0, 8)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		members = append(members, *user)
	}
	return members, rows.Err()
}

func (s *Store) AddGroupMember(ctx context.Context, groupID, userID string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO group_members (group_id, user_id) VALUES ($1, $2)
		 ON CONFLICT (group_id, user_id) DO NOTHING`, groupID, userID)
	if err != nil {
		if uniqueViolationConstraint(err) != "" || isForeignKeyViolation(err) {
			return ErrNotFound
		}
		return fmt.Errorf("add group member: %w", err)
	}
	return nil
}

func (s *Store) RemoveGroupMember(ctx context.Context, groupID, userID string) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM group_members WHERE group_id = $1 AND user_id = $2`, groupID, userID)
	if err != nil {
		return fmt.Errorf("remove group member: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func scanGroup(row scanner) (*domain.Group, error) {
	var group domain.Group
	err := row.Scan(&group.ID, &group.Name, &group.Description, &group.CreatedBy, &group.Version,
		&group.CreatedAt, &group.UpdatedAt, &group.MemberCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan group: %w", err)
	}
	group.CreatedAt = group.CreatedAt.UTC()
	group.UpdatedAt = group.UpdatedAt.UTC()
	return &group, nil
}
