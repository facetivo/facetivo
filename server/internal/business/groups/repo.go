package groups

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Repo is this module's own access to its tables.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

const groupColumns = `g.id, g.name, g.description, g.everyone, g.instructions, COALESCE(g.created_by::text, ''),
	g.version, g.created_at, g.updated_at,
	(SELECT COUNT(1) FROM group_members m JOIN users u ON u.id = m.user_id
	  WHERE m.group_id = g.id AND u.deleted_at IS NULL)`

type ListParams struct {
	Query string
	// Mine narrows the list to the groups this account is in. A group is a place, and the list of
	// places somebody works is not the list of every place the deployment has.
	Mine     string
	Page     int
	PageSize int
}

type ListResult struct {
	Items    []domain.Group
	Total    int
	Page     int
	PageSize int
}

func (r *Repo) ListGroups(ctx context.Context, p ListParams) (ListResult, error) {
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
		// The spaces this account may enter: the ones it joined, and the ones open to everyone.
		// Reading is what "everyone" grants — writing still asks IsMember — but a space somebody may
		// read and cannot reach is a space that exists only in the console.
		clauses = append(clauses, `(g.everyone OR EXISTS (
			SELECT 1 FROM group_members m WHERE m.group_id = g.id AND m.user_id = ?))`)
		args = append(args, mine)
	}
	if len(clauses) > 0 {
		where = "WHERE " + strings.Join(clauses, " AND ")
	}

	var total int
	if err := r.db.QueryRowContext(ctx,
		platformdb.Parametrize(`SELECT COUNT(1) FROM groups g `+where), args...).Scan(&total); err != nil {
		return ListResult{}, fmt.Errorf("count groups: %w", err)
	}

	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	rows, err := r.db.QueryContext(ctx, platformdb.Parametrize(
		`SELECT `+groupColumns+` FROM groups g `+where+` ORDER BY lower(g.name) ASC LIMIT ? OFFSET ?`),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return ListResult{}, fmt.Errorf("list groups: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Group, 0, pageSize)
	for rows.Next() {
		group, err := scanGroup(rows)
		if err != nil {
			return ListResult{}, err
		}
		items = append(items, *group)
	}
	if err := rows.Err(); err != nil {
		return ListResult{}, err
	}
	return ListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (r *Repo) GetGroup(ctx context.Context, id string) (*domain.Group, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+groupColumns+` FROM groups g WHERE g.id = $1`, id)
	return scanGroup(row)
}

// MemberGroups is the spaces one person may write into: membership, which is the same rule a page
// follows, and the reason a preset does not need a permission of its own.
func (r *Repo) MemberGroups(ctx context.Context, userID string) ([]domain.Group, error) {
	rows, err := r.db.QueryContext(ctx, platformdb.Parametrize(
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

func (r *Repo) CountGroups(ctx context.Context) (int, error) {
	var count int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM groups`).Scan(&count); err != nil {
		return 0, fmt.Errorf("count groups: %w", err)
	}
	return count, nil
}

func (r *Repo) CreateGroup(ctx context.Context, name, description string, everyone bool, createdBy string) (*domain.Group, error) {
	now := time.Now().UTC().Truncate(time.Second)
	id := platformdb.NewID()
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO groups (id, name, description, everyone, created_by, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, NULLIF($5, '')::uuid, 1, $6, $6)`,
		id, strings.TrimSpace(name), strings.TrimSpace(description), everyone, createdBy, now,
	); err != nil {
		if platformdb.UniqueConstraint(err) == "groups_name_lower_uniq" {
			return nil, ErrGroupNameTaken
		}
		return nil, fmt.Errorf("create group: %w", err)
	}
	return r.GetGroup(ctx, id)
}

// UpdateGroup bumps the version so two admins editing the same group cannot
// silently overwrite each other.
func (r *Repo) UpdateGroup(ctx context.Context, id string, name, description, instructions *string, everyone *bool, expectedVersion int64) (*domain.Group, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE groups SET
			name        = COALESCE($1, name),
			description = COALESCE($2, description),
			everyone    = COALESCE($3::boolean, everyone),
			instructions = COALESCE($4, instructions),
			version     = version + 1,
			updated_at  = $5
		WHERE id = $6 AND version = $7`,
		platformdb.NullableString(name, strings.TrimSpace), platformdb.NullableString(description, strings.TrimSpace),
		platformdb.NullableBool(everyone), platformdb.NullableString(instructions, strings.TrimSpace),
		time.Now().UTC(), id, expectedVersion)
	if err != nil {
		if platformdb.UniqueConstraint(err) == "groups_name_lower_uniq" {
			return nil, ErrGroupNameTaken
		}
		return nil, fmt.Errorf("update group: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		current, err := r.GetGroup(ctx, id)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: current version is %d", platformdb.ErrConflict, current.Version)
	}
	return r.GetGroup(ctx, id)
}

// DeleteGroup removes the place and every grant that named it as a principal.
//
// The grants belong to two other modules, and this is the one write that crosses a module
// boundary. It is one transaction on purpose: a place that does not exist and a grant that matches
// nobody are the same fact, so either both go or neither does. Deleting the grants first outside a
// transaction — which is what this used to do — meant a version conflict on the group left the
// grants gone and the group still there.
func (r *Repo) DeleteGroup(ctx context.Context, id string, expectedVersion int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"datasource_grants", "dataset_grants"} {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM `+table+` WHERE principal_type = 'group' AND principal_id = $1`, id); err != nil {
			return fmt.Errorf("drop the group's grants in %s: %w", table, err)
		}
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM groups WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete group: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		// Rolled back with the grants: nothing was deleted, and the caller can retry on a fresh read.
		_, loadErr := r.GetGroup(ctx, id)
		switch {
		case loadErr == nil:
			return platformdb.ErrConflict
		case errors.Is(loadErr, platformdb.ErrNotFound):
			return platformdb.ErrNotFound
		default:
			return loadErr
		}
	}
	return tx.Commit()
}

// CountGroupMembers is how many people are in one, and the page below is cut from the same rule: a
// total that counted a different set would be a last page that is short for no reason.
func (r *Repo) CountGroupMembers(ctx context.Context, groupID string) (int, error) {
	var total int
	if err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM users
		JOIN group_members m ON m.user_id = users.id AND m.group_id = $1
		WHERE users.deleted_at IS NULL`, groupID).Scan(&total); err != nil {
		return 0, fmt.Errorf("count group members: %w", err)
	}
	return total, nil
}

func (r *Repo) ListGroupMemberIDs(ctx context.Context, groupID string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT users.id
		FROM users
		JOIN group_members m ON m.user_id = users.id AND m.group_id = $1
		WHERE users.deleted_at IS NULL
		ORDER BY lower(users.name) ASC, users.id ASC`, groupID)
	if err != nil {
		return nil, fmt.Errorf("list group members: %w", err)
	}
	defer rows.Close()

	ids := make([]string, 0, 8)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// GroupMemberIDsPage is one page of the names above, in the same order: a roster is read by name,
// so the page is cut after the sort rather than before it.
// GroupMembersPage is who is in the space, with what they may do in it. The role travels on the row
// rather than being derived from the creator column: a space can have two people who run it.
func (r *Repo) GroupMembersPage(ctx context.Context, groupID string, page,
	pageSize int) ([]MemberRole, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT users.id, m.role
		FROM users
		JOIN group_members m ON m.user_id = users.id AND m.group_id = $1
		WHERE users.deleted_at IS NULL
		ORDER BY lower(users.name) ASC, users.id ASC
		LIMIT $2 OFFSET $3`, groupID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, fmt.Errorf("list group members: %w", err)
	}
	defer rows.Close()

	members := make([]MemberRole, 0, pageSize)
	for rows.Next() {
		var member MemberRole
		if err := rows.Scan(&member.UserID, &member.Role); err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	return members, rows.Err()
}

// GroupRole is what this person may do in this space, or empty when they are not in it.
func (r *Repo) GroupRole(ctx context.Context, groupID, userID string) (string, error) {
	var role string
	err := r.db.QueryRowContext(ctx,
		`SELECT role FROM group_members WHERE group_id = $1 AND user_id = $2`, groupID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read group role: %w", err)
	}
	return role, nil
}

// SetGroupMemberRole changes what an existing member may do. It adds nobody: a role for somebody who
// is not in the space is a role with nothing behind it.
func (r *Repo) SetGroupMemberRole(ctx context.Context, groupID, userID, role string) error {
	result, err := r.db.ExecContext(ctx,
		`UPDATE group_members SET role = $3 WHERE group_id = $1 AND user_id = $2`, groupID, userID, role)
	if err != nil {
		return fmt.Errorf("set group member role: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}

func (r *Repo) AddGroupMember(ctx context.Context, groupID, userID string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO group_members (group_id, user_id) VALUES ($1, $2)
		 ON CONFLICT (group_id, user_id) DO NOTHING`, groupID, userID)
	if err != nil {
		if platformdb.UniqueConstraint(err) != "" || platformdb.IsForeignKeyViolation(err) {
			return platformdb.ErrNotFound
		}
		return fmt.Errorf("add group member: %w", err)
	}
	return nil
}

