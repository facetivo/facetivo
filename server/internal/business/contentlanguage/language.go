// Package contentlanguage owns the platform's translation policy.
package contentlanguage

import (
	"context"
	"database/sql"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const key = "content.language"
const MissingTranslation = "Add a translation in the platform default language."

type Setting struct {
	Locale  string `json:"locale"`
	Version int64  `json:"version"`
}

type Gap struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Field     string `json:"field"`
	OwnerName string `json:"ownerName,omitempty"`
	SpaceName string `json:"spaceName,omitempty"`
}

type Review struct {
	Gaps  []Gap `json:"gaps"`
	Total int   `json:"total"`
}

type Result struct {
	Setting Setting `json:"setting"`
	Review
}

type Service struct {
	pool  *sql.DB
	authz authorization.Overrides
}

func New(pool *sql.DB, authz authorization.Overrides) *Service {
	return &Service{pool: pool, authz: authz}
}

type reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

const selectSetting = "SELECT value->>'locale', version FROM settings WHERE key=$1"

func readSetting(ctx context.Context, db reader, suffix string) (Setting, error) {
	var s Setting
	err := db.QueryRowContext(ctx, selectSetting+suffix, key).Scan(&s.Locale, &s.Version)
	return s, err
}

func (s *Service) Get(ctx context.Context) (Setting, error) { return readSetting(ctx, s.pool, "") }

func Locale(ctx context.Context, db reader) (string, error) {
	setting, err := readSetting(ctx, db, "")
	return setting.Locale, err
}

// Lock holds a shared lock until the resource write commits. The platform switch takes the
// exclusive lock before reviewing the same resources, so no unreviewed write can slip through.
func Lock(ctx context.Context, tx *sql.Tx) (string, error) {
	setting, err := readSetting(ctx, tx, " FOR SHARE")
	return setting.Locale, err
}

func clean(locale string) (string, error) {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if !domain.IsContentLocale(locale) {
		return "", httpx.ValidationError(map[string]string{"locale": "Pick one of the interface languages this build supports."})
	}
	return locale, nil
}

func (s *Service) Review(ctx context.Context, actor *domain.User, locale string) (Review, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermSettingsUpdate); err != nil {
		return Review{}, err
	}
	locale, err := clean(locale)
	if err != nil {
		return Review{}, err
	}
	return review(ctx, s.pool, locale)
}

func (s *Service) Set(ctx context.Context, actor *domain.User, input Setting) (Result, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermSettingsUpdate); err != nil {
		return Result{}, err
	}
	locale, err := clean(input.Locale)
	if err != nil {
		return Result{}, err
	}

	tx, err := s.pool.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback()
	current, err := readSetting(ctx, tx, " FOR UPDATE")
	if err != nil {
		return Result{}, err
	}
	if current.Version != input.Version {
		return Result{}, httpx.ErrConflict
	}
	if current.Locale == locale {
		return Result{Setting: current, Review: Review{Gaps: []Gap{}}}, nil
	}
	report, err := review(ctx, tx, locale)
	if err != nil {
		return Result{}, err
	}
	if report.Total != 0 {
		return Result{Setting: current, Review: report}, nil
	}

	// Keep the existing on-wire fallback fields for consumers and stored conversation snapshots.
	if _, err = tx.ExecContext(ctx, `SET CONSTRAINTS agents_owner_name_key_uniq DEFERRED`); err != nil {
		return Result{}, err
	}
	for _, statement := range []string{
		`UPDATE agents SET default_locale=$1, name_key=name->>$1, version=version+1 WHERE default_locale<>$1`,
		`UPDATE datasets SET default_locale=$1, version=version+1 WHERE default_locale<>$1`,
		updateDashboardLocales,
	} {
		if _, err = tx.ExecContext(ctx, statement, locale); err != nil {
			return Result{}, err
		}
	}
	var next Setting
	if err = tx.QueryRowContext(ctx, `UPDATE settings SET value=jsonb_build_object('locale',$2::text), version=version+1,
		updated_at=now() WHERE key=$1 RETURNING value->>'locale', version`, key, locale).
		Scan(&next.Locale, &next.Version); err != nil {
		return Result{}, err
	}
	if err = tx.Commit(); err != nil {
		return Result{}, err
	}
	return Result{Setting: next, Review: report}, nil
}
