package presets

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// ErrKeyTaken is a key already used in the same space, personal or group.
var ErrKeyTaken = errors.New("preset key already in use")

// Write is one preset as it is created or replaced. Which space it lives in is the caller's
// decision — by the time a write reaches here, the actor has been shown to belong there.
type Write struct {
	OwnerID string
	GroupID string
	Key     string
	Kind    domain.PresetKind
	Title   string
	Body    string
	Enabled bool
}

// Repo is this module's own access to the library of texts.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }

const presetColumns = `p.id, p.owner_id, coalesce(p.group_id::text, ''), p.key, p.kind, p.title,
	p.body, p.enabled, p.version, p.created_at, p.updated_at`

// ListPresets is every preset the reader may install: their own, and the ones owned by a group they
// are in. A group preset is a team's own writing, not a second kind of thing.
func (r *Repo) ListPresets(ctx context.Context, userID string) ([]domain.Preset, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+presetColumns+`
		FROM presets p
		WHERE (p.group_id IS NULL AND p.owner_id = $1)
		   OR (p.group_id IS NOT NULL AND EXISTS (
		        SELECT 1 FROM group_members m
		        WHERE m.group_id = p.group_id AND m.user_id = $1))
		ORDER BY p.group_id NULLS FIRST, p.kind, lower(p.title)`, userID)
	if err != nil {
		return nil, fmt.Errorf("list presets: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Preset, 0, 16)
	for rows.Next() {
		item, err := scanPreset(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// GetPreset reads one the reader may see. A preset in somebody else's space is not found rather than
// forbidden: whether it exists is theirs to know.
func (r *Repo) GetPreset(ctx context.Context, id, userID string) (*domain.Preset, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT `+presetColumns+`
		FROM presets p
		WHERE p.id = $2 AND (
		       (p.group_id IS NULL AND p.owner_id = $1)
		    OR (p.group_id IS NOT NULL AND EXISTS (
		         SELECT 1 FROM group_members m
		         WHERE m.group_id = p.group_id AND m.user_id = $1)))`, userID, id)
	return scanPreset(row)
}

// PresetByKey finds one by the name a person or a model calls it by. The caller's own space is
// searched first: a personal `colors` is how somebody says "not the team's colours, this time".
func (r *Repo) PresetByKey(ctx context.Context, userID, key string) (*domain.Preset, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT `+presetColumns+`
		FROM presets p
		WHERE p.key = $2 AND (
		       (p.group_id IS NULL AND p.owner_id = $1)
		    OR (p.group_id IS NOT NULL AND EXISTS (
		         SELECT 1 FROM group_members m
		         WHERE m.group_id = p.group_id AND m.user_id = $1)))
		ORDER BY p.group_id NULLS FIRST
		LIMIT 1`, userID, key)
	return scanPreset(row)
}

// PresetsByIDs reads what an assembly names. Visibility is not re-checked here on purpose: these ids
// were put in the assembly by somebody who could see them, and a shared preset that is later moved to
// another group must keep answering the conversations that installed it.
func (r *Repo) PresetsByIDs(ctx context.Context, ids []string) ([]domain.Preset, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(ids))
	marks := make([]string, 0, len(ids))
	for index, id := range ids {
		args = append(args, id)
		marks = append(marks, fmt.Sprintf("$%d", index+1))
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+presetColumns+` FROM presets p WHERE p.id IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("read assembled presets: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Preset, 0, len(ids))
	for rows.Next() {
		item, err := scanPreset(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repo) CreatePreset(ctx context.Context, in Write) (*domain.Preset, error) {
	now := time.Now().UTC().Truncate(time.Second)
	id := platformdb.NewID()
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO presets (id, owner_id, group_id, key, kind, title, body, enabled, version,
			created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 1, $9, $9)`,
		id, in.OwnerID, groupArg(in.GroupID), strings.TrimSpace(in.Key), string(in.Kind),
		in.Title, in.Body, in.Enabled, now)
	if err != nil {
		if strings.Contains(err.Error(), "presets_group_key") ||
			strings.Contains(err.Error(), "presets_person_key") {
			return nil, ErrKeyTaken
		}
		return nil, fmt.Errorf("create preset: %w", err)
	}
	return r.presetByID(ctx, id)
}

func (r *Repo) UpdatePreset(ctx context.Context, id string, in Write,
	expectedVersion int64) (*domain.Preset, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE presets SET
			key        = $2,
			kind       = $3,
			title      = $4,
			body       = $5,
			enabled    = $6,
			version    = version + 1,
			updated_at = $7
		WHERE id = $1 AND version = $8`,
		id, strings.TrimSpace(in.Key), string(in.Kind), in.Title, in.Body, in.Enabled,
		time.Now().UTC().Truncate(time.Second), expectedVersion)
	if err != nil {
		if strings.Contains(err.Error(), "presets_group_key") ||
			strings.Contains(err.Error(), "presets_person_key") {
			return nil, ErrKeyTaken
		}
		return nil, fmt.Errorf("update preset: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		return nil, platformdb.ErrConflict
	}
	return r.presetByID(ctx, id)
}

func (r *Repo) DeletePreset(ctx context.Context, id string, expectedVersion int64) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM presets WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete preset: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return platformdb.ErrConflict
	}
	return nil
}

func (r *Repo) presetByID(ctx context.Context, id string) (*domain.Preset, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+presetColumns+` FROM presets p WHERE p.id = $1`, id)
	return scanPreset(row)
}

// groupArg is null for a personal preset and the id for a group's — the column is what tells the two
// spaces apart, so an empty string must not stand in for one of them.
func groupArg(id string) any {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	return id
}

func scanPreset(row scanner) (*domain.Preset, error) {
	var (
		item domain.Preset
		kind string
	)
	err := row.Scan(&item.ID, &item.OwnerID, &item.GroupID, &item.Key, &kind, &item.Title,
		&item.Body, &item.Enabled, &item.Version, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan preset: %w", err)
	}
	item.Kind = domain.PresetKind(kind)
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

// scanner is one row, read column by column: a query and the scan of its result share a reader.
type scanner interface {
	Scan(dest ...any) error
}