func (r *Repo) RemoveGroupMember(ctx context.Context, groupID, userID string) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM group_members WHERE group_id = $1 AND user_id = $2`, groupID, userID)
	if err != nil {
		return fmt.Errorf("remove group member: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}

func scanGroup(row scanner) (*domain.Group, error) {
	var group domain.Group
	err := row.Scan(&group.ID, &group.Name, &group.Description, &group.Everyone, &group.Instructions,
		&group.CreatedBy, &group.Version, &group.CreatedAt, &group.UpdatedAt, &group.MemberCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan group: %w", err)
	}
	group.CreatedAt = group.CreatedAt.UTC()
	group.UpdatedAt = group.UpdatedAt.UTC()
	return &group, nil
}

// VisibleGroupsFor is every group this reader can see: the ones they are in, and the ones open to
// everyone. A list query asks this once and filters by the answer, so it never joins the group
// tables itself — membership and visibility are a question only this module answers.
func (r *Repo) VisibleGroupsFor(ctx context.Context, userID string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT m.group_id::text FROM group_members m WHERE m.user_id = $1
		UNION
		SELECT g.id::text FROM groups g WHERE g.everyone`, userID)
	if err != nil {
		return nil, fmt.Errorf("list visible groups: %w", err)
	}
	defer rows.Close()
	ids := make([]string, 0, 8)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan visible group: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// IsManager is whether this person made the group. It is not a role: the person who made a space is
