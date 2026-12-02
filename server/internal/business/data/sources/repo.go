package sources

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

var ErrDataSourceSlugTaken = errors.New("data source slug already in use")

const datasourceColumns = `d.id, d.slug, d.name, d.engine, d.host, d.port, d.database_name, d.catalog,
	d.username, d.password IS NOT NULL, d.password_hint, d.params, d.enabled, d.restricted,
	d.version, d.created_at, d.updated_at`

type DataSourceListParams struct {
	Query    string
	Page     int
	PageSize int
}

type DataSourceListResult struct {
	Items    []domain.DataSource
	Total    int
	Page     int
	PageSize int
}

// DataSourceWrite is the full desired state; the service resolves every optional
// field first so the store never guesses whether "empty" means "leave alone".
type DataSourceWrite struct {
	Slug     string
	Name     string
	Engine   string
	Host     string
	Port     int
	Database string
	Catalog  string
	Username string

	// SetPassword distinguishes "keep what is stored" from "replace it". When
	// true, Password holds the sealed bytes (nil clears it) and Hint the mask.
	SetPassword bool
	Password    []byte
	Hint        string

	Params  map[string]string
	Enabled bool
	// Restricted decides whether a grant is needed to query through this connection.
	Restricted bool
}

func (r *Repo) ListDataSources(ctx context.Context, p DataSourceListParams) (DataSourceListResult, error) {
	var (
		where string
		args  []any
	)
	if q := strings.TrimSpace(p.Query); q != "" {
		like := "%" + strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(q, "%", `\%`), "_", `\_`)) + "%"
		where = `WHERE lower(d.name) LIKE ? ESCAPE '\' OR lower(d.slug) LIKE ? ESCAPE '\'
			OR lower(d.host) LIKE ? ESCAPE '\' OR lower(d.database_name) LIKE ? ESCAPE '\'`
		args = append(args, like, like, like, like)
	}

	var total int
	if err := r.db.QueryRowContext(ctx,
		platformdb.Parametrize(`SELECT COUNT(1) FROM datasources d `+where), args...).Scan(&total); err != nil {
		return DataSourceListResult{}, fmt.Errorf("count data sources: %w", err)
	}

	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	rows, err := r.db.QueryContext(ctx, platformdb.Parametrize(
		`SELECT `+datasourceColumns+` FROM datasources d `+where+
			` ORDER BY d.enabled DESC, lower(d.name) ASC LIMIT ? OFFSET ?`),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return DataSourceListResult{}, fmt.Errorf("list data sources: %w", err)
	}
	defer rows.Close()

	items := make([]domain.DataSource, 0, pageSize)
	for rows.Next() {
		item, err := scanDataSource(rows)
		if err != nil {
			return DataSourceListResult{}, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return DataSourceListResult{}, err
	}
	return DataSourceListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (r *Repo) GetDataSource(ctx context.Context, id string) (*domain.DataSource, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+datasourceColumns+` FROM datasources d WHERE d.id = $1`, id)
	return scanDataSource(row)
}

// DataSourcePassword is a separate query on purpose: listings must never pull
// ciphertext into memory for rows nobody is connecting to.
func (r *Repo) DataSourcePassword(ctx context.Context, id string) ([]byte, error) {
	var sealed []byte
	err := r.db.QueryRowContext(ctx,
		`SELECT password FROM datasources WHERE id = $1`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read data source password: %w", err)
	}
	return sealed, nil
}

func (r *Repo) CreateDataSource(ctx context.Context, in DataSourceWrite) (*domain.DataSource, error) {
	now := time.Now().UTC().Truncate(time.Second)
	id := platformdb.NewID()

	params, err := encodeParams(in.Params)
	if err != nil {
		return nil, err
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO datasources (id, slug, name, engine, host, port, database_name, catalog, username,
			password, password_hint, params, enabled, restricted, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, 1, $15, $15)`,
		id, strings.TrimSpace(in.Slug), strings.TrimSpace(in.Name), strings.TrimSpace(in.Engine),
		strings.TrimSpace(in.Host), in.Port, strings.TrimSpace(in.Database), strings.TrimSpace(in.Catalog),
		strings.TrimSpace(in.Username),
		platformdb.NullableBytes(in.Password), in.Hint, params, in.Enabled, in.Restricted, now)
	if err != nil {
		if platformdb.UniqueConstraint(err) == "datasources_slug_lower_uniq" {
			return nil, ErrDataSourceSlugTaken
		}
		return nil, fmt.Errorf("create data source: %w", err)
	}
	return r.GetDataSource(ctx, id)
}

func (r *Repo) UpdateDataSource(ctx context.Context, id string, in DataSourceWrite, expectedVersion int64) (*domain.DataSource, error) {
	params, err := encodeParams(in.Params)
	if err != nil {
		return nil, err
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE datasources SET
			slug          = $1,
			name          = $2,
			engine        = $3,
			host          = $4,
			port          = $5,
			database_name = $6,
			catalog       = $7,
			username      = $8,
			password      = CASE WHEN $9 THEN $10 ELSE password END,
			password_hint = CASE WHEN $9 THEN $11 ELSE password_hint END,
			params        = $12,
			enabled       = $13,
			restricted    = $14,
			version       = version + 1,
			updated_at    = $15
		WHERE id = $16 AND version = $17`,
		strings.TrimSpace(in.Slug), strings.TrimSpace(in.Name), strings.TrimSpace(in.Engine),
		strings.TrimSpace(in.Host), in.Port, strings.TrimSpace(in.Database), strings.TrimSpace(in.Catalog),
		strings.TrimSpace(in.Username),
		in.SetPassword, platformdb.NullableBytes(in.Password), in.Hint,
		params, in.Enabled, in.Restricted, time.Now().UTC(), id, expectedVersion)
	if err != nil {
		if platformdb.UniqueConstraint(err) == "datasources_slug_lower_uniq" {
			return nil, ErrDataSourceSlugTaken
		}
		return nil, fmt.Errorf("update data source: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		current, err := r.GetDataSource(ctx, id)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: current version is %d", platformdb.ErrConflict, current.Version)
	}
	return r.GetDataSource(ctx, id)
}

