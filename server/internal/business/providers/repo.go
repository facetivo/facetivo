package providers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

var ErrSlugTaken = errors.New("provider slug already in use")

// Repo is this module's own access to its table.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

const providerColumns = `p.id, p.slug, p.name, p.kind, p.reasoning, p.cache, p.base_url, p.region,
	p.credential IS NOT NULL, p.credential_hint, p.models, p.enabled, p.version,
	p.created_at, p.updated_at`

type ListParams struct {
	Query    string
	Page     int
	PageSize int
}

type ListResult struct {
	Items    []domain.Provider
	Total    int
	Page     int
	PageSize int
}

// Write is the full desired state; the service resolves every optional
// field first so the store never guesses whether "empty" means "leave alone".
type Write struct {
	Slug      string
	Name      string
	Kind      domain.ProviderKind
	Reasoning domain.Reasoning
	Cache     bool
	BaseURL   string
	Region    string

	// SetCredential distinguishes "keep what is stored" from "replace it". When
	// true, Credential holds the sealed bytes (nil clears it) and Hint the mask.
	SetCredential bool
	Credential    []byte
	Hint          string

	Models  []domain.ProviderModel
	Enabled bool
}

func (r *Repo) ListProviders(ctx context.Context, p ListParams) (ListResult, error) {
	var (
		where string
		args  []any
	)
	if q := strings.TrimSpace(p.Query); q != "" {
		like := "%" + strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(q, "%", `\%`), "_", `\_`)) + "%"
		where = `WHERE lower(p.name) LIKE ? ESCAPE '\' OR lower(p.slug) LIKE ? ESCAPE '\'
			OR lower(p.base_url) LIKE ? ESCAPE '\'`
		args = append(args, like, like, like)
	}

	var total int
	if err := r.db.QueryRowContext(ctx,
		platformdb.Parametrize(`SELECT COUNT(1) FROM providers p `+where), args...).Scan(&total); err != nil {
		return ListResult{}, fmt.Errorf("count providers: %w", err)
	}

	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	rows, err := r.db.QueryContext(ctx, platformdb.Parametrize(
		`SELECT `+providerColumns+` FROM providers p `+where+
			` ORDER BY p.enabled DESC, lower(p.name) ASC LIMIT ? OFFSET ?`),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return ListResult{}, fmt.Errorf("list providers: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Provider, 0, pageSize)
	for rows.Next() {
		item, err := scanProvider(rows)
		if err != nil {
			return ListResult{}, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return ListResult{}, err
	}
	return ListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (r *Repo) GetProvider(ctx context.Context, id string) (*domain.Provider, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+providerColumns+` FROM providers p WHERE p.id = $1`, id)
	return scanProvider(row)
}

// ProviderCredential is a separate query on purpose: listings must never pull
// ciphertext into memory for rows nobody is calling.
func (r *Repo) ProviderCredential(ctx context.Context, id string) ([]byte, error) {
	var sealed []byte
	err := r.db.QueryRowContext(ctx,
		`SELECT credential FROM providers WHERE id = $1`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read provider credential: %w", err)
	}
	return sealed, nil
}

func (r *Repo) CreateProvider(ctx context.Context, in Write) (*domain.Provider, error) {
	now := time.Now().UTC().Truncate(time.Second)
	id := platformdb.NewID()

	models, err := encodeModels(in.Models)
	if err != nil {
		return nil, err
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO providers (id, slug, name, kind, reasoning, cache, base_url, region, credential,
			credential_hint, models, enabled, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, 1, $13, $13)`,
		id, strings.TrimSpace(in.Slug), strings.TrimSpace(in.Name), string(in.Kind),
		string(in.Reasoning), in.Cache, strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"),
		strings.TrimSpace(in.Region), platformdb.NullableBytes(in.Credential), in.Hint, models, in.Enabled, now)
	if err != nil {
		if platformdb.UniqueConstraint(err) == "providers_slug_lower_uniq" {
			return nil, ErrSlugTaken
		}
		return nil, fmt.Errorf("create provider: %w", err)
	}
	return r.GetProvider(ctx, id)
}

func (r *Repo) UpdateProvider(ctx context.Context, id string, in Write, expectedVersion int64) (*domain.Provider, error) {
	models, err := encodeModels(in.Models)
	if err != nil {
		return nil, err
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE providers SET
			slug            = $1,
			name            = $2,
			kind            = $3,
			reasoning       = $4,
			cache           = $5,
			base_url        = $6,
			region          = $7,
			credential      = CASE WHEN $8 THEN $9 ELSE credential END,
			credential_hint = CASE WHEN $8 THEN $10 ELSE credential_hint END,
			models          = $11,
			enabled         = $12,
			version         = version + 1,
			updated_at      = $13
		WHERE id = $14 AND version = $15`,
		strings.TrimSpace(in.Slug), strings.TrimSpace(in.Name), string(in.Kind),
		string(in.Reasoning), in.Cache, strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"),
		strings.TrimSpace(in.Region), in.SetCredential, platformdb.NullableBytes(in.Credential), in.Hint,
		models, in.Enabled, time.Now().UTC(), id, expectedVersion)
	if err != nil {
		if platformdb.UniqueConstraint(err) == "providers_slug_lower_uniq" {
			return nil, ErrSlugTaken
		}
		return nil, fmt.Errorf("update provider: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		current, err := r.GetProvider(ctx, id)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: current version is %d", platformdb.ErrConflict, current.Version)
	}
	return r.GetProvider(ctx, id)
}

func (r *Repo) DeleteProvider(ctx context.Context, id string, expectedVersion int64) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM providers WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete provider: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := r.GetProvider(ctx, id); err != nil {
			return err
		}
		return platformdb.ErrConflict
	}
	return nil
}

func encodeModels(models []domain.ProviderModel) ([]byte, error) {
	if models == nil {
		models = []domain.ProviderModel{}
	}
	encoded, err := json.Marshal(models)
	if err != nil {
		return nil, fmt.Errorf("encode provider models: %w", err)
	}
	return encoded, nil
}

func scanProvider(row scanner) (*domain.Provider, error) {
	var (
		item      domain.Provider
		kind      string
		reasoning string
		models    []byte
	)
	err := row.Scan(&item.ID, &item.Slug, &item.Name, &kind, &reasoning, &item.Cache,
		&item.BaseURL, &item.Region, &item.HasCredential, &item.CredentialHint, &models,
		&item.Enabled, &item.Version, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan provider: %w", err)
	}
	item.Kind = domain.ProviderKind(kind)
	item.Reasoning = domain.Reasoning(reasoning)

	item.Models = []domain.ProviderModel{}
	if len(models) > 0 {
		if err := json.Unmarshal(models, &item.Models); err != nil {
			return nil, fmt.Errorf("decode provider models: %w", err)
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