// the one who can clean up what others leave in it, and nobody else can.
func (r *Repo) IsManager(ctx context.Context, groupID, userID string) (bool, error) {
	var manager bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM groups
		               WHERE id = $1 AND COALESCE(created_by::text, '') = $2)`,
		groupID, userID).Scan(&manager)
	if err != nil {
		return false, fmt.Errorf("is group manager: %w", err)
	}
	return manager, nil
}

// CanSee is the question reading asks: is this person in the group, or is the group open to
// everyone. Writing still asks IsMember — being able to read a group does not hand anybody a pen.
func (r *Repo) CanSee(ctx context.Context, groupID, userID string) (bool, error) {
	var seen bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM group_members WHERE group_id = $1 AND user_id = $2)
		    OR COALESCE((SELECT everyone FROM groups WHERE id = $1), false)`,
		groupID, userID).Scan(&seen)
	if err != nil {
		return false, fmt.Errorf("can see group: %w", err)
	}
	return seen, nil
}

// IsMember is the one question a group page asks before it is shown or written: is this person in
// the group that owns it. Groups are flat, so there is no second question about the role.
func (r *Repo) IsMember(ctx context.Context, groupID, userID string) (bool, error) {
	var member bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS (
		  SELECT 1 FROM group_members WHERE group_id = $1 AND user_id = $2)`,
		groupID, userID).Scan(&member)
	if err != nil {
		return false, fmt.Errorf("read group membership: %w", err)
	}
	return member, nil
}

// CountGroups names how many of these ids are groups this platform has. A grant is an id, and an
// id typed wrong is a grant to nobody that reads on a page as if it were access.
func (r *Repo) CountExisting(ctx context.Context, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var found int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM groups WHERE id = ANY($1)`, ids).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("count granted groups: %w", err)
	}
	return found, nil
}

// scanner is one row, read column by column: a query and the scan of its result share a reader.
type scanner interface {
	Scan(dest ...any) error
}

// ListGroupsForUser is the group picker for somebody who is not a group administrator: the groups
// they are already in. An administrator is offered every group by the service instead.
func (r *Repo) ListForUser(ctx context.Context, userID, query string, limit int) ([]domain.GroupRef, error) {
	if limit < 1 || limit > 50 {
		limit = 20
	}
	like := "%" + strings.ToLower(strings.TrimSpace(query)) + "%"
	rows, err := r.db.QueryContext(ctx, `
		SELECT g.id, g.name
		FROM groups g
		JOIN group_members m ON m.group_id = g.id AND m.user_id = $1
		WHERE $2 = '' OR lower(g.name) LIKE $3
		ORDER BY lower(g.name) ASC, g.id ASC
		LIMIT $4`, userID, strings.TrimSpace(query), like, limit)
	if err != nil {
		return nil, fmt.Errorf("list groups for user: %w", err)
	}
	defer rows.Close()

	items := make([]domain.GroupRef, 0, limit)
	for rows.Next() {
		var group domain.GroupRef
		if err := rows.Scan(&group.ID, &group.Name); err != nil {
			return nil, fmt.Errorf("scan group ref: %w", err)
		}
		items = append(items, group)
	}
	return items, rows.Err()
}
