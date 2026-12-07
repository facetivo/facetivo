package dashboards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

type VersionSummary struct {
	Version             int64     `json:"version"`
	Name                string    `json:"name"`
	CreatedAt           time.Time `json:"createdAt"`
	CreatedBy           string    `json:"createdBy,omitempty"`
	CreatedByName       string    `json:"createdByName,omitempty"`
	RestoredFromVersion *int64    `json:"restoredFromVersion,omitempty"`
}

type Version struct {
	VersionSummary
	Description string               `json:"description"`
	Body        domain.DashboardBody `json:"body"`
}

type VersionList struct {
	Items          []VersionSummary `json:"items"`
	CurrentVersion int64            `json:"currentVersion"`
	NextBefore     int64            `json:"nextBefore,omitempty"`
}

func recordDashboardVersion(ctx context.Context, tx *sql.Tx, id, actorID string, restoredFrom int64) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO dashboard_versions (dashboard_id, version, name, description, body, created_at, created_by, restored_from_version)
		SELECT id, version, name, description, body,
			CASE WHEN version = 1 THEN created_at ELSE clock_timestamp() END, $2, NULLIF($3::bigint, 0)
		FROM dashboards WHERE id = $1 AND published`, id, actorID, restoredFrom)
	if err != nil {
		return fmt.Errorf("save dashboard version: %w", err)
	}
	return nil
}

func (s *Service) ListVersions(ctx context.Context, actor *domain.User, id string, before int64, limit int) (VersionList, error) {
	id, err := dashboardVersionID(actor, id)
	if err != nil {
		return VersionList{}, err
	}
	if before < 0 {
		return VersionList{}, httpx.ValidationError(map[string]string{"before": "Choose a positive version."})
	}
	if limit <= 0 {
		limit = 25
	}
	limit = min(limit, 100)
	return s.repo.listVersions(ctx, id, actor.ID, before, limit)
}

func (s *Service) GetVersion(ctx context.Context, actor *domain.User, id string, version int64) (*Version, error) {
	id, err := dashboardVersionID(actor, id)
	if err != nil {
		return nil, err
	}
	return s.repo.getVersion(ctx, id, actor.ID, version)
}

func (s *Service) RestoreVersion(ctx context.Context, actor *domain.User, id string, version, expectedVersion int64) (*domain.Dashboard, error) {
	id, err := dashboardVersionID(actor, id)
	if err != nil {
		return nil, err
	}
	board, err := s.editableDashboard(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if expectedVersion <= 0 {
		return nil, httpx.ValidationError(map[string]string{"expectedVersion": "Read the current dashboard before restoring a version."})
	}
	if !board.Published {
		return nil, httpx.ErrNotFound
	}
	if board.Version != expectedVersion {
		return nil, httpx.ErrConflict
	}
	old, err := s.repo.getVersion(ctx, board.ID, actor.ID, version)
	if err != nil {
		return nil, err
	}
	if _, err := s.validateDashboardDraft(ctx, actor, board, DashboardInput{
		Name: old.Name, Description: old.Description, Body: old.Body,
	}); err != nil {
		return nil, err
	}
	return s.repo.restoreVersion(ctx, board.ID, actor.ID,
		DashboardWrite{Name: old.Name, Description: old.Description}, version, expectedVersion)
}

func dashboardVersionID(actor *domain.User, id string) (string, error) {
	if actor == nil {
		return "", httpx.ErrForbidden
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return "", httpx.ErrNotFound
	}
	return parsed.String(), nil
}

const dashboardVersionAuthorName = `COALESCE(NULLIF(u.name, ''), u.username, '')`

func (r *Repo) listVersions(ctx context.Context, id, actorID string, before int64, limit int) (VersionList, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT d.version, v.version, v.name, v.created_at, COALESCE(v.created_by::text, ''),
			`+dashboardVersionAuthorName+`, v.restored_from_version
		FROM dashboards d
		LEFT JOIN LATERAL (
			SELECT version, name, created_at, created_by, restored_from_version FROM dashboard_versions
			WHERE dashboard_id = d.id AND ($3::bigint = 0 OR version < $3)
			ORDER BY version DESC
			LIMIT $4
		) v ON d.published
		LEFT JOIN users u ON u.id = v.created_by AND u.deleted_at IS NULL
		WHERE d.id = $1 AND `+workspaceAccess("d", "$2")+`
		ORDER BY v.version DESC`, id, actorID, before, limit+1)
	if err != nil {
		return VersionList{}, err
	}
	defer rows.Close()
	result := VersionList{Items: make([]VersionSummary, 0, limit)}
	for rows.Next() {
		var item VersionSummary
		var version *int64
		var name *string
		var createdAt *time.Time
		if err := rows.Scan(&result.CurrentVersion, &version, &name, &createdAt,
			&item.CreatedBy, &item.CreatedByName, &item.RestoredFromVersion); err != nil {
			return VersionList{}, err
		}
		if version == nil {
			continue
		}
		item.Version, item.Name, item.CreatedAt = *version, *name, createdAt.UTC()
		result.Items = append(result.Items, item)
	}
	if err := rows.Err(); err != nil {
		return VersionList{}, err
	}
	if result.CurrentVersion == 0 {
		return VersionList{}, httpx.ErrNotFound
	}
	if len(result.Items) > limit {
		result.Items = result.Items[:limit]
		result.NextBefore = result.Items[limit-1].Version
	}
	return result, nil
}

