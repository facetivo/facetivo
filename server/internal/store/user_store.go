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
	ErrNotFound          = errors.New("not found")
	ErrConflict          = errors.New("record version conflict")
	ErrEmailTaken        = errors.New("email already in use")
	ErrUsernameTaken     = errors.New("username already in use")
	ErrSubjectTaken      = errors.New("subject already belongs to an account")
	ErrGroupNameTaken    = errors.New("group name already in use")
	ErrAgentNameTaken    = errors.New("agent name already in use")
	ErrDocumentSlugTaken = errors.New("document slug already in use")
)

type database interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	Conn(context.Context) (*sql.Conn, error)
}

type Store struct {
	db database
}

func New(db *sql.DB) *Store { return &Store{db: fencedDatabase{db}} }

func isSerializationFailure(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "40001"
}

// userColumns always carries the rank of the account's role, so permission
// checks read the table rather than a hardcoded switch.
//
// Nothing here is a credential: the subject is the pair's second half and is read
// only by the lookup that needs it, and the password is fetched by id at the one
// moment it is checked.
const userColumns = `users.id, users.username, users.email, users.name,
	users.role_key, users.status, users.last_login_at, users.version,
	users.created_at, users.updated_at, COALESCE(users.external_subject, ''),
	(users.password_hash IS NOT NULL), users.must_change_password,
	(SELECT r.rank FROM roles r WHERE r.key = users.role_key)`

type CreateParams struct {
	Username string
	Email    string // empty means "no email on file"
	Name     string
	Role     domain.Role
	Status   domain.Status
	// Issuer and Subject place the account in a directory: the subject is what
	// opens it there. Both empty is legitimate — an account exists before its
	// person has ever signed in — but it cannot sign in until they are set.
	Issuer  string
	Subject string
	// PasswordHash is the other way in, used by a deployment that serves its own
	// form. Already hashed: this layer never sees a plaintext password.
	PasswordHash string
	// FirstPassword says the hash above was typed by somebody other than its
	// owner. Only a standalone deployment ever sets it.
	FirstPassword bool
}

// Create writes one row. The account and the way in are the same fact, so there
// is no second statement that could leave one without the other.
func (s *Store) Create(ctx context.Context, p CreateParams) (*domain.User, error) {
	now := time.Now().UTC().Truncate(time.Second)
	user := &domain.User{
		ID:                 newID(),
		Username:           p.Username,
		Email:              normalizeEmail(p.Email),
		Name:               strings.TrimSpace(p.Name),
		Role:               p.Role,
		Status:             p.Status,
		HasPassword:        p.PasswordHash != "",
		MustChangePassword: p.FirstPassword,
		CreatedAt:          now,
		UpdatedAt:          now,
		Version:            1,
	}

	if p.Subject != "" {
		user.Username = p.Subject
	} else {
		user.Username = normalizeHandle(p.Username)
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (id, username, email, name, role_key, status,
			external_issuer, external_subject, password_hash, must_change_password,
			version, created_at, updated_at)
		VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, NULLIF($7, ''), NULLIF($8, ''),
			NULLIF($9, ''), $10, $11, $12, $12)`,
		user.ID, user.Username, user.Email, user.Name,
		string(user.Role), string(user.Status), p.Issuer, p.Subject, p.PasswordHash,
		p.FirstPassword, user.Version, now,
	)
	if err != nil {
		switch uniqueViolationConstraint(err) {
		case "users_username_lower_uniq":
			return nil, ErrUsernameTaken
		case "users_email_lower_uniq":
			return nil, ErrEmailTaken
		case "users_external_subject_uniq":
			return nil, ErrSubjectTaken
		}
		return nil, fmt.Errorf("create user: %w", err)
	}
	return user, nil
}

func (s *Store) GetByID(ctx context.Context, id string) (*domain.User, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM users WHERE id = $1 AND deleted_at IS NULL`, id)
	return scanUser(row)
}

// GetBySubject is the one lookup a sign-in performs. The issuer is part of the
// match, not decoration: a subject only means something inside the issuer that
// assigned it, so a different issuer's "42" is a different person.
func (s *Store) GetBySubject(ctx context.Context, issuer, subject string) (*domain.User, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM users
		 WHERE external_issuer = $1 AND external_subject = $2 AND deleted_at IS NULL`,
		issuer, subject)
	return scanUser(row)
}

// GetByLogin is the one lookup a password sign-in performs. A handle or an
// address both name the same account: the address is contact metadata, not a
// second credential, so either one resolves to the row and the hash is the only
// secret there is.
func (s *Store) GetByLogin(ctx context.Context, identifier string) (*domain.User, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM users
		 WHERE (lower(username) = $1 OR lower(email) = $1) AND deleted_at IS NULL`,
		strings.ToLower(strings.TrimSpace(identifier)))
	return scanUser(row)
}

