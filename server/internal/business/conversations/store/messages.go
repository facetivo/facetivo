package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

const messageColumns = `id, conversation_id, role, seq, tool_call_id, content,
	reasoning_signature, status, error_code, provider, model_id, reasoning_effort, context_window,
	prompt_tokens, completion_tokens, cached_tokens, cache_write_tokens, version,
	replaces_through, created_at, COALESCE(turn_id::text,''), step_index, briefs`

func (r *Repo) Messages(ctx context.Context, conversationID string) ([]domain.Message, error) {
	// A `streaming` row is a reply still being written; its text is in message_chunks
	// and its writer is the only reader that wants it. Everyone else sees the turn
	// once it is compacted.
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+messageColumns+`
		FROM messages WHERE conversation_id = $1 AND status <> 'streaming'
		ORDER BY seq`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Message, 0, 32)
	for rows.Next() {
		item, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repo) GetMessage(ctx context.Context, id string) (*domain.Message, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id = $1`, id)
	return scanMessage(row)
}

// BriefEvidence reads the body of a referenced Brief only for the model request using it.
func (r *Repo) BriefEvidence(ctx context.Context, messageID string) ([]domain.BriefEvidence, error) {
	var raw []byte
	if err := r.db.QueryRowContext(ctx, `SELECT brief_evidence FROM messages WHERE id=$1`, messageID).Scan(&raw); err != nil {
		return nil, err
	}
	var evidence []domain.BriefEvidence
	if err := json.Unmarshal(raw, &evidence); err != nil {
		return nil, fmt.Errorf("read brief evidence: %w", err)
	}
	return evidence, nil
}

// MessageConversation is which thread a message belongs to — the only thing a rating needs
// before it can ask whether this person is allowed to give one.
func (r *Repo) MessageConversation(ctx context.Context, messageID string) (string, error) {
	var conversationID string
	err := r.db.QueryRowContext(ctx,
		`SELECT conversation_id FROM messages WHERE id = $1`, messageID).Scan(&conversationID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", platformdb.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read message conversation: %w", err)
	}
	return conversationID, nil
}

// SetFeedback records a rating, or withdraws it when rating is 0. Withdrawing deletes the
// row rather than storing a third state: "no opinion" is the absence of one.
func (r *Repo) SetFeedback(ctx context.Context, messageID, userID string, rating int) error {
	if rating == 0 {
		_, err := r.db.ExecContext(ctx,
			`DELETE FROM message_feedback WHERE message_id = $1 AND user_id = $2`, messageID, userID)
		if err != nil {
			return fmt.Errorf("withdraw feedback: %w", err)
		}
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO message_feedback (message_id, user_id, rating)
		VALUES ($1, $2, $3)
		ON CONFLICT (message_id, user_id) DO UPDATE SET rating = EXCLUDED.rating`,
		messageID, userID, rating)
	if err != nil {
		return fmt.Errorf("record feedback: %w", err)
	}
	return nil
}

// BeginTurn opens one exchange in a single transaction: it hands out the next two
// offsets, stores what the user said, and reserves the assistant row the reply will
// be written into. The reservation is what gives the stream a stable message id from
// its first byte, and what makes an interrupted turn visible to the sweeper.
func (r *Repo) BeginTurn(ctx context.Context, user domain.Message) (*domain.Message, *domain.Message, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("begin turn: %w", err)
	}
	defer tx.Rollback()

	var next int64
	var provider string
	err = tx.QueryRowContext(ctx, `
		UPDATE conversations
		SET next_message_seq = next_message_seq + 1, updated_at = now()
		WHERE id = $1
		RETURNING next_message_seq,
		          COALESCE((SELECT name FROM providers WHERE id = conversations.provider_id), '')`,
		user.ConversationID).Scan(&next, &provider)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("allocate message seq: %w", err)
	}

	now := time.Now().UTC()
	user.ID = platformdb.NewID()
	user.Seq = next
	user.Status = domain.MessageComplete
	user.Provider = provider
	user.Version = 1
	user.CreatedAt = now

	for _, item := range []*domain.Message{&user} {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO messages (id, conversation_id, role, seq, content, status, provider,
				model_id, reasoning_effort, context_window, version, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			item.ID, item.ConversationID, string(item.Role), item.Seq, item.Content,
			string(item.Status), item.Provider, item.ModelID, string(item.ReasoningEffort),
			item.ContextWindow, item.Version, item.CreatedAt); err != nil {
			return nil, nil, fmt.Errorf("store turn: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit turn: %w", err)
	}
	return &user, nil, nil
}

