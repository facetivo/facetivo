package documents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

type VersionSummary struct {
	Version             int64                 `json:"version"`
	Title               string                `json:"title"`
	Format              domain.DocumentFormat `json:"format"`
	CreatedAt           time.Time             `json:"createdAt"`
	CreatedBy           string                `json:"createdBy,omitempty"`
	CreatedByName       string                `json:"createdByName,omitempty"`
	RestoredFromVersion *int64                `json:"restoredFromVersion,omitempty"`
}

type Version struct {
	VersionSummary
	Body string `json:"body"`
}

type VersionList struct {
	Items          []VersionSummary `json:"items"`
	CurrentVersion int64            `json:"currentVersion"`
	NextBefore     int64            `json:"nextBefore,omitempty"`
}

// History is available to the current editors. Previous content may have been private
// even when the published page is now public.
func (s *Service) ListVersions(ctx context.Context, actor *domain.User, id string, before int64, limit int) (VersionList, error) {
	id, err := documentVersionID(actor, id)
	if err != nil {
		return VersionList{}, err
	}
	if before < 0 {
		return VersionList{}, httpx.ValidationError(map[string]string{"before": "choose a positive version"})
	}
	if limit <= 0 {
		limit = 25
	}
	limit = min(limit, 100)
	result, err := s.repo.ListVersions(ctx, id, actor.ID, before, limit)
	return result, translateDocument(err)
}

func (s *Service) GetVersion(ctx context.Context, actor *domain.User, id string, version int64) (*Version, error) {
	id, err := documentVersionID(actor, id)
	if err != nil {
		return nil, err
	}
	item, err := s.repo.GetVersion(ctx, id, actor.ID, version)
	return item, translateDocument(err)
}

// RestoreVersion republishes historical content as a new version while keeping the
// page's current location, visibility, reference name, and all editors' drafts.
func (s *Service) RestoreVersion(ctx context.Context, actor *domain.User, id string, version, expectedVersion int64) (*domain.Document, error) {
	id, err := documentVersionID(actor, id)
	if err != nil {
		return nil, err
	}
	if expectedVersion <= 0 {
		return nil, httpx.ValidationError(map[string]string{"expectedVersion": "Choose the current document version."})
	}
	updated, err := s.repo.RestoreVersion(ctx, id, actor.ID, version, expectedVersion)
	return updated, translateDocument(err)
}

func documentVersionID(actor *domain.User, id string) (string, error) {
	if actor == nil {
		return "", httpx.ErrForbidden
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return "", httpx.ErrNotFound
	}
	return parsed.String(), nil
}

func loadDocumentForWrite(ctx context.Context, tx *sql.Tx, id string, expectedVersion int64) (*domain.Document, error) {
	doc, err := scanDocument(tx.QueryRowContext(ctx, `SELECT `+documentColumns+` FROM documents WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return nil, err
	}
	if doc.Version != expectedVersion {
		return nil, platformdb.ErrConflict
	}
	return doc, nil
}

func insertDocumentVersion(ctx context.Context, tx *sql.Tx, doc *domain.Document, actorID string, restoredFrom *int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO document_versions
		(document_id, version, title, body, format, created_at, created_by, restored_from_version)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, '')::uuid, $8)`,
		doc.ID, doc.Version, doc.Title, doc.Body, doc.Format, doc.UpdatedAt, actorID, restoredFrom)
	if err != nil {
		return fmt.Errorf("save document version: %w", err)
	}
	return nil
}

const versionSummaryColumns = `v.version, v.title, v.format, v.created_at,
	COALESCE(v.created_by::text, ''), COALESCE(u.name, ''), v.restored_from_version`

// Apply the same owner and workspace rules as writable under the database snapshot
// that reads or restores history. A move or membership change can revoke access.
const historyEditable = `(d.owner_id = $2::uuid OR EXISTS (
	SELECT 1 FROM groups g WHERE g.id = d.group_id AND (g.everyone OR EXISTS (
		SELECT 1 FROM group_members m WHERE m.group_id = g.id AND m.user_id = $2::uuid))))`

func (r *Repo) ListVersions(ctx context.Context, id, actorID string, before int64, limit int) (VersionList, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return VersionList{}, err
	}
	defer tx.Rollback()
	result := VersionList{Items: []VersionSummary{}}
	if err := tx.QueryRowContext(ctx, `SELECT d.version FROM documents d WHERE d.id=$1 AND `+historyEditable,
		id, actorID).Scan(&result.CurrentVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return VersionList{}, platformdb.ErrNotFound
		}
		return VersionList{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+versionSummaryColumns+`
		FROM document_versions v LEFT JOIN users u ON u.id = v.created_by
		WHERE v.document_id=$1 AND ($2::bigint = 0 OR v.version < $2)
		ORDER BY v.version DESC LIMIT $3`, id, before, limit+1)
	if err != nil {
		return VersionList{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var item VersionSummary
		if err := rows.Scan(&item.Version, &item.Title, &item.Format, &item.CreatedAt,
			&item.CreatedBy, &item.CreatedByName, &item.RestoredFromVersion); err != nil {
			return VersionList{}, err
		}
		item.CreatedAt = item.CreatedAt.UTC()
		result.Items = append(result.Items, item)
	}
	if err := rows.Err(); err != nil {
		return VersionList{}, err
	}
	if len(result.Items) > limit {
		result.Items = result.Items[:limit]
		result.NextBefore = result.Items[limit-1].Version
	}
	return result, nil
}

func scanVersion(row scanner) (*Version, error) {
	var item Version
	if err := row.Scan(&item.Version, &item.Title, &item.Format, &item.CreatedAt,
		&item.CreatedBy, &item.CreatedByName, &item.RestoredFromVersion, &item.Body); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
		}
		return nil, err
	}
	item.CreatedAt = item.CreatedAt.UTC()
	return &item, nil
}

func (r *Repo) GetVersion(ctx context.Context, id, actorID string, version int64) (*Version, error) {
	return scanVersion(r.db.QueryRowContext(ctx, `SELECT `+versionSummaryColumns+`, v.body
		FROM document_versions v JOIN documents d ON d.id = v.document_id
		LEFT JOIN users u ON u.id = v.created_by
		WHERE v.document_id=$1 AND `+historyEditable+` AND v.version=$3`, id, actorID, version))
}

func (r *Repo) RestoreVersion(ctx context.Context, id, actorID string, version, expectedVersion int64) (*domain.Document, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var currentVersion int64
	if err := tx.QueryRowContext(ctx, `SELECT d.version FROM documents d WHERE d.id=$1 AND `+historyEditable+` FOR UPDATE`,
		id, actorID).Scan(&currentVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
		}
		return nil, err
	}
	if currentVersion != expectedVersion {
		return nil, platformdb.ErrConflict
	}
	row := tx.QueryRowContext(ctx, `UPDATE documents d SET
		title = v.title, body = v.body, format = v.format, body_sha256 = `+bodyDigestSQL("v.body")+`,
		published = true, version = d.version + 1, updated_at = $4
		FROM document_versions v WHERE d.id = $1 AND `+historyEditable+` AND v.document_id = d.id AND v.version=$3
		RETURNING d.id, d.owner_id, d.group_id, d.parent_id, d.position, d.title, d.slug, d.format, d.visibility,
			d.body, d.body_sha256, d.published, d.version, d.created_at, d.updated_at`, id, actorID, version, time.Now().UTC())
	updated, err := scanDocument(row)
	if err != nil {
		return nil, err
	}
	if err := insertDocumentVersion(ctx, tx, updated, actorID, &version); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit document restore: %w", err)
	}
	return updated, nil
}
