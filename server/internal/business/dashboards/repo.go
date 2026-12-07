package dashboards

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"

	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"
	"github.com/facetivo/facetivo/server/internal/domain"
)

// Anything a create can say about the name is the caller's to decide; the table only holds rows.
//
// same way it decides one for a page.
// scanner is what a one-row query and a result set have in common, so the same scan reads both.
type scanner interface {
	Scan(dest ...any) error
}

// Repo is this module's own tables. It holds a connection rather than reaching for one: every
// domain owns its storage, and a dashboard's queries do not belong to a store shared with the rest.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

// DashboardWrite is one dashboard as it is created or replaced. Which space it lives in is the caller's
// decision — by the time a write reaches here, the actor has been shown to belong there.
type DashboardWrite struct {
	OwnerID string
	GroupID string
	// FolderID is where it lands on creation; an update never moves it.
	FolderID    *string
	Name        string
	Description string
	Body        domain.DashboardBody
}

// A null column is a personal dashboard and reads as null rather than as an empty string: the two
// spaces are told apart by whether there is a group, and "" is not a group.
const dashboardColumns = `d.id, d.name, d.description, d.group_id::text,
	d.folder_id::text, d.body, d.version, d.published, d.created_by, d.created_at, d.updated_at`

// workspaceAccess applies the same collaboration rule to dashboards, drafts, and folders.
func workspaceAccess(resource, actor string) string {
	return `((` + resource + `.group_id IS NULL AND ` + resource + `.created_by = ` + actor + `)
		OR EXISTS (SELECT 1 FROM groups g WHERE g.id = ` + resource + `.group_id AND (g.everyone OR EXISTS (
			SELECT 1 FROM group_members m WHERE m.group_id = g.id AND m.user_id = ` + actor + `))))`
}

// DashboardListParams is one page of the dashboards the reader may open.
type DashboardListParams struct {
	Query    string
	UserID   string
	GroupID  *string
	Page     int
	PageSize int
}

type DashboardListResult struct {
	Items    []domain.DashboardSummary
	Total    int
	Page     int
	PageSize int
}

