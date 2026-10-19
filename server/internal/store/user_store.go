package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/facetivo/facetivo/server/internal/domain"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrConflict       = errors.New("record version conflict")
	ErrEmailTaken     = errors.New("email already in use")
	ErrUsernameTaken  = errors.New("username already in use")
	ErrGroupNameTaken = errors.New("group name already in use")
)

type Store struct {
	db *sql.DB
}

func New(db *sql.DB) *Store { return &Store{db: db} }

// userColumns always carries the rank of the account's role, so permission
// checks read the table rather than a hardcoded switch.
const userColumns = `users.id, users.username, users.email, users.name, users.password_hash,
	users.role_key, users.status, users.must_change_password, users.last_login_at, users.version,
	users.created_at, users.updated_at,
	(SELECT r.rank FROM roles r WHERE r.key = users.role_key)`

type CreateParams struct {
	Username     string
	Email        string // empty means "no email on file"
	Name         string
	PasswordHash string
	Role         domain.Role
	Status       domain.Status
	// MustChangePassword marks a password that was issued, not chosen.
	MustChangePassword bool
}

func (s *Store) Create(ctx context.Context, p CreateParams) (*domain.User, error) {
	now := time.Now().UTC().Truncate(time.Second)
	account := &domain.Account{
		User: domain.User{
			ID:        newID(),
			Username:  normalizeHandle(p.Username),
			Email:     normalizeEmail(p.Email),
			Name:      strings.TrimSpace(p.Name),
			Role:      p.Role,
			Status:    p.Status,
			CreatedAt: now,
			UpdatedAt: now,
			Version:   1,
		},
		PasswordHash: p.PasswordHash,
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (id, username, email, name, password_hash, role_key, status,
			must_change_password, version, created_at, updated_at)
		VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7, $8, $9, $10, $11)`,
		account.ID, account.Username, account.Email, account.Name, account.PasswordHash,
		string(account.Role), string(account.Status), p.MustChangePassword, account.Version, now, now,
	)
	if err != nil {
		switch uniqueViolationConstraint(err) {
		case "users_username_lower_uniq":
			return nil, ErrUsernameTaken
		case "users_email_lower_uniq":
			return nil, ErrEmailTaken
		}
		return nil, fmt.Errorf("create user: %w", err)
	}
	return &account.User, nil
}

func (s *Store) GetByID(ctx context.Context, id string) (*domain.Account, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM users WHERE id = $1 AND deleted_at IS NULL`, id)
	return scanAccount(row)
}

// GetByLogin matches either the username or the email column, so the client can
// stay agnostic about which one the operator typed. Usernames cannot contain
// "@", so the two branches can never hit different accounts with the same input.
func (s *Store) GetByLogin(ctx context.Context, identifier string) (*domain.Account, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+userColumns+` FROM users
		WHERE deleted_at IS NULL
		  AND (lower(username) = lower($1) OR lower(email) = lower($1))
		ORDER BY (lower(username) = lower($1)) DESC
		LIMIT 1`, strings.TrimSpace(identifier))
	return scanAccount(row)
}

type ListParams struct {
	Query    string
	Role     string
	Status   string
	Page     int
	PageSize int
	Sort     string
	Order    string
}

type ListResult struct {
	Items    []domain.User
	Total    int
	Page     int
	PageSize int
}

func (s *Store) List(ctx context.Context, p ListParams) (ListResult, error) {
	where, args := buildUserFilter(p)

	var total int
	if err := s.db.QueryRowContext(ctx,
		parametrize(`SELECT COUNT(1) FROM users `+where), args...).Scan(&total); err != nil {
		return ListResult{}, fmt.Errorf("count users: %w", err)
	}

	page, pageSize := clampPage(p.Page, p.PageSize)
	order := "DESC"
	if strings.EqualFold(p.Order, "asc") {
		order = "ASC"
	}
	column := map[string]string{
		"created_at":    "created_at",
		"updated_at":    "updated_at",
		"last_login_at": "last_login_at",
		"email":         "email",
		"username":      "username",
		"name":          "name",
		"role":          "role_key",
	}[p.Sort]
	if column == "" {
		column = "created_at"
	}

	query := fmt.Sprintf(`SELECT %s FROM users %s ORDER BY %s %s, id ASC LIMIT ? OFFSET ?`,
		userColumns, where, column, order)
	rows, err := s.db.QueryContext(ctx, parametrize(query), append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return ListResult{}, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	items := make([]domain.User, 0, pageSize)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return ListResult{}, err
		}
		items = append(items, *user)
	}
	if err := rows.Err(); err != nil {
		return ListResult{}, err
	}

	if page > 1 && len(items) == 0 && total > 0 {
		// The requested page fell off the end (e.g. the last row on the page was
		// deleted); clamp to the final page instead of returning an empty view.
		lastPage := (total + pageSize - 1) / pageSize
		return s.List(ctx, ListParams{
			Query: p.Query, Role: p.Role, Status: p.Status,
			Page: lastPage, PageSize: pageSize, Sort: p.Sort, Order: p.Order,
		})
	}

	return ListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

