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

const agentColumns = `id, owner_id, name, description, icon, provider_id, model_id,
	context_window, reasoning_effort, system_prompt, tools, asks, starters, version,
	created_at, updated_at`

// AgentWrite is what a form sends. It carries the whole configuration because an agent has no
// partial state worth saving: a half-updated prompt is a run waiting to behave differently from
// what its author meant.
type AgentWrite struct {
	Name            string
	Description     string
	Icon            string
	ProviderID      string
	ModelID         string
	ContextWindow   int
	ReasoningEffort domain.ReasoningEffort
	SystemPrompt    string
	Tools           []string
	Asks            bool
	Starters        []string
}

// ListAgents is the caller's own agents, newest first. A workbench list is personal for the same
// reason a conversation history is: an agent somebody else wrote is not this person's way of
// working, and nothing here is shared yet.
func (s *Store) ListAgents(ctx context.Context, ownerID string) ([]domain.Agent, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+agentColumns+` FROM agents
		WHERE owner_id = $1
		ORDER BY updated_at DESC, id DESC
		LIMIT 200`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Agent, 0, 16)
	for rows.Next() {
		item, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (s *Store) GetAgent(ctx context.Context, id string) (*domain.Agent, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+agentColumns+` FROM agents WHERE id = $1`, id)
	return scanAgent(row)
}

func (s *Store) CreateAgent(ctx context.Context, ownerID string, in AgentWrite) (*domain.Agent, error) {
	id := newID()
	now := time.Now().UTC().Truncate(time.Second)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO agents (id, owner_id, name, description, icon, provider_id, model_id,
			context_window, reasoning_effort, system_prompt, tools, asks, starters, version,
			created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 1, $14, $14)`,
		id, ownerID, in.Name, in.Description, in.Icon, in.ProviderID, in.ModelID,
		in.ContextWindow, string(in.ReasoningEffort), in.SystemPrompt, toolList(in.Tools),
		in.Asks, textList(in.Starters), now)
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
	result, err := s.db.ExecContext(ctx, `
		UPDATE agents SET
			name             = $1,
			description      = $2,
			icon             = $3,
			provider_id      = $4,
			model_id         = $5,
			context_window   = $6,
			reasoning_effort = $7,
			system_prompt    = $8,
			tools            = $9,
			asks             = $10,
			starters         = $11,
			version          = version + 1,
			updated_at       = $12
		WHERE id = $13 AND version = $14`,
		in.Name, in.Description, in.Icon, in.ProviderID, in.ModelID, in.ContextWindow,
		string(in.ReasoningEffort), in.SystemPrompt, toolList(in.Tools), in.Asks,
		textList(in.Starters), time.Now().UTC(), id, expectedVersion)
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
	var (
		item     domain.Agent
		effort   string
		tools    []byte
		starters []byte
	)
	err := row.Scan(&item.ID, &item.OwnerID, &item.Name, &item.Description, &item.Icon,
		&item.Provider, &item.ModelID, &item.ContextWindow, &effort, &item.SystemPrompt,
		&tools, &item.Asks, &starters, &item.Version, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan agent: %w", err)
	}
	item.ReasoningEffort = domain.ReasoningEffort(effort)
	item.Tools = decodeToolList(tools)
	item.Starters = decodeTextList(starters)
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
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

// textList is a plain list of strings as jsonb, and an empty list when there is none. An array
// column would be the natural shape; jsonb is what the rest of this schema uses for a list of
// values, and one shape is easier to read than two.
func textList(values []string) []byte {
	if len(values) == 0 {
		return []byte("[]")
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return []byte("[]")
	}
	return encoded
}

func decodeTextList(raw []byte) []string {
	values := []string{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &values)
	}
	return values
}