// ListDashboards is every dashboard the reader may open, one page at a time. The panel count comes
// from the body rather than a column of its own: a count that could disagree with the document it
// counts is a bug waiting for the first drag. The order ends in the id so two dashboards sharing a
// name cannot land on two pages at once.
func (r *Repo) ListDashboards(ctx context.Context, p DashboardListParams) (DashboardListResult, error) {
	// An unpublished shell only has an address. Editors discover it by the current draft metadata.
	// Once published, the directory reflects the published copy until the next publication.
	const from = ` FROM dashboards d LEFT JOIN dashboard_drafts draft
		ON draft.dashboard_id = d.id AND NOT d.published WHERE `
	const name = `COALESCE(draft.name, d.name)`
	const description = `COALESCE(draft.description, d.description)`
	where := workspaceAccess("d", "$1") + homeClause("d", "$2") +
		` AND ($3 = '' OR strpos(lower(` + name + `), lower($3)) > 0 OR strpos(lower(` + description + `), lower($3)) > 0)`
	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*)`+from+where,
		p.UserID, p.GroupID, p.Query).Scan(&total); err != nil {
		return DashboardListResult{}, fmt.Errorf("count dashboards: %w", err)
	}

	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	rows, err := r.db.QueryContext(ctx, `
		SELECT d.id, `+name+`, `+description+`, d.group_id::text, d.folder_id::text,
			jsonb_array_length(COALESCE(draft.body -> 'panels', d.body -> 'panels', '[]'::jsonb)),
			d.version, d.published, d.created_by, COALESCE(draft.updated_at, d.updated_at)`+from+where+`
		ORDER BY d.group_id NULLS FIRST, lower(`+name+`), d.id
		LIMIT $4 OFFSET $5`, p.UserID, p.GroupID, p.Query,
		pageSize, (page-1)*pageSize)
	if err != nil {
		return DashboardListResult{}, fmt.Errorf("list dashboards: %w", err)
	}
	defer rows.Close()

	items := make([]domain.DashboardSummary, 0, pageSize)
	for rows.Next() {
		var item domain.DashboardSummary
		if err := rows.Scan(&item.ID, &item.Name, &item.Description, &item.GroupID, &item.FolderID,
			&item.PanelCount, &item.Version, &item.Published, &item.CreatedBy, &item.UpdatedAt); err != nil {
			return DashboardListResult{}, fmt.Errorf("scan dashboard: %w", err)
		}
		item.UpdatedAt = item.UpdatedAt.UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return DashboardListResult{}, err
	}
	return DashboardListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// GetDashboard reads one the reader may open. A dashboard in somebody else's space is not found rather
// than forbidden: whether it exists is theirs to know.
func (r *Repo) GetDashboard(ctx context.Context, id, userID string) (*domain.Dashboard, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+dashboardColumns+`, true FROM dashboards d WHERE d.id = $2 AND `+workspaceAccess("d", "$1"), userID, id)
	return scanDashboard(row)
}

func (r *Repo) CreateDashboard(ctx context.Context, in DashboardWrite) (*domain.Dashboard, error) {
	now := time.Now().UTC().Truncate(time.Second)
	id := platformdb.NewID()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	platformLocale, err := contentlanguage.Lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := insertDashboard(ctx, tx, id, in, platformLocale, true, now); err != nil {
		return nil, err
	}
	if err := contentlanguage.Validate(ctx, tx, platformLocale, "dashboard", id); err != nil {
		return nil, err
	}
	if err := recordDashboardVersion(ctx, tx, id, in.OwnerID, 0); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.dashboardByID(ctx, id)
}

func insertDashboard(ctx context.Context, tx *sql.Tx, id string, in DashboardWrite, locale string,
	published bool, now time.Time) error {
	payload, err := marshalDashboardBody(in.Body, locale)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO dashboards (id, name, description, group_id, folder_id, body, version, created_by,
			created_at, updated_at, published)
		VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $8, $8, $9)`,
		id, in.Name, in.Description, nullIfEmpty(in.GroupID), in.FolderID, payload, in.OwnerID, now, published)
	if err != nil {
		return fmt.Errorf("create dashboard: %w", err)
	}
	return nil
}

func (r *Repo) UpdateDashboard(ctx context.Context, id, actorID string, in DashboardWrite,
	expectedVersion int64) (*domain.Dashboard, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	platformLocale, err := contentlanguage.Lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	item, err := updatePublishedDashboard(ctx, tx, id, actorID, in, expectedVersion, platformLocale, false, 0)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return item, nil
}

func marshalDashboardBody(body domain.DashboardBody, locale string) ([]byte, error) {
	if locale != "" {
		body.Panels = slices.Clone(body.Panels)
		for i := range body.Panels {
			if panel := &body.Panels[i]; len(panel.Title) != 0 || len(panel.Labels) != 0 || panel.DefaultLocale != "" {
				panel.DefaultLocale = locale
			}
		}
	}
	body.Normalize()
	return json.Marshal(body)
}