// AppendPart stores one flush of a reply. The primary key (message_id, ordinal) is the
// concurrency guard: a second writer numbering from the same offset collides instead of
// interleaving its text into somebody else's reply.
func (r *Repo) AppendChunk(ctx context.Context, messageID string, seq int, content string) error {
	tx, err := r.beginMessageWrite(ctx, messageID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO message_chunks (message_id, seq, content) VALUES ($1, $2, $3)`,
		messageID, seq, content)
	if platformdb.IsUniqueViolation(err) {
		return fmt.Errorf("%w: chunk %d of message %s is already written", platformdb.ErrConflict, seq, messageID)
	}
	if err != nil {
		return fmt.Errorf("append chunk: %w", err)
	}
	return tx.Commit()
}

// Chunks joins what a reply has received so far, in order. Only the sweeper needs it:
// a writer compacts from the text it already holds.
func (r *Repo) Chunks(ctx context.Context, messageID string) (string, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT content FROM message_chunks WHERE message_id = $1 ORDER BY seq`, messageID)
	if err != nil {
		return "", fmt.Errorf("read chunks: %w", err)
	}
	defer rows.Close()

	var text strings.Builder
	for rows.Next() {
		var part string
		if err := rows.Scan(&part); err != nil {
			return "", fmt.Errorf("scan chunk: %w", err)
		}
		text.WriteString(part)
	}
	return text.String(), rows.Err()
}

// Compact is what a finished reply turns into: what it said, what it thought on the way,
// what it cost, and how the turn ended.
type Compact struct {
	PromptEstimate int
	ProviderID     string
	Content        string
	Usage          domain.Usage
	ErrorCode      string
	Status         domain.MessageStatus
}

// CompactMessage writes the finished text into the row and drops the chunks. The
// version check is what makes the compaction safe to race: a writer that lost the
// reply to another writer, or a sweeper that woke up while the stream was still
// alive, gets platformdb.ErrConflict and leaves the row alone.
func (r *Repo) CompactMessage(ctx context.Context, id string, in Compact,
	expectedVersion int64) (*domain.Message, error) {
	tx, err := r.beginMessageWrite(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("begin compaction: %w", err)
	}
	defer tx.Rollback()

	item, err := scanMessage(tx.QueryRowContext(ctx, `
		UPDATE messages
		SET content = $2, status = $3, error_code = $4,
			prompt_tokens = $5, completion_tokens = $6, cached_tokens = $7,
			cache_write_tokens = $8, version = version + 1, prompt_estimate=NULLIF($10::integer,0),
			prompt_provider_id=NULLIF($11,'')::uuid
		WHERE id = $1 AND version = $9 AND status = 'streaming'
		RETURNING `+messageColumns,
		id, in.Content, string(in.Status), in.ErrorCode,
		in.Usage.PromptTokens, in.Usage.CompletionTokens, in.Usage.CachedTokens,
		in.Usage.CacheWriteTokens, expectedVersion, in.PromptEstimate, in.ProviderID))
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, platformdb.ErrConflict
	}
	if err != nil {
		return nil, fmt.Errorf("compact message: %w", err)
	}
	if err := recordMessageUsage(ctx, tx, item); err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM message_chunks WHERE message_id = $1`, id); err != nil {
		return nil, fmt.Errorf("drop chunks: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit compaction: %w", err)
	}
	return item, nil
}

// ReserveReply opens a reply row for one step of a run that is already in progress. Later
// steps of the same turn reserve their own row, so each step's text keeps its own place in
// the transcript instead of being appended to the first one.
//
// The model is read off the conversation in the same statement: every step records what
// actually answered, so switching models mid-thread leaves each reply attributable to the
// one that wrote it.
func (r *Repo) OpenSegment(ctx context.Context, conversationID string, role domain.MessageRole) (*domain.Message, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	reply := domain.Message{
		ID:             platformdb.NewID(),
		ConversationID: conversationID,
		Role:           role,
		Status:         domain.MessageStreaming,
		Version:        1,
		CreatedAt:      time.Now().UTC(),
	}

	var effort string
	err = tx.QueryRowContext(ctx, `
		UPDATE conversations SET next_message_seq = next_message_seq + 1
		WHERE id = $1
		RETURNING next_message_seq, model_id, reasoning_effort, context_window,
		          COALESCE((SELECT name FROM providers WHERE id = conversations.provider_id), '')`,
		conversationID).Scan(&reply.Seq, &reply.ModelID, &effort, &reply.ContextWindow,
		&reply.Provider)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("allocate reply seq: %w", err)
	}
	reply.ReasoningEffort = domain.ReasoningEffort(effort)

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, seq, content, status, provider,
			model_id, reasoning_effort, context_window, version, created_at)
		VALUES ($1, $2, $3, $4, '', 'streaming', $5, $6, $7, $8, 1, $9)`,
		reply.ID, reply.ConversationID, string(reply.Role), reply.Seq, reply.Provider, reply.ModelID, effort,
		reply.ContextWindow, reply.CreatedAt); err != nil {
		return nil, fmt.Errorf("reserve reply: %w", err)
	}
	stored, err := scanMessage(tx.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id=$1`, reply.ID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return stored, nil
}

// PlaceReasoning inserts what the model worked out as a message of its own, immediately before
// the reply it led to. The reply was reserved first, so it gives up its seq to the reasoning and
// moves one along: the transcript reads the way the model produced it, and a reader can fold the
// reasoning away without it being part of the sentence.
func (r *Repo) PlaceReasoning(ctx context.Context, reply *domain.Message, reasoning, signature string) (string, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return "", fmt.Errorf("begin reasoning: %w", err)
	}
	defer tx.Rollback()
	// The reply moves to a seq nobody has used yet and the reasoning takes the one it gave up. The
	// conversation's counter moves with them: leaving it behind would hand the next message a seq
	// that is now taken.
	var moved int64
	if err := tx.QueryRowContext(ctx, `
		UPDATE conversations SET next_message_seq = next_message_seq + 1
		WHERE id = $1 RETURNING next_message_seq`, reply.ConversationID).Scan(&moved); err != nil {
		return "", fmt.Errorf("allocate room for reasoning: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE messages SET seq = $2 WHERE id = $1`, reply.ID, moved); err != nil {
		return "", fmt.Errorf("make room for reasoning: %w", err)
	}
	reasoningID := platformdb.NewID()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO messages (id, conversation_id, role, seq, content, status, tool_call_id,
			reasoning_signature, provider, model_id, reasoning_effort, context_window, version, created_at)
		VALUES ($1, $2, 'reasoning', $3, $4, 'complete', '', $5, '', '', '', 0, 1, now())`,
		reasoningID, reply.ConversationID, reply.Seq, reasoning, signature); err != nil {
		return "", fmt.Errorf("insert reasoning: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit reasoning: %w", err)
	}
	reply.Seq = moved
	return reasoningID, nil
}

// RequestCancel marks whatever is being written in a conversation for stopping. It is
// conversation-scoped because the browser has no id for a reply that has not started
// yet; a finished turn is a no-op, not an error.
func (r *Repo) RequestCancel(ctx context.Context, conversationID string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE messages SET cancel_requested_at = now()
		WHERE conversation_id = $1 AND status = 'streaming' AND cancel_requested_at IS NULL`,
		conversationID)
	if err != nil {
		return fmt.Errorf("request cancel: %w", err)
	}
	return nil
}