// PasswordHash reads the one secret this database keeps. It is a separate call
// from the account lookup so the hash never travels with a projection that gets
// serialized.
func (s *Store) PasswordHash(ctx context.Context, id string) (string, error) {
	var hash sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT password_hash FROM users WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read password hash: %w", err)
	}
	return hash.String, nil
}

// SetPassword writes a secret the account's owner chose. It clears the first-
// password mark: a password somebody picked for themselves is theirs, whatever
// the one before it was.
//
// Neither it nor IssuePassword touches the optimistic-lock version: the hash is
// not part of the projection an editor loads, so a password change and a rename
// are not competing writes.
func (s *Store) SetPassword(ctx context.Context, id, hash string) error {
	return s.writePassword(ctx, id, hash, false)
}

// IssuePassword writes a secret somebody else typed for the account and says so
// in the row, so the mark survives the client that would otherwise have to
// remember it.
func (s *Store) IssuePassword(ctx context.Context, id, hash string) error {
	return s.writePassword(ctx, id, hash, true)
}

func (s *Store) writePassword(ctx context.Context, id, hash string, first bool) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE users SET password_hash = NULLIF($1, ''), must_change_password = $2,
			updated_at = $3
		 WHERE id = $4 AND deleted_at IS NULL`,
		hash, first, time.Now().UTC(), id)
	if err != nil {
		return fmt.Errorf("write password: %w", err)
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
	// Issuer and Subject move the account to whatever the issuer vouches for.
	// nil leaves them alone; "" clears them, which makes the account unreachable
	// until they are set again.
	Issuer  *string
	Subject *string
}

func (s *Store) Update(ctx context.Context, p UpdateParams) (*domain.User, error) {
	emailTouched := p.Email != nil
	var emailValue any
	if emailTouched && *p.Email != "" {
		emailValue = normalizeEmail(*p.Email)
	}
	subjectTouched := p.Subject != nil
	var issuerValue, subjectValue any
	if subjectTouched {
		issuerValue, subjectValue = deref(p.Issuer), deref(p.Subject)
	}
	now := time.Now().UTC()

	result, err := s.db.ExecContext(ctx, `
		UPDATE users SET
			username          = COALESCE($1, username),
			email             = CASE WHEN $2 THEN $3 ELSE email END,
			name              = COALESCE($4, name),
			role_key          = COALESCE($5, role_key),
			status            = COALESCE($6, status),
			external_issuer   = CASE WHEN $7 THEN NULLIF($8, '') ELSE external_issuer END,
			external_subject  = CASE WHEN $7 THEN NULLIF($9, '') ELSE external_subject END,
			version           = version + 1,
			updated_at        = $10
		WHERE id = $11 AND version = $12 AND deleted_at IS NULL`,
		deref(p.Username), emailTouched, emailValue,
		nullableString(p.Name, strings.TrimSpace),
		nullableRole(p.Role), nullableStatus(p.Status),
		subjectTouched, issuerValue, subjectValue, now, p.ID, p.ExpectedVersion,
	)
	if err != nil {
		switch uniqueViolationConstraint(err) {
		case "users_username_lower_uniq":
			return nil, ErrUsernameTaken
		case "users_email_lower_uniq":
			return nil, ErrEmailTaken
		case "users_external_subject_uniq":
			return nil, ErrSubjectTaken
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
	return s.GetByID(ctx, p.ID)
}

func (s *Store) TouchLogin(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE users SET last_login_at = $1 WHERE id = $2`, time.Now().UTC(), id)
	if err != nil {
		return fmt.Errorf("touch login: %w", err)
	}
	return nil
}

// SoftDelete keeps the row (and the email, and the subject) around for audit
// purposes. Keeping the subject is what stops the same person's next sign-in
// from quietly creating a second account: the unique index below still points at
// this row, so an administrator has to decide what happens.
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

func scanUser(row scanner) (*domain.User, error) {
	var (
		user      domain.User
		email     sql.NullString
		role      string
		status    string
		lastLogin sql.NullTime
	)
	err := row.Scan(&user.ID, &user.Username, &email, &user.Name,
		&role, &status, &lastLogin, &user.Version,
		&user.CreatedAt, &user.UpdatedAt, &user.Subject, &user.HasPassword,
		&user.MustChangePassword, &user.RoleRank)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan user: %w", err)
	}

	user.Email = email.String
	user.Role = domain.Role(role)
	user.Status = domain.Status(status)
	user.CreatedAt = user.CreatedAt.UTC()
	user.UpdatedAt = user.UpdatedAt.UTC()
	if lastLogin.Valid {
		t := lastLogin.Time.UTC()
		user.LastLoginAt = &t
	}
	return &user, nil
}

func nullableString(value *string, transform func(string) string) any {
	if value == nil {
		return nil
	}
	return transform(*value)
}

// deref turns an optional column value into what the driver accepts: a plain
// string, or NULL for "nothing here".
func deref(value *string) any {
	if value == nil {
		return nil
	}
	return *value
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
