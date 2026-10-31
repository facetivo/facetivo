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

// ErrPresetKeyTaken is a key already used in the same space, personal or group.
var ErrPresetKeyTaken = errors.New("preset key already in use")

// PresetWrite is one preset as it is created or replaced. Which space it lives in is the caller's
// decision — by the time a write reaches here, the actor has been shown to belong there.
type PresetWrite struct {
	OwnerID string
	GroupID string
	Key     string
	Kind    domain.PresetKind
	Title   string
	Body    string
	Enabled bool
}

const presetColumns = `p.id, p.owner_id, coalesce(p.group_id::text, ''), p.key, p.kind, p.title,
	p.body, p.enabled, p.version, p.created_at, p.updated_at`

// ListPresets is every preset the reader may install: their own, and the ones owned by a group they
// are in. A group preset is a team's own writing, not a second kind of thing.
func (s *Store) ListPresets(ctx context.Context, userID string) ([]domain.Preset, error) {
	rows, err := s.db.QueryContext(ctx, `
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
func (s *Store) GetPreset(ctx context.Context, id, userID string) (*domain.Preset, error) {
	row := s.db.QueryRowContext(ctx, `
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
func (s *Store) PresetByKey(ctx context.Context, userID, key string) (*domain.Preset, error) {
	row := s.db.QueryRowContext(ctx, `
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
func (s *Store) PresetsByIDs(ctx context.Context, ids []string) ([]domain.Preset, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(ids))
	marks := make([]string, 0, len(ids))
	for index, id := range ids {
		args = append(args, id)
		marks = append(marks, fmt.Sprintf("$%d", index+1))
	}
	rows, err := s.db.QueryContext(ctx,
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

func (s *Store) CreatePreset(ctx context.Context, in PresetWrite) (*domain.Preset, error) {
	now := time.Now().UTC().Truncate(time.Second)
	id := newID()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO presets (id, owner_id, group_id, key, kind, title, body, enabled, version,
			created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 1, $9, $9)`,
		id, in.OwnerID, groupArg(in.GroupID), strings.TrimSpace(in.Key), string(in.Kind),
		in.Title, in.Body, in.Enabled, now)
	if err != nil {
		if strings.Contains(err.Error(), "presets_group_key") ||
			strings.Contains(err.Error(), "presets_person_key") {
			return nil, ErrPresetKeyTaken
		}
		return nil, fmt.Errorf("create preset: %w", err)
	}
	return s.presetByID(ctx, id)
}

func (s *Store) UpdatePreset(ctx context.Context, id string, in PresetWrite,
	expectedVersion int64) (*domain.Preset, error) {
	result, err := s.db.ExecContext(ctx, `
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
			return nil, ErrPresetKeyTaken
		}
		return nil, fmt.Errorf("update preset: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		return nil, ErrConflict
	}
	return s.presetByID(ctx, id)
}

func (s *Store) DeletePreset(ctx context.Context, id string, expectedVersion int64) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM presets WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete preset: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrConflict
	}
	return nil
}

func (s *Store) presetByID(ctx context.Context, id string) (*domain.Preset, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+presetColumns+` FROM presets p WHERE p.id = $1`, id)
	return scanPreset(row)
}

// ConversationAssembly is what a conversation has installed. Null reads as nothing installed, which
// is what every conversation written before this existed is.
func (s *Store) ConversationAssembly(ctx context.Context, conversationID string) (domain.Assembly, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT assembly FROM conversations WHERE id = $1`, conversationID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Assembly{}, ErrNotFound
	}
	if err != nil {
		return domain.Assembly{}, fmt.Errorf("read assembly: %w", err)
	}
	return decodeAssembly(raw), nil
}

func (s *Store) SetConversationAssembly(ctx context.Context, conversationID string,
	assembly domain.Assembly) error {
	payload, err := json.Marshal(assembly)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE conversations SET assembly = $2, updated_at = now() WHERE id = $1`,
		conversationID, payload); err != nil {
  if isSerializationFailure(err) { return ErrConflict }
		return fmt.Errorf("write assembly: %w", err)
	}
	return nil
}

// groupArg is null for a personal preset and the id for a group's — the column is what tells the two
// spaces apart, so an empty string must not stand in for one of them.
func groupArg(id string) any {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	return id
}

func decodeAssembly(raw []byte) domain.Assembly {
	var assembly domain.Assembly
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "{}" {
		return assembly
	}
	if err := json.Unmarshal(raw, &assembly); err != nil {
		return domain.Assembly{}
	}
	return assembly
}

func scanPreset(row scanner) (*domain.Preset, error) {
	var (
		item domain.Preset
		kind string
	)
	err := row.Scan(&item.ID, &item.OwnerID, &item.GroupID, &item.Key, &kind, &item.Title,
		&item.Body, &item.Enabled, &item.Version, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan preset: %w", err)
	}
	item.Kind = domain.PresetKind(kind)
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}
