package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// RecordToolCall stores one call the model asked for. The row is written before the tool
// runs: a call that never returns is still something that happened.
func (s *Store) RecordToolCall(ctx context.Context, conversationID, messageID string,
	step int, name, arguments string) (*domain.ToolCall, error) {
	call := domain.ToolCall{ID: newID(), Name: name, Arguments: arguments}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO tool_calls (id, conversation_id, message_id, step, name, arguments, status)
		VALUES ($1, $2, $3, $4, $5, $6, 'pending')`,
		call.ID, conversationID, messageID, step, name, arguments)
	if err != nil {
		return nil, fmt.Errorf("record tool call: %w", err)
	}
	return &call, nil
}

// ToolCallsByMessage is every call a conversation made, grouped by the reply that asked for
// it. The next step needs them back on the assistant turn: a tool result that answers a call
// nobody appears to have made is a transcript an endpoint refuses, and an assistant turn with
// no text and no calls is refused as an empty turn.
func (s *Store) ToolCallsByMessage(ctx context.Context, conversationID string) (map[string][]domain.ToolCall, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT message_id, id, name, arguments FROM tool_calls
		WHERE conversation_id = $1
		ORDER BY step, created_at, id`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("read tool calls: %w", err)
	}
	defer rows.Close()

	out := map[string][]domain.ToolCall{}
	for rows.Next() {
		var messageID string
		var call domain.ToolCall
		if err := rows.Scan(&messageID, &call.ID, &call.Name, &call.Arguments); err != nil {
			return nil, fmt.Errorf("scan tool call: %w", err)
		}
		out[messageID] = append(out[messageID], call)
	}
	return out, rows.Err()
}

// FinishToolCall records the outcome. An empty result with a status of awaiting_input
// means the call is parked until somebody answers.
func (s *Store) FinishToolCall(ctx context.Context, id, result string,
	status domain.ToolStatus, errorCode string) error {
	var finished any
	if status != domain.ToolAwaiting {
		finished = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE tool_calls SET result = $2, status = $3, error_code = $4, finished_at = $5
		WHERE id = $1`,
		id, result, string(status), errorCode, finished)
	if err != nil {
		return fmt.Errorf("finish tool call: %w", err)
	}
	return nil
}

// PendingQuestion returns the call a conversation is waiting on, if any. At most one turn
// can be parked, so the caller does not need to disambiguate.
func (s *Store) PendingQuestion(ctx context.Context, conversationID string) (*domain.ToolCall, error) {
	var call domain.ToolCall
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, arguments FROM tool_calls
		WHERE conversation_id = $1 AND status = 'awaiting_input'
		ORDER BY created_at DESC LIMIT 1`, conversationID).
		Scan(&call.ID, &call.Name, &call.Arguments)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read pending question: %w", err)
	}
	return &call, nil
}

// AppendToolMessage stores what a tool answered, so the next step reads it through the
// same ordered transcript as everything else.
func (s *Store) AppendToolMessage(ctx context.Context, in domain.Message) (*domain.Message, error) {
	if in.ID == "" {
		in.ID = newID()
	}
	in.Status = domain.MessageComplete
	in.Version = 1
	in.CreatedAt = time.Now().UTC()

	var next int64
	if err := s.db.QueryRowContext(ctx, `
		UPDATE conversations SET next_message_seq = next_message_seq + 1
		WHERE id = $1 RETURNING next_message_seq`, in.ConversationID).Scan(&next); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("allocate tool seq: %w", err)
	}
	in.Seq = next

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, seq, content, status, tool_call_id,
			model_id, reasoning_effort, context_window, version, created_at)
		VALUES ($1, $2, 'tool', $3, $4, $5, $6, '', '', 0, 1, $7)`,
		in.ID, in.ConversationID, in.Seq, in.Content, string(in.Status), in.ToolCallID, in.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("append tool message: %w", err)
	}
	return &in, nil
}
