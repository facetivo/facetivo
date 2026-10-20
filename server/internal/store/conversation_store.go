package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

const conversationColumns = `c.id, c.title, c.provider_id, c.model_id, c.context_window,
	c.reasoning_effort, c.system_prompt, c.created_by, c.version, c.created_at, c.updated_at`

type ConversationWrite struct {
	Title           string
	ProviderID      string
	ModelID         string
	ContextWindow   int
	ReasoningEffort domain.ReasoningEffort
	SystemPrompt    string
}

// ListConversations returns only the caller's threads: a workbench history is
// personal, not a shared workspace.
func (s *Store) ListConversations(ctx context.Context, userID string) ([]domain.Conversation, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+conversationColumns+` FROM conversations c
		 WHERE c.created_by = $1 ORDER BY c.updated_at DESC LIMIT 200`, userID)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Conversation, 0, 16)
	for rows.Next() {
		item, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (s *Store) GetConversation(ctx context.Context, id string) (*domain.Conversation, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+conversationColumns+` FROM conversations c WHERE c.id = $1`, id)
	return scanConversation(row)
}

func (s *Store) CreateConversation(ctx context.Context, userID string, in ConversationWrite) (*domain.Conversation, error) {
	id := newID()
	now := time.Now().UTC().Truncate(time.Second)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO conversations (id, title, provider_id, model_id, context_window,
			reasoning_effort, system_prompt, created_by, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 1, $9, $9)`,
		id, in.Title, in.ProviderID, in.ModelID, in.ContextWindow,
		string(in.ReasoningEffort), in.SystemPrompt, userID, now)
	if err != nil {
		if isForeignKeyViolation(err) {
			return nil, fmt.Errorf("unknown provider: %w", ErrNotFound)
		}
		return nil, fmt.Errorf("create conversation: %w", err)
	}
	return s.GetConversation(ctx, id)
}

func (s *Store) UpdateConversation(ctx context.Context, id string, in ConversationWrite, expectedVersion int64) (*domain.Conversation, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE conversations SET
			title            = $1,
			provider_id      = $2,
			model_id         = $3,
			context_window   = $4,
			reasoning_effort = $5,
			system_prompt    = $6,
			version          = version + 1,
			updated_at       = $7
		WHERE id = $8 AND version = $9`,
		in.Title, in.ProviderID, in.ModelID, in.ContextWindow,
		string(in.ReasoningEffort), in.SystemPrompt, time.Now().UTC(), id, expectedVersion)
	if err != nil {
		return nil, fmt.Errorf("update conversation: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		if _, err := s.GetConversation(ctx, id); err != nil {
			return nil, err
		}
		return nil, ErrConflict
	}
	return s.GetConversation(ctx, id)
}

func (s *Store) DeleteConversation(ctx context.Context, id string, expectedVersion int64) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM conversations WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete conversation: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := s.GetConversation(ctx, id); err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

// TouchConversation bumps updated_at so a thread with new turns floats to the top
// of the list without pretending the configuration changed.
func (s *Store) TouchConversation(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE conversations SET updated_at = now() WHERE id = $1`, id)
	return err
}

func (s *Store) Messages(ctx context.Context, conversationID string) ([]domain.Message, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, conversation_id, role, content, model_id, reasoning_effort,
			context_window, created_at
		FROM messages WHERE conversation_id = $1 ORDER BY created_at, id`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Message, 0, 32)
	for rows.Next() {
		var item domain.Message
		var role string
		if err := rows.Scan(&item.ID, &item.ConversationID, &role, &item.Content,
			&item.ModelID, &item.ReasoningEffort, &item.ContextWindow, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		item.Role = domain.MessageRole(role)
		item.CreatedAt = item.CreatedAt.UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) AppendMessage(ctx context.Context, in domain.Message) (*domain.Message, error) {
	if in.ID == "" {
		in.ID = newID()
	}
	if in.CreatedAt.IsZero() {
		in.CreatedAt = time.Now().UTC().Truncate(time.Second)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, content, model_id,
			reasoning_effort, context_window, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		in.ID, in.ConversationID, string(in.Role), in.Content, in.ModelID,
		string(in.ReasoningEffort), in.ContextWindow, in.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("append message: %w", err)
	}
	return &in, nil
}

func scanConversation(row scanner) (*domain.Conversation, error) {
	var (
		item     domain.Conversation
		effort   string
		provider sql.NullString
		created  sql.NullString
	)
	err := row.Scan(&item.ID, &item.Title, &provider, &item.ModelID, &item.ContextWindow,
		&effort, &item.SystemPrompt, &created, &item.Version, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan conversation: %w", err)
	}
	item.Provider = provider.String
	item.CreatedBy = created.String
	item.ReasoningEffort = domain.ReasoningEffort(effort)
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}