func (r *Repo) DeleteDataSource(ctx context.Context, id string, expectedVersion int64) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM datasources WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		if platformdb.IsForeignKeyViolation(err) {
			return httpx.NewError(http.StatusConflict, "datasource_in_use", "A dataset domain still uses this connection.")
		}
		return fmt.Errorf("delete data source: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := r.GetDataSource(ctx, id); err != nil {
			return err
		}
		return platformdb.ErrConflict
	}
	return nil
}

func encodeParams(params map[string]string) ([]byte, error) {
	if params == nil {
		params = map[string]string{}
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("encode data source params: %w", err)
	}
	return encoded, nil
}

func scanDataSource(row scanner) (*domain.DataSource, error) {
	var (
		item   domain.DataSource
		params []byte
	)
	err := row.Scan(&item.ID, &item.Slug, &item.Name, &item.Engine, &item.Host, &item.Port,
		&item.Database, &item.Catalog, &item.Username, &item.HasPassword, &item.PasswordHint,
		&params, &item.Enabled, &item.Restricted, &item.Version, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan data source: %w", err)
	}

	item.Params = map[string]string{}
	if len(params) > 0 {
		if err := json.Unmarshal(params, &item.Params); err != nil {
			return nil, fmt.Errorf("decode data source params: %w", err)
		}
	}
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

// scanner is one row, read column by column: a query and the scan of its result share a reader.
type scanner interface {
	Scan(dest ...any) error
}

// ReachableDataSources is what this person may query, as `datasource_list` hands it over.
//
// Filtered by the same rule the query itself is checked against: the list may not name a
// connection the run would then be refused. Not cached and not paged — a caller that asks what it
// can reach is asking a question with a short answer.
func (r *Repo) ReachableDataSources(ctx context.Context,
	actorID string, groups []string) ([]domain.DataSourceSummary, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT d.slug, d.name, d.engine, d.database_name
		FROM datasources d
		WHERE d.enabled AND (
			NOT d.restricted
			OR EXISTS (
				SELECT 1 FROM datasource_grants g
				WHERE g.datasource_id = d.id
				  AND ((g.principal_type = 'user' AND g.principal_id = $1)
				    OR (g.principal_type = 'group' AND g.principal_id = ANY($2::uuid[]))))
		)
		ORDER BY d.slug`, actorID, platformdb.UUIDArray(groups))
	if err != nil {
		return nil, fmt.Errorf("list reachable data sources: %w", err)
	}
	defer rows.Close()

	items := make([]domain.DataSourceSummary, 0, 8)
	for rows.Next() {
		var item domain.DataSourceSummary
		if err := rows.Scan(&item.Slug, &item.Name, &item.Engine, &item.Database); err != nil {
			return nil, fmt.Errorf("scan reachable data source: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// DataSourceBySlug resolves what a model named. A slug is what travels in a prompt and in a
// tool call: an id is a uuid, and nobody types one into a statement.
func (r *Repo) DataSourceBySlug(ctx context.Context, slug string) (*domain.DataSource, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+datasourceColumns+` FROM datasources d WHERE d.slug = $1`, slug)
	return scanDataSource(row)
}

// Repo persists data source connections, encrypted credentials and their grants.
type Repo struct {
	db    platformdb.Conn
	audit *audit.Repo
}

func NewRepo(pool *sql.DB, log *audit.Repo) *Repo {
	return &Repo{db: platformdb.Fenced(pool), audit: log}
}