type UpdateParams struct {
	ID              string
	ExpectedVersion int64
	Username        *string
	Email           *string // nil keeps the current value, "" clears it
	Name            *string
	Role            *domain.Role
	Status          *domain.Status
}

func (s *Store) Update(ctx context.Context, p UpdateParams) (*domain.User, error) {
	emailTouched := p.Email != nil
	var emailValue any
	if emailTouched && *p.Email != "" {
		emailValue = normalizeEmail(*p.Email)
	}

	result, err := s.db.ExecContext(ctx, `
		UPDATE users SET
			username   = COALESCE($1, username),
			email      = CASE WHEN $2 THEN $3 ELSE email END,
			name       = COALESCE($4, name),
			role_key   = COALESCE($5, role_key),
			status     = COALESCE($6, status),
			version    = version + 1,
			updated_at = $7
		WHERE id = $8 AND version = $9 AND deleted_at IS NULL`,
		nullableString(p.Username, normalizeHandle), emailTouched, emailValue,
		nullableString(p.Name, strings.TrimSpace),
		nullableRole(p.Role), nullableStatus(p.Status), time.Now().UTC(), p.ID, p.ExpectedVersion,
	)
	if err != nil {
		switch uniqueViolationConstraint(err) {
		case "users_username_lower_uniq":
			return nil, ErrUsernameTaken
		case "users_email_lower_uniq":
			return nil, ErrEmailTaken
		}
		return nil, fmt.Errorf("update user: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		account, err := s.GetByID(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: current version is %d", ErrConflict, account.Version)
	}

	account, err := s.GetByID(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return &account.User, nil
}

// UpdatePassword writes a hash and says whether the owner still has to pick a new
// one: an admin reset re-arms the flag, choosing your own password clears it.
func (s *Store) UpdatePassword(ctx context.Context, id, hash string, mustChange bool) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE users SET password_hash = $1, must_change_password = $2,
			version = version + 1, updated_at = $3
		 WHERE id = $4 AND deleted_at IS NULL`,
		hash, mustChange, time.Now().UTC(), id)
	if err != nil {
		return fmt.Errorf("update password: %w", err)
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

func (s *Store) TouchLogin(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE users SET last_login_at = $1 WHERE id = $2`, time.Now().UTC(), id)
	if err != nil {
		return fmt.Errorf("touch login: %w", err)
	}
	return nil
}