func updatePublishedDashboard(ctx context.Context, tx *sql.Tx, id, actorID string, in DashboardWrite,
	expectedVersion int64, locale string, firstPublishAllowed bool, restoredFromVersion int64) (*domain.Dashboard, error) {
	var payload []byte
	var err error
	if restoredFromVersion == 0 {
		payload, err = marshalDashboardBody(in.Body, locale)
	} else {
		payload, err = dashboardVersionBody(ctx, tx, id, restoredFromVersion, locale)
	}
	if err != nil {
		return nil, err
	}
	// Compare the stored configuration as JSONB while locking the same version we publish.
	var contentChanged bool
	err = tx.QueryRowContext(ctx, `
		SELECT NOT d.published OR ROW(d.name, d.description, d.body) IS DISTINCT FROM ROW($5::text, $6::text, $7::jsonb)
		FROM dashboards d
		WHERE d.id = $1 AND d.version = $2 AND (d.published OR $3) AND `+workspaceAccess("d", "$4")+` FOR UPDATE`,
		id, expectedVersion, firstPublishAllowed, actorID, in.Name, in.Description, payload).Scan(&contentChanged)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	row := tx.QueryRowContext(ctx, `
		UPDATE dashboards d SET
			name        = $2,
			description = $3,
			body        = $4,
			version     = version + 1,
			updated_at  = $5,
			published   = true
		WHERE d.id = $1 AND d.version = $6 AND (d.published OR $7) AND `+workspaceAccess("d", "$8")+`
		RETURNING `+dashboardColumns+`, true`,
		id, in.Name, in.Description, payload, time.Now().UTC().Truncate(time.Second),
		expectedVersion, firstPublishAllowed, actorID)
	item, err := scanDashboard(row)
	if errors.Is(err, httpx.ErrNotFound) {
		return nil, httpx.ErrConflict
	}
	if err != nil {
		return nil, fmt.Errorf("update dashboard: %w", err)
	}
	if err := contentlanguage.Validate(ctx, tx, locale, "dashboard", id); err != nil {
		return nil, err
	}
	if contentChanged || restoredFromVersion != 0 {
		if err := recordDashboardVersion(ctx, tx, id, actorID, restoredFromVersion); err != nil {
			return nil, err
		}
	}
	return item, nil
}

func (r *Repo) DeleteDashboard(ctx context.Context, id string, expectedVersion int64) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM dashboards WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete dashboard: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return httpx.ErrConflict
	}
	return nil
}

func (r *Repo) dashboardByID(ctx context.Context, id string) (*domain.Dashboard, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+dashboardColumns+`, true FROM dashboards d WHERE d.id = $1`, id)
	return scanDashboard(row)
}

func scanDashboard(row scanner) (*domain.Dashboard, error) {
	var (
		item domain.Dashboard
		body []byte
	)
	err := row.Scan(&item.ID, &item.Name, &item.Description, &item.GroupID, &item.FolderID, &body,
		&item.Version, &item.Published, &item.CreatedBy, &item.CreatedAt, &item.UpdatedAt, &item.CanEdit)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan dashboard: %w", err)
	}
	item.Body, err = decodeDashboardBody(body)
	if err != nil {
		return nil, err
	}
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

// Corrupt bodies must return an error, not a partially decoded result treated as a savable blank dashboard.
func decodeDashboardBody(raw []byte) (domain.DashboardBody, error) {
	var body domain.DashboardBody
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			return domain.DashboardBody{}, fmt.Errorf("decode dashboard body: %w", err)
		}
	}
	body.Normalize()
	return body, nil
}

// nullIfEmpty writes "" as NULL: a personal dashboard has no group, and "" is not a group.
// An omitted space returns all visible items; an empty string returns only personal items. Visibility conditions always apply.
func homeClause(alias, parameter string) string {
	return " AND (" + parameter + "::text IS NULL OR COALESCE(" + alias + ".group_id::text, '') = " + parameter + "::text)"
}

func nullIfEmpty(id string) any {
	if id == "" {
		return nil
	}
	return id
}

// FolderWrite is what a folder is made of. A folder in a group is a group's folder; one with no group
// is somebody's own, and its `created_by` is the whole access rule.
type FolderWrite struct {
	Name     string
	ParentID *string
	// GroupID is "" for a personal folder — the same spelling `DashboardWrite` uses.
	GroupID string
	OwnerID string
}

const folderColumns = `f.id, f.name, f.parent_id::text, f.group_id::text, f.created_by, f.position,
	f.created_at, f.updated_at`

// folderCeiling is how much of the tree comes back at once. A folder is a place, not a document:
// there are tens of them and not thousands, so this is a ceiling rather than a page — and the caller
// is told the total, so a tree that hit it can say so instead of looking complete.
const folderCeiling = 500

type FolderListResult struct {
	Items []domain.DashboardFolder
	Total int
}

