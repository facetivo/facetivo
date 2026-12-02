package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// MessageHistory is the conversation as one request carries it: the newest summary, then
// everything after the messages that summary stands in for.
//
// The summary is placed by hand rather than by its own seq, because a compaction can happen
// between two steps of a turn and therefore be written after rows that belong *after* it. Its
// position in a request is "first", and that is a fact about what it is, not about when the row
// was created.
func (r *Repo) MessageHistory(ctx context.Context, conversationID string) ([]domain.Message, error) {
	items, err := r.Messages(ctx, conversationID)
	if err != nil {
		return nil, err
	}

	newest := -1
	for index, item := range items {
		if item.ReplacesThrough > 0 {
			newest = index
		}
	}
	if newest < 0 {
		return items, nil
	}

	summary := items[newest]
	kept := make([]domain.Message, 0, len(items))
	kept = append(kept, summary)
	for _, item := range items {
		// An older summary is subsumed by the newest one; the rows it replaced are behind the
		// newest cut, so they are skipped by the seq test below.
		if item.ReplacesThrough > 0 || item.Seq <= int64(summary.ReplacesThrough) {
			continue
		}
		kept = append(kept, item)
	}
	return kept, nil
}

// Summarise writes a summary where the messages it stands in for end. It is a person's
// message rather than the model's — an assistant message would read as something the model
// said itself — and it carries the seq it replaces, which is what makes the request begin
// there next turn.
func (r *Repo) Summarise(ctx context.Context, conversationID string, through int64,
	content, provider, modelID string, usage domain.Usage) (*domain.Message, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin summary: %w", err)
	}
	defer tx.Rollback()

	// `next_message_seq` holds the last seq handed out, not the next free one: a turn takes
	// it and adds two. A summary therefore takes the one after it, which is why this adds
	// rather than reuses.
	var seq int64
	err = tx.QueryRowContext(ctx, `
		UPDATE conversations SET next_message_seq = next_message_seq + 1
		WHERE id = $1 RETURNING next_message_seq`, conversationID).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("allocate summary seq: %w", err)
	}

	item := domain.Message{
		ID:              platformdb.NewID(),
		ConversationID:  conversationID,
		Role:            domain.RoleUser,
		Seq:             seq,
		Content:         content,
		Status:          domain.MessageComplete,
		Provider:        provider,
		ModelID:         modelID,
		ReplacesThrough: int(through),
		Usage:           usage,
		Version:         1,
		CreatedAt:       time.Now().UTC(),
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, seq, content, status, provider, model_id,
			reasoning_effort, context_window, prompt_tokens, completion_tokens, cached_tokens,
			cache_write_tokens, version, replaces_through, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, '', 0, $9, $10, $11, $12, 1, $13, $14)`,
		item.ID, item.ConversationID, string(item.Role), item.Seq, item.Content, string(item.Status),
		item.Provider, item.ModelID, item.Usage.PromptTokens, item.Usage.CompletionTokens,
		item.Usage.CachedTokens, item.Usage.CacheWriteTokens, item.ReplacesThrough,
		item.CreatedAt); err != nil {
		return nil, fmt.Errorf("write summary: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit summary: %w", err)
	}
	return &item, nil
}

// PromptCalibration reads the last measured request.
func (r *Repo) PromptCalibration(ctx context.Context, conversationID string) (Calibration, error) {
	var out Calibration
	err := r.db.QueryRowContext(ctx, `
		SELECT m.prompt_tokens,
		       COALESCE((SELECT SUM(length(content)) FROM messages
		                  WHERE conversation_id = m.conversation_id AND seq < m.seq), 0),
		       m.seq
		FROM messages m
		WHERE m.conversation_id = $1 AND m.role = 'assistant' AND m.prompt_tokens > 0
		ORDER BY m.seq DESC LIMIT 1`, conversationID).Scan(&out.Tokens, &out.Chars, &out.Seq)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Calibration{}, nil
	case err != nil:
		return Calibration{}, fmt.Errorf("read prompt calibration: %w", err)
	}
	return out, nil
}