// SoftDelete keeps the row (and the email) around for audit purposes.
func (s *Store) SoftDelete(ctx context.Context, id string, expectedVersion int64) error {
	now := time.Now().UTC()
	result, err := s.db.ExecContext(ctx,
		`UPDATE users SET deleted_at = $1, version = version + 1, updated_at = $2
		 WHERE id = $3 AND version = $4 AND deleted_at IS NULL`,
		now, now, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := s.GetByID(ctx, id); err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

func (s *Store) ListRoles(ctx context.Context) ([]domain.RoleInfo, error) {
	// Rank *is* the order: smaller sits higher, built-ins occupy 1..3, and every
	// role created later is appended. No separate "built-ins first" rule needed.
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+roleColumns+` FROM roles r ORDER BY r.rank ASC, r.key ASC`)
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	defer rows.Close()

	roles := make([]domain.RoleInfo, 0, 4)
	for rows.Next() {
		role, err := scanRole(rows)
		if err != nil {
			return nil, err
		}
		roles = append(roles, *role)
	}
	return roles, rows.Err()
}

// StatusCounts is the single aggregate pass behind the dashboard KPI strip.
type StatusCounts struct {
	Total         int
	Active        int
	Invited       int
	Suspended     int
	New7d         int
	SignedIn7d    int
	NeverSignedIn int
}

func (s *Store) CountByStatus(ctx context.Context) (StatusCounts, error) {
	var counts StatusCounts
	since := time.Now().UTC().AddDate(0, 0, -7)
	err := s.db.QueryRowContext(ctx, `
		SELECT
			COUNT(1),
			COUNT(1) FILTER (WHERE status = 'active'),
			COUNT(1) FILTER (WHERE status = 'invited'),
			COUNT(1) FILTER (WHERE status = 'suspended'),
			COUNT(1) FILTER (WHERE created_at >= $1),
			COUNT(1) FILTER (WHERE last_login_at >= $1),
			COUNT(1) FILTER (WHERE last_login_at IS NULL)
		FROM users WHERE deleted_at IS NULL`, since,
	).Scan(
		&counts.Total, &counts.Active, &counts.Invited, &counts.Suspended,
		&counts.New7d, &counts.SignedIn7d, &counts.NeverSignedIn,
	)
	if err != nil {
		return StatusCounts{}, fmt.Errorf("count users: %w", err)
	}
	return counts, nil
}

func (s *Store) CountByRole(ctx context.Context, role domain.Role) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM users WHERE role_key = $1 AND deleted_at IS NULL`, string(role)).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count role %s: %w", role, err)
	}
	return count, nil
}

func buildUserFilter(p ListParams) (string, []any) {
	clauses := []string{"deleted_at IS NULL"}
	args := []any{}

	if q := strings.TrimSpace(p.Query); q != "" {
		like := "%" + strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(q, "%", `\%`), "_", `\_`)) + "%"
		clauses = append(clauses,
			`(lower(username) LIKE ? ESCAPE '\' OR lower(name) LIKE ? ESCAPE '\' OR lower(email) LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like)
	}
	if role := strings.TrimSpace(p.Role); role != "" && role != "all" {
		clauses = append(clauses, "role_key = ?")
		args = append(args, role)
	}
	if status := strings.TrimSpace(p.Status); status != "" && status != "all" {
		clauses = append(clauses, "status = ?")
		args = append(args, status)
	}
	return "WHERE " + strings.Join(clauses, " AND "), args
}

// parametrize rewrites positional "?" markers into PostgreSQL "$n" placeholders.
// The queries above never carry a "?" inside a literal, so a straight scan is safe.
func parametrize(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 8)
	n := 0
	for _, r := range query {
		if r != '?' {
			b.WriteRune(r)
			continue
		}
		n++
		b.WriteString(fmt.Sprintf("$%d", n))
	}
	return b.String()
}

func clampPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

type scanner interface {
	Scan(dest ...any) error
}

func scanAccount(row scanner) (*domain.Account, error) {
	var (
		account   domain.Account
		email     sql.NullString
		role      string
		status    string
		lastLogin sql.NullTime
	)
	err := row.Scan(&account.ID, &account.Username, &email, &account.Name, &account.PasswordHash,
		&role, &status, &account.MustChangePassword, &lastLogin, &account.Version,
		&account.CreatedAt, &account.UpdatedAt, &account.RoleRank)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan user: %w", err)
	}

	account.Email = email.String
	account.Role = domain.Role(role)
	account.Status = domain.Status(status)
	account.CreatedAt = account.CreatedAt.UTC()
	account.UpdatedAt = account.UpdatedAt.UTC()
	if lastLogin.Valid {
		t := lastLogin.Time.UTC()
		account.LastLoginAt = &t
	}
	return &account, nil
}

func scanUser(rows scanner) (*domain.User, error) {
	account, err := scanAccount(rows)
	if err != nil {
		return nil, err
	}
	return &account.User, nil
}

func nullableString(value *string, transform func(string) string) any {
	if value == nil {
		return nil
	}
	return transform(*value)
}

func nullableRole(value *domain.Role) any {
	if value == nil {
		return nil
	}
	return string(*value)
}

func nullableStatus(value *domain.Status) any {
	if value == nil {
		return nil
	}
	return string(*value)
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func normalizeHandle(handle string) string { return strings.ToLower(strings.TrimSpace(handle)) }

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}

// uniqueViolationConstraint names the index that rejected the write, so callers
// can tell a taken username from a taken email.
func uniqueViolationConstraint(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return pgErr.ConstraintName
	}
	return ""
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23503"
	}
	return false
}