// ListFolders is every folder the reader may see, in the order they arranged them.
func (r *Repo) ListFolders(ctx context.Context, userID string, home *string) (FolderListResult, error) {
	where := workspaceAccess("f", "$1") + homeClause("f", "$2")
	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM dashboard_folders f WHERE `+where, userID, home).Scan(&total); err != nil {
		return FolderListResult{}, fmt.Errorf("count folders: %w", err)
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT `+folderColumns+`
		FROM dashboard_folders f
		WHERE `+where+`
		ORDER BY f.position, lower(f.name), f.id
		LIMIT `+strconv.Itoa(folderCeiling), userID, home)
	if err != nil {
		return FolderListResult{}, fmt.Errorf("list folders: %w", err)
	}
	defer rows.Close()

	items := make([]domain.DashboardFolder, 0, 16)
	for rows.Next() {
		var item domain.DashboardFolder
		if err := rows.Scan(&item.ID, &item.Name, &item.ParentID, &item.GroupID, &item.CreatedBy,
			&item.Position, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return FolderListResult{}, fmt.Errorf("scan folder: %w", err)
		}
		item.CreatedAt = item.CreatedAt.UTC()
		item.UpdatedAt = item.UpdatedAt.UTC()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return FolderListResult{}, err
	}
	return FolderListResult{Items: items, Total: total}, nil
}

func (r *Repo) CreateFolder(ctx context.Context, in FolderWrite) (*domain.DashboardFolder, error) {
	id := platformdb.NewID()
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO dashboard_folders (id, name, parent_id, group_id, created_by, position,
			created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, 0, $6, $6)`,
		id, in.Name, in.ParentID, nullIfEmpty(in.GroupID), in.OwnerID, now); err != nil {
		return nil, fmt.Errorf("create folder: %w", err)
	}
	return r.folderByID(ctx, id)
}

func (r *Repo) folderByID(ctx context.Context, id string) (*domain.DashboardFolder, error) {
	var item domain.DashboardFolder
	err := r.db.QueryRowContext(ctx, `SELECT `+folderColumns+` FROM dashboard_folders f WHERE f.id = $1`,
		id).Scan(&item.ID, &item.Name, &item.ParentID, &item.GroupID, &item.CreatedBy, &item.Position,
		&item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read folder: %w", err)
	}
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

// FolderFor reads one folder the reader may see. A folder in somebody else's space is not found
// rather than forbidden: whether it exists is theirs to know.
func (r *Repo) FolderFor(ctx context.Context, id, userID string) (*domain.DashboardFolder, error) {
	var item domain.DashboardFolder
	err := r.db.QueryRowContext(ctx, `
		SELECT `+folderColumns+`
		FROM dashboard_folders f
		WHERE f.id = $2 AND `+workspaceAccess("f", "$1"),
		userID, id).Scan(&item.ID, &item.Name, &item.ParentID, &item.GroupID, &item.CreatedBy,
		&item.Position, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read folder: %w", err)
	}
	return &item, nil
}

func (r *Repo) RenameFolder(ctx context.Context, id, name string) (*domain.DashboardFolder, error) {
	if _, err := r.db.ExecContext(ctx,
		`UPDATE dashboard_folders SET name = $2, updated_at = now() WHERE id = $1`, id, name); err != nil {
		return nil, fmt.Errorf("rename folder: %w", err)
	}
	return r.folderByID(ctx, id)
}

// DeleteFolder removes the folder. The dashboards in it move back to the top — the cascade drops the
// folders inside it, not the work. That is the schema's answer, not this function's.
func (r *Repo) DeleteFolder(ctx context.Context, id string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM dashboard_folders WHERE id = $1`, id); err != nil {
		return fmt.Errorf("delete folder: %w", err)
	}
	return nil
}

// MoveDashboard puts a dashboard in a folder, or at the top when the folder is nil.
func (r *Repo) MoveDashboard(ctx context.Context, id string, folderID *string) error {
	if _, err := r.db.ExecContext(ctx,
		`UPDATE dashboards SET folder_id = $2, updated_at = now() WHERE id = $1`, id, folderID); err != nil {
		return fmt.Errorf("move dashboard: %w", err)
	}
	return nil
}