// CancelRequested is what the writer polls. It is a primary-key lookup, so asking
// every half second costs nothing.
// CancelConversation says whether the reader asked this conversation's open reply to stop.
func (r *Repo) CancelConversation(ctx context.Context, conversationID string) (bool, error) {
	var requested bool
	err := r.db.QueryRowContext(ctx, `
 SELECT EXISTS (SELECT 1 FROM conversation_turns WHERE conversation_id=$1 AND status='running' AND cancel_requested_at IS NOT NULL)
 OR EXISTS (SELECT 1 FROM messages WHERE conversation_id=$1 AND turn_id IS NULL AND status='streaming' AND cancel_requested_at IS NOT NULL)`, conversationID).Scan(&requested)
	if err != nil {
		return false, fmt.Errorf("read cancel request: %w", err)
	}
	return requested, nil
}

// DeleteStreamingMessage drops a reply nobody wrote anything into. Its chunks go with
// it through the foreign key. The offset it consumed stays consumed: an offset is a
// position in the log, not a count of rows.
func (r *Repo) DeleteStreamingMessage(ctx context.Context, id string, expectedVersion int64) error {
	tx, err := r.beginMessageWrite(ctx, id)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx,
		`DELETE FROM messages WHERE id = $1 AND version = $2 AND status = 'streaming'`,
		id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete streaming message: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return platformdb.ErrConflict
	}
	return tx.Commit()
}

func scanMessage(row scanner) (*domain.Message, error) {
	var (
		item   domain.Message
		role   string
		status string
		effort string
		briefs []byte
	)
	err := row.Scan(&item.ID, &item.ConversationID, &role, &item.Seq, &item.ToolCallID,
		&item.Content, &item.ReasoningSignature, &status, &item.ErrorCode,
		&item.Provider, &item.ModelID, &effort, &item.ContextWindow, &item.Usage.PromptTokens,
		&item.Usage.CompletionTokens, &item.Usage.CachedTokens, &item.Usage.CacheWriteTokens,
		&item.Version, &item.ReplacesThrough, &item.CreatedAt, &item.TurnID, &item.StepIndex, &briefs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan message: %w", err)
	}
	if err := json.Unmarshal(briefs, &item.Briefs); err != nil {
		return nil, fmt.Errorf("read brief references: %w", err)
	}
	item.Role = domain.MessageRole(role)
	item.Status = domain.MessageStatus(status)
	item.ReasoningEffort = domain.ReasoningEffort(effort)
	item.CreatedAt = item.CreatedAt.UTC()
	return &item, nil
}
