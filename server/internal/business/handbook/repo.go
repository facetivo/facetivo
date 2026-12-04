package handbook

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type Repo struct{ db platformdb.Conn }

func NewRepo(db *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(db)} }

type settingTable struct{ name, key string }

var groupTable = settingTable{"group_handbook_defaults", "group_id"}
var agentTable = settingTable{"agent_handbook_overrides", "agent_id"}

func (r *Repo) read(ctx context.Context, table settingTable, id string, input any) (int64, error) {
	if id == "" {
		return 0, nil
	}
	var raw []byte
	var version int64
	err := r.db.QueryRowContext(ctx, `SELECT configuration, version FROM `+table.name+` WHERE `+table.key+` = $1`, id).Scan(&raw, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return version, json.Unmarshal(raw, input)
}

func (r *Repo) write(ctx context.Context, table settingTable, id string, value any, expected int64) (int64, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return 0, err
	}
	var version int64
	if expected == 0 {
		err = r.db.QueryRowContext(ctx, `INSERT INTO `+table.name+` (`+table.key+`, configuration) VALUES ($1, $2)
			ON CONFLICT (`+table.key+`) DO NOTHING RETURNING version`, id, raw).Scan(&version)
	} else {
		err = r.db.QueryRowContext(ctx, `UPDATE `+table.name+` SET configuration = $2, version = version + 1
			WHERE `+table.key+` = $1 AND version = $3 RETURNING version`, id, raw, expected).Scan(&version)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, httpx.ErrConflict
	}
	return version, err
}

type entryKind string

const (
	playbookEntry  entryKind = "playbook"
	guidelineEntry entryKind = "guideline"
	briefEntry     entryKind = "brief"
)

type entryRef struct {
	id   string
	kind entryKind
}

type entryInfo struct {
	title   string
	version int64
}

const entryScope = `((group_id IS NULL AND $1 = '' AND owner_id = $2) OR group_id = NULLIF($1, '')::uuid)`

// available checks only selected IDs. Scope is authorized by the service before calling it.
func (r *Repo) available(ctx context.Context, home, actorID string, entries []entryRef) (map[entryRef]entryInfo, error) {
	result := make(map[entryRef]entryInfo, len(entries))
	if len(entries) == 0 {
		return result, nil
	}
	var presetIDs, briefIDs []string
	for _, entry := range entries {
		if entry.kind == briefEntry {
			briefIDs = append(briefIDs, entry.id)
		} else {
			presetIDs = append(presetIDs, entry.id)
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id::text, kind, title, version FROM presets
		WHERE `+entryScope+` AND enabled AND id = ANY($3::uuid[])
		UNION ALL SELECT id::text, 'brief', title, version FROM workspace_briefs
		WHERE `+entryScope+` AND published AND id = ANY($4::uuid[])`,
		home, actorID, platformdb.UUIDArray(presetIDs), platformdb.UUIDArray(briefIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var entry entryRef
		var info entryInfo
		if err := rows.Scan(&entry.id, &entry.kind, &info.title, &info.version); err != nil {
			return nil, err
		}
		result[entry] = info
	}
	return result, rows.Err()
}

func (r *Repo) briefMetadata(ctx context.Context, home, actorID string, ids []string) ([]domain.Brief, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id::text, title, version, source, applicability,
		COALESCE(to_char(effective_from, 'YYYY-MM-DD'), ''), COALESCE(to_char(effective_until, 'YYYY-MM-DD'), '')
		FROM workspace_briefs WHERE `+entryScope+` AND published AND id = ANY($3::uuid[])
		ORDER BY array_position($3::uuid[], id)`, home, actorID, platformdb.UUIDArray(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.Brief
	for rows.Next() {
		brief := domain.Brief{GroupID: home, Published: true}
		if err := rows.Scan(&brief.ID, &brief.Title, &brief.Version, &brief.Source, &brief.Applicability,
			&brief.EffectiveFrom, &brief.EffectiveUntil); err != nil {
			return nil, err
		}
		result = append(result, brief)
	}
	return result, rows.Err()
}
