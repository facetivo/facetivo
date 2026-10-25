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

const agentColumns = `a.id, a.owner_id, a.group_id::text, u.name, a.name, a.description,
	a.system_prompt,
	a.default_locale, a.icon, a.provider_id, a.model_id, a.context_window, a.reasoning_effort,
	a.tools, a.asks, a.starters, a.visibility, a.version, a.created_at, a.updated_at`

// AgentWrite is what a form sends. It carries the whole configuration because an agent has no
// partial state worth saving: a half-updated prompt is a run waiting to behave differently from
// what its author meant.
type AgentWrite struct {
	Name            map[string]string
	Description     map[string]string
	SystemPrompt    string
	DefaultLocale   string
	Icon            string
	ProviderID      string
	ModelID         string
	ContextWindow   int
	ReasoningEffort domain.ReasoningEffort
	Tools           []string
	Asks            bool
	Starters        map[string][]string
	Visibility      domain.AgentVisibility
	// GroupID is the home the agent is created in; nil is personal. Not part of an update — moving
	// an agent between homes is its own decision, and it is not one this form makes.
	GroupID *string
}

// ListAgentsFor is every agent this person may use: their own, the ones a grant names them or a
// group they belong to in, and the ones open to the platform. The access case is the same rule the
// single-agent check uses; the list must not be a second, slightly different answer.
func (s *Store) ListAgentsFor(ctx context.Context, userID string) ([]domain.Agent, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+agentColumns+`, CASE
				WHEN a.owner_id = $1 THEN 'owner'
				WHEN a.visibility = 'platform' THEN 'platform'
				ELSE 'shared'
			END AS access
		FROM agents a
		JOIN users u ON u.id = a.owner_id
		WHERE (a.owner_id = $1 AND a.group_id IS NULL)
		   OR EXISTS (SELECT 1 FROM group_members m
		              WHERE m.group_id = a.group_id AND m.user_id = $1)
		   OR a.visibility = 'platform'
		   OR EXISTS (
		        SELECT 1 FROM agent_grants g
		        WHERE g.agent_id = a.id
		          AND ((g.principal_type = 'user' AND g.principal_id = $1)
		            OR (g.principal_type = 'group' AND g.principal_id IN (
		                  SELECT m.group_id FROM group_members m WHERE m.user_id = $1)))
		   )
		ORDER BY (a.owner_id = $1) DESC, a.updated_at DESC, a.id DESC
		LIMIT 200`, userID)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Agent, 0, 16)
	for rows.Next() {
		item, err := scanAgentWithAccess(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (s *Store) GetAgent(ctx context.Context, id string) (*domain.Agent, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+agentColumns+` FROM agents a JOIN users u ON u.id = a.owner_id WHERE a.id = $1`,
		id)
	return scanAgent(row)
}

func (s *Store) CreateAgent(ctx context.Context, ownerID string, in AgentWrite) (*domain.Agent, error) {
	id := newID()
	now := time.Now().UTC().Truncate(time.Second)
	visibility := in.Visibility
	if !visibility.Valid() {
		visibility = domain.AgentPrivate
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO agents (id, owner_id, group_id, name, name_key, description, system_prompt,
			default_locale, icon, provider_id, model_id, context_window, reasoning_effort,
			tools, asks, starters, visibility, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, 1,
			$18, $18)`,
		id, ownerID, in.GroupID, textMap(in.Name), nameKey(in), textMap(in.Description),
		in.SystemPrompt, in.DefaultLocale, in.Icon, in.ProviderID, in.ModelID,
		in.ContextWindow, string(in.ReasoningEffort), toolList(in.Tools), in.Asks,
		starterSets(in.Starters), string(visibility), now)
	if err != nil {
		switch {
		case isUniqueViolation(err):
			return nil, ErrAgentNameTaken
		case isForeignKeyViolation(err):
			return nil, fmt.Errorf("unknown provider: %w", ErrNotFound)
		}
		return nil, fmt.Errorf("create agent: %w", err)
	}
	return s.GetAgent(ctx, id)
}

func (s *Store) UpdateAgent(ctx context.Context, id string, in AgentWrite,
	expectedVersion int64) (*domain.Agent, error) {
	visibility := in.Visibility
	if !visibility.Valid() {
		visibility = domain.AgentPrivate
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE agents SET
			name             = $1,
			name_key         = $2,
			description      = $3,
			system_prompt    = $4,
			default_locale   = $5,
			icon             = $6,
			provider_id      = $7,
			model_id         = $8,
			context_window   = $9,
			reasoning_effort = $10,
			tools            = $11,
			asks             = $12,
			starters         = $13,
			visibility       = $14,
			version          = version + 1,
			updated_at       = $15
		WHERE id = $16 AND version = $17`,
		textMap(in.Name), nameKey(in), textMap(in.Description), in.SystemPrompt,
		in.DefaultLocale, in.Icon, in.ProviderID, in.ModelID, in.ContextWindow,
		string(in.ReasoningEffort), toolList(in.Tools), in.Asks, starterSets(in.Starters),
		string(visibility), time.Now().UTC(), id, expectedVersion)
	if err != nil {
		switch {
		case isUniqueViolation(err):
			return nil, ErrAgentNameTaken
		case isForeignKeyViolation(err):
			return nil, fmt.Errorf("unknown provider: %w", ErrNotFound)
		}
		return nil, fmt.Errorf("update agent: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		if _, err := s.GetAgent(ctx, id); err != nil {
			return nil, err
		}
		return nil, ErrConflict
	}
	return s.GetAgent(ctx, id)
}

func (s *Store) DeleteAgent(ctx context.Context, id string, expectedVersion int64) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM agents WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete agent: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := s.GetAgent(ctx, id); err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

func scanAgent(row scanner) (*domain.Agent, error) {
	return scanAgentRow(row, false)
}

func scanAgentWithAccess(row scanner) (*domain.Agent, error) {
	return scanAgentRow(row, true)
}

func scanAgentRow(row scanner, withAccess bool) (*domain.Agent, error) {
	var (
		item        domain.Agent
		effort      string
		visibility  string
		access      string
		name        []byte
		description []byte
		tools       []byte
		starters    []byte
	)
	dest := []any{&item.ID, &item.OwnerID, &item.GroupID, &item.OwnerName, &name, &description,
		&item.SystemPrompt, &item.DefaultLocale, &item.Icon, &item.Provider, &item.ModelID,
		&item.ContextWindow, &effort, &tools, &item.Asks, &starters, &visibility,
		&item.Version, &item.CreatedAt, &item.UpdatedAt}
	if withAccess {
		dest = append(dest, &access)
	}
	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan agent: %w", err)
	}
	item.ReasoningEffort = domain.ReasoningEffort(effort)
	item.Visibility = domain.AgentVisibility(visibility)
	item.Access = domain.AgentAccess(access)
	item.Name = decodeTextMap(name)
	item.Description = decodeTextMap(description)
	item.Tools = decodeToolList(tools)
	item.Starters = decodeStarterSets(starters)
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

// nameKey is the unique part of the name: the value in the agent's default language. The other
// languages are reading copies and do not get a second unique name.
func nameKey(in AgentWrite) string {
	return strings.TrimSpace(in.Name[in.DefaultLocale])
}

// toolList is an allowlist as the jsonb the schema stores. Nil is JSON null — "every tool" — and an
// empty list is an empty array — "no tools". They are different answers, so they are different
// values; collapsing them would make a page unable to say which one it is showing.
func toolList(values []string) []byte {
	if values == nil {
		return []byte("null")
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return []byte("null")
	}
	return encoded
}

func decodeToolList(raw []byte) []string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	values := []string{}
	_ = json.Unmarshal(raw, &values)
	return values
}

// textMap is a language map as jsonb. Every authored string uses it; the empty map is "nothing
// written in any language", and the default locale supplies the fallback at read time.
func textMap(values map[string]string) []byte {
	if len(values) == 0 {
		return []byte("{}")
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return []byte("{}")
	}
	return encoded
}

func decodeTextMap(raw []byte) map[string]string {
	values := map[string]string{}
	if len(raw) == 0 {
		return values
	}
	_ = json.Unmarshal(raw, &values)
	return values
}

// starterSets is a language map without a "*" bucket: the agent's default locale is the fallback.
func starterSets(values map[string][]string) []byte {
	if len(values) == 0 {
		return []byte("{}")
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return []byte("{}")
	}
	return encoded
}

func decodeStarterSets(raw []byte) map[string][]string {
	sets := map[string][]string{}
	if len(raw) == 0 {
		return sets
	}
	var object map[string][]string
	if err := json.Unmarshal(raw, &object); err == nil && object != nil {
		for locale, items := range object {
			if len(items) > 0 {
				sets[locale] = items
			}
		}
	}
	return sets
}
