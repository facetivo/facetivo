package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

var ErrProviderSlugTaken = errors.New("provider slug already in use")

const providerColumns = `p.id, p.slug, p.name, p.kind, p.reasoning, p.cache, p.base_url, p.region,
	p.credential IS NOT NULL, p.credential_hint, p.models, p.enabled, p.version,
	p.created_at, p.updated_at`

type ProviderListParams struct {
	Query    string
	Page     int
	PageSize int
}

type ProviderListResult struct {
	Items    []domain.Provider
	Total    int
	Page     int
	PageSize int
}

// ProviderWrite is the full desired state; the service resolves every optional
// field first so the store never guesses whether "empty" means "leave alone".
type ProviderWrite struct {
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

func (s *Store) ListProviders(ctx context.Context, p ProviderListParams) (ProviderListResult, error) {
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
	if err := s.db.QueryRowContext(ctx,
		parametrize(`SELECT COUNT(1) FROM providers p `+where), args...).Scan(&total); err != nil {
		return ProviderListResult{}, fmt.Errorf("count providers: %w", err)
	}

	page, pageSize := clampPage(p.Page, p.PageSize)
	rows, err := s.db.QueryContext(ctx, parametrize(
		`SELECT `+providerColumns+` FROM providers p `+where+
			` ORDER BY p.enabled DESC, lower(p.name) ASC LIMIT ? OFFSET ?`),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return ProviderListResult{}, fmt.Errorf("list providers: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Provider, 0, pageSize)
	for rows.Next() {
		item, err := scanProvider(rows)
		if err != nil {
			return ProviderListResult{}, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return ProviderListResult{}, err
	}
	return ProviderListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s *Store) GetProvider(ctx context.Context, id string) (*domain.Provider, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+providerColumns+` FROM providers p WHERE p.id = $1`, id)
	return scanProvider(row)
}

// ProviderCredential is a separate query on purpose: listings must never pull
// ciphertext into memory for rows nobody is calling.
func (s *Store) ProviderCredential(ctx context.Context, id string) ([]byte, error) {
	var sealed []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT credential FROM providers WHERE id = $1`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read provider credential: %w", err)
	}
	return sealed, nil
}

func (s *Store) CreateProvider(ctx context.Context, in ProviderWrite) (*domain.Provider, error) {
	now := time.Now().UTC().Truncate(time.Second)
	id := newID()

	models, err := encodeModels(in.Models)
	if err != nil {
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO providers (id, slug, name, kind, reasoning, cache, base_url, region, credential,
			credential_hint, models, enabled, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, 1, $13, $13)`,
		id, strings.TrimSpace(in.Slug), strings.TrimSpace(in.Name), string(in.Kind),
		string(in.Reasoning), in.Cache, strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"),
		strings.TrimSpace(in.Region), nullableBytes(in.Credential), in.Hint, models, in.Enabled, now)
	if err != nil {
		if uniqueViolationConstraint(err) == "providers_slug_lower_uniq" {
			return nil, ErrProviderSlugTaken
		}
		return nil, fmt.Errorf("create provider: %w", err)
	}
	return s.GetProvider(ctx, id)
}

func (s *Store) UpdateProvider(ctx context.Context, id string, in ProviderWrite, expectedVersion int64) (*domain.Provider, error) {
	models, err := encodeModels(in.Models)
	if err != nil {
		return nil, err
	}
	result, err := s.db.ExecContext(ctx, `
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
		strings.TrimSpace(in.Region), in.SetCredential, nullableBytes(in.Credential), in.Hint,
		models, in.Enabled, time.Now().UTC(), id, expectedVersion)
	if err != nil {
		if uniqueViolationConstraint(err) == "providers_slug_lower_uniq" {
			return nil, ErrProviderSlugTaken
		}
		return nil, fmt.Errorf("update provider: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		current, err := s.GetProvider(ctx, id)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: current version is %d", ErrConflict, current.Version)
	}
	return s.GetProvider(ctx, id)
}

func (s *Store) DeleteProvider(ctx context.Context, id string, expectedVersion int64) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM providers WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete provider: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := s.GetProvider(ctx, id); err != nil {
			return err
		}
		return ErrConflict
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
		return nil, ErrNotFound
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

func nullableBytes(value []byte) any {
	if len(value) == 0 {
		return nil
	}
	return value
}
