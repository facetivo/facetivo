package dashboards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const dashboardDraftColumns = `dashboard_id, name, description, body, version, base_version, updated_at`

func (r *Repo) CreateDashboardWithDraft(ctx context.Context, in DashboardWrite) (*domain.Dashboard, *domain.DashboardDraft, error) {
	id := platformdb.NewID()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	shell := in
	shell.Description = ""
	shell.Body = domain.DashboardBody{}
	if err := insertDashboard(ctx, tx, id, shell, "", false, time.Now().UTC().Truncate(time.Second)); err != nil {
		return nil, nil, err
	}
	board, err := scanDashboard(tx.QueryRowContext(ctx, `SELECT `+dashboardColumns+`, true FROM dashboards d WHERE d.id = $1`, id))
	if err != nil {
		return nil, nil, err
	}
	draft, err := insertDashboardDraft(ctx, tx, id, in, board.Version)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return board, draft, nil
}

func (r *Repo) GetDashboardDraft(ctx context.Context, id, actorID string) (*domain.DashboardDraft, error) {
	draft, err := scanDashboardDraft(r.db.QueryRowContext(ctx, `SELECT `+dashboardDraftColumns+`
		FROM dashboard_drafts WHERE dashboard_id = $1 AND EXISTS (
			SELECT 1 FROM dashboards d WHERE d.id = $1 AND `+workspaceAccess("d", "$2")+`)`, id, actorID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return draft, err
}

func (r *Repo) SaveDashboardDraft(ctx context.Context, id, actorID string, in DashboardWrite,
	baseVersion, expectedDraftVersion int64) (*domain.DashboardDraft, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	currentVersion, err := lockDashboardForDraft(ctx, tx, id, actorID)
	if err != nil {
		return nil, err
	}
	if currentVersion != baseVersion {
		return nil, httpx.ErrConflict
	}
	var draft *domain.DashboardDraft
	if expectedDraftVersion == 0 {
		draft, err = insertDashboardDraft(ctx, tx, id, in, baseVersion)
	} else {
		draft, err = updateDashboardDraft(ctx, tx, id, in, baseVersion, expectedDraftVersion)
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return draft, nil
}

func (r *Repo) PublishDashboardDraft(ctx context.Context, id, actorID string, expectedDraftVersion int64) (*domain.Dashboard, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// The platform language switch locks its setting before updating published boards.
	locale, err := contentlanguage.Lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	currentVersion, err := lockDashboardForDraft(ctx, tx, id, actorID)
	if err != nil {
		return nil, err
	}
	draft, err := removeDashboardDraft(ctx, tx, id, expectedDraftVersion, currentVersion)
	if err != nil {
		return nil, err
	}
	write := DashboardWrite{Name: draft.Name, Description: draft.Description, Body: draft.Body}
	board, err := updatePublishedDashboard(ctx, tx, id, actorID, write, currentVersion, locale, true, 0)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return board, nil
}

func (r *Repo) DiscardDashboardDraft(ctx context.Context, id, actorID string, expectedDraftVersion int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := lockDashboardForDraft(ctx, tx, id, actorID); err != nil {
		return err
	}
	if _, err := removeDashboardDraft(ctx, tx, id, expectedDraftVersion, 0); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM dashboards WHERE id = $1 AND NOT published`, id); err != nil {
		return fmt.Errorf("delete unpublished dashboard: %w", err)
	}
	return tx.Commit()
}

// Lock the parent so a draft write and a canonical update cannot compare against different states.
func lockDashboardForDraft(ctx context.Context, tx *sql.Tx, id, actorID string) (int64, error) {
	var version int64
	err := tx.QueryRowContext(ctx, `SELECT version FROM dashboards d
		WHERE d.id = $1 AND `+workspaceAccess("d", "$2")+` FOR UPDATE`, id, actorID).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, httpx.ErrNotFound
	}
	return version, err
}

func insertDashboardDraft(ctx context.Context, tx *sql.Tx, id string, in DashboardWrite, baseVersion int64) (*domain.DashboardDraft, error) {
	payload, err := marshalDashboardBody(in.Body, "")
	if err != nil {
		return nil, err
	}
	return changedDashboardDraft(tx.QueryRowContext(ctx, `
		INSERT INTO dashboard_drafts (dashboard_id, name, description, body, base_version)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (dashboard_id) DO NOTHING
		RETURNING `+dashboardDraftColumns, id, in.Name, in.Description, payload, baseVersion))
}

func updateDashboardDraft(ctx context.Context, tx *sql.Tx, id string, in DashboardWrite,
	baseVersion, expectedDraftVersion int64) (*domain.DashboardDraft, error) {
	payload, err := marshalDashboardBody(in.Body, "")
	if err != nil {
		return nil, err
	}
	return changedDashboardDraft(tx.QueryRowContext(ctx, `
		UPDATE dashboard_drafts SET name = $2, description = $3, body = $4,
			version = DEFAULT, updated_at = now()
		WHERE dashboard_id = $1 AND base_version = $5 AND version = $6
		RETURNING `+dashboardDraftColumns, id, in.Name, in.Description, payload, baseVersion, expectedDraftVersion))
}

func removeDashboardDraft(ctx context.Context, tx *sql.Tx, id string, version, baseVersion int64) (*domain.DashboardDraft, error) {
	return changedDashboardDraft(tx.QueryRowContext(ctx, `DELETE FROM dashboard_drafts
		WHERE dashboard_id = $1 AND version = $2 AND ($3 = 0 OR base_version = $3)
		RETURNING `+dashboardDraftColumns, id, version, baseVersion))
}

func changedDashboardDraft(row scanner) (*domain.DashboardDraft, error) {
	draft, err := scanDashboardDraft(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrConflict
	}
	return draft, err
}

func scanDashboardDraft(row scanner) (*domain.DashboardDraft, error) {
	var draft domain.DashboardDraft
	var body []byte
	if err := row.Scan(&draft.DashboardID, &draft.Name, &draft.Description, &body,
		&draft.Version, &draft.BaseVersion, &draft.UpdatedAt); err != nil {
		return nil, fmt.Errorf("scan dashboard draft: %w", err)
	}
	var err error
	draft.Body, err = decodeDashboardBody(body)
	if err != nil {
		return nil, err
	}
	draft.UpdatedAt = draft.UpdatedAt.UTC()
	return &draft, nil
}
