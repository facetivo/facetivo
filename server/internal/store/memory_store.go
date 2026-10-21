package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

const memoryColumns = `m.id, m.owner_id, m.content, m.source_conversation_id, m.created_at, m.updated_at`

// Memories are matched as text, not by meaning: `query` is a substring, case-insensitive.
// Someone looking for what was said about a supplier types part of the word they remember.
func (s *Store) ListMemories(ctx context.Context, ownerID, query string, limit int) ([]domain.Memory, error) {
	sqlText := `SELECT ` + memoryColumns + ` FROM memories m WHERE m.owner_id = $1`
	args := []any{ownerID}
	if trimmed := strings.TrimSpace(query); trimmed != "" {
		sqlText += ` AND m.content ILIKE '%' || $2 || '%'`
		args = append(args, trimmed)
	}
	args = append(args, limit)
	sqlText += fmt.Sprintf(` ORDER BY m.updated_at DESC LIMIT $%d`, len(args))

	rows, err := s.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("list memories: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Memory, 0, 16)
	for rows.Next() {
		item, err := scanMemory(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (s *Store) GetMemory(ctx context.Context, ownerID, id string) (*domain.Memory, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+memoryColumns+` FROM memories m WHERE m.id = $1 AND m.owner_id = $2`, id, ownerID)
	return scanMemory(row)
}

func (s *Store) CreateMemory(ctx context.Context, ownerID, content, conversationID string) (*domain.Memory, error) {
	id := newID()
	now := time.Now().UTC().Truncate(time.Second)
	var source any
	if conversationID != "" {
		source = conversationID
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO memories (id, owner_id, content, source_conversation_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $5)`, id, ownerID, content, source, now)
	if err != nil {
		return nil, fmt.Errorf("create memory: %w", err)
	}
	return s.GetMemory(ctx, ownerID, id)
}

func (s *Store) UpdateMemory(ctx context.Context, ownerID, id, content string) (*domain.Memory, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE memories SET content = $3, updated_at = now()
		WHERE id = $1 AND owner_id = $2`, id, ownerID, content)
	if err != nil {
		return nil, fmt.Errorf("update memory: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return nil, ErrNotFound
	}
	return s.GetMemory(ctx, ownerID, id)
}

func (s *Store) DeleteMemory(ctx context.Context, ownerID, id string) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM memories WHERE id = $1 AND owner_id = $2`, id, ownerID)
	if err != nil {
		return fmt.Errorf("delete memory: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return nil
}

func scanMemory(row scanner) (*domain.Memory, error) {
	var (
		item   domain.Memory
		source sql.NullString
	)
	err := row.Scan(&item.ID, &item.OwnerID, &item.Content, &source, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan memory: %w", err)
	}
	item.SourceConversationID = source.String
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

// Notes are a conversation's own scratchpad: same match as memory, different lifetime — the
// thread owns them, so deleting the thread deletes them.
func (s *Store) ListNotes(ctx context.Context, conversationID, query string, limit int) ([]domain.Note, error) {
	sqlText := `SELECT n.id, n.conversation_id, n.content, n.created_at, n.updated_at
		FROM conversation_notes n WHERE n.conversation_id = $1`
	args := []any{conversationID}
	if trimmed := strings.TrimSpace(query); trimmed != "" {
		sqlText += ` AND n.content ILIKE '%' || $2 || '%'`
		args = append(args, trimmed)
	}
	args = append(args, limit)
	sqlText += fmt.Sprintf(` ORDER BY n.updated_at DESC LIMIT $%d`, len(args))

	rows, err := s.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("list notes: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Note, 0, 16)
	for rows.Next() {
		var item domain.Note
		if err := rows.Scan(&item.ID, &item.ConversationID, &item.Content,
			&item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan note: %w", err)
		}
		item.CreatedAt = item.CreatedAt.UTC()
		item.UpdatedAt = item.UpdatedAt.UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) CreateNote(ctx context.Context, conversationID, content string) (*domain.Note, error) {
	id := newID()
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO conversation_notes (id, conversation_id, content, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $4)`, id, conversationID, content, now); err != nil {
		return nil, fmt.Errorf("create note: %w", err)
	}
	var item domain.Note
	if err := s.db.QueryRowContext(ctx, `
		SELECT id, conversation_id, content, created_at, updated_at
		FROM conversation_notes WHERE id = $1`, id).Scan(
		&item.ID, &item.ConversationID, &item.Content, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return nil, fmt.Errorf("read note: %w", err)
	}
	return &item, nil
}

func (s *Store) DeleteNote(ctx context.Context, conversationID, id string) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM conversation_notes WHERE id = $1 AND conversation_id = $2`, id, conversationID)
	if err != nil {
		return fmt.Errorf("delete note: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return nil
}