func (r *Repo) getVersion(ctx context.Context, id, actorID string, version int64) (*Version, error) {
	var item Version
	var body []byte
	err := r.db.QueryRowContext(ctx, `
		SELECT v.version, v.name, v.created_at, COALESCE(v.created_by::text, ''),
			`+dashboardVersionAuthorName+`, v.restored_from_version, v.description, v.body
		FROM dashboard_versions v
		JOIN dashboards d ON d.id = v.dashboard_id AND d.published
		LEFT JOIN users u ON u.id = v.created_by AND u.deleted_at IS NULL
		WHERE d.id = $1 AND v.version = $3 AND `+workspaceAccess("d", "$2"), id, actorID, version).
		Scan(&item.Version, &item.Name, &item.CreatedAt, &item.CreatedBy, &item.CreatedByName,
			&item.RestoredFromVersion, &item.Description, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	item.CreatedAt = item.CreatedAt.UTC()
	item.Body, err = decodeDashboardBody(body)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *Repo) restoreVersion(ctx context.Context, id, actorID string, write DashboardWrite,
	version, expectedVersion int64) (*domain.Dashboard, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	locale, err := contentlanguage.Lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	item, err := updatePublishedDashboard(ctx, tx, id, actorID, write, expectedVersion, locale, false, version)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return item, nil
}

// Keep the saved layout and its panel definitions intact, applying the current
// platform language to the panel fallback metadata before writing the restored copy.
func dashboardVersionBody(ctx context.Context, tx *sql.Tx, id string, version int64, locale string) ([]byte, error) {
	var body []byte
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(jsonb_set(v.body, '{panels}', panels.value), v.body)
		FROM dashboard_versions v
		CROSS JOIN LATERAL (
			SELECT jsonb_agg(CASE WHEN p.value ?| ARRAY['title', 'labels', 'defaultLocale']
				THEN jsonb_set(p.value, '{defaultLocale}', to_jsonb($3::text)) ELSE p.value END ORDER BY p.position) AS value
			FROM jsonb_array_elements(CASE WHEN jsonb_typeof(v.body -> 'panels') = 'array'
				THEN v.body -> 'panels' END) WITH ORDINALITY AS p(value, position)
		) panels
		WHERE v.dashboard_id = $1 AND v.version = $2`, id, version, locale).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	return body, err
}
