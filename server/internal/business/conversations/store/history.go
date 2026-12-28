package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// RequestHistory omits replaced rows at the database. A turn cut in the
// middle still needs the user's original question, attachments and turn ID.
// Only the active tool arguments are read. conversation_tool_json would pull
// the complete results a second time, including those behind the cut.
type RequestHistory struct {
	Messages    []domain.Message
	Calls       map[string][]domain.ToolCall
	Calibration Calibration
}

type Calibration struct {
	ModelID, ProviderID string
	Estimated, Tokens   int
}

func (r *Repo) RequestHistory(ctx context.Context, cid string) (RequestHistory, error) {
	var out RequestHistory
	rows, err := r.db.QueryContext(ctx, `WITH cut AS (
   SELECT seq, replaces_through, turn_id FROM messages
   WHERE conversation_id=$1 AND replaces_through>0 ORDER BY seq DESC LIMIT 1
 ), calibration AS (
   SELECT model_id,prompt_provider_id,prompt_estimate,prompt_tokens FROM messages
   WHERE conversation_id=$1 AND role IN ('assistant','reasoning') AND prompt_tokens>0
   ORDER BY seq DESC LIMIT 1
 ), latest AS (
   SELECT seq FROM messages WHERE conversation_id=$1 AND role='user' AND replaces_through=0
   ORDER BY seq DESC LIMIT 1
 ), last_message AS (
   SELECT role,tool_call_id FROM messages WHERE conversation_id=$1 AND status<>'streaming'
   ORDER BY seq DESC LIMIT 1
 )
 SELECT m.id, m.role, m.seq, m.replaces_through, m.tool_call_id,
        CASE WHEN m.artifact_ref IS NOT NULL AND m.seq < (SELECT seq FROM latest)
                  AND octet_length(m.content) > 2048
             THEN m.artifact_ref ELSE COALESCE(m.context_content,m.content) END, m.reasoning_signature, m.briefs,
        COALESCE(m.turn_id::text,''), m.step_index,
        COALESCE(t.name,''),COALESCE(t.status,''),
        CASE WHEN t.name='document_write' AND t.context_arguments IS NOT NULL
                  AND octet_length(t.arguments)<=65536
                  AND t.id::text=(SELECT tool_call_id FROM last_message WHERE role='tool_result')
             THEN t.arguments ELSE COALESCE(t.context_arguments,t.arguments,'') END,COALESCE(a.model_id,''),
        COALESCE(a.prompt_provider_id::text,''),COALESCE(a.prompt_estimate,0),COALESCE(a.prompt_tokens,0)
 FROM messages m LEFT JOIN calibration a ON true
 LEFT JOIN tool_calls t ON m.role='tool_call' AND t.id=m.id AND t.conversation_id=m.conversation_id
 WHERE m.conversation_id=$1 AND m.status<>'streaming'
 AND (m.seq=(SELECT seq FROM cut) OR (m.replaces_through=0 AND
   (m.seq>COALESCE((SELECT replaces_through FROM cut),0) OR
    (m.role='user' AND m.turn_id=(SELECT turn_id FROM cut)))))
 AND (m.role<>'reasoning' OR m.seq>=(SELECT seq FROM latest))
 ORDER BY (m.replaces_through>0) DESC, m.seq`, cid)
	if err != nil {
		return out, fmt.Errorf("read model history: %w", err)
	}
	defer rows.Close()
	out.Calls = make(map[string][]domain.ToolCall)
	for rows.Next() {
		var m domain.Message
		var refs []byte
		var call domain.ToolCall
		cal := &out.Calibration
		if err := rows.Scan(&m.ID, &m.Role, &m.Seq, &m.ReplacesThrough, &m.ToolCallID, &m.Content, &m.ReasoningSignature, &refs,
			&m.TurnID, &m.StepIndex, &call.Name, &call.Status, &call.Arguments, &cal.ModelID, &cal.ProviderID, &cal.Estimated, &cal.Tokens); err != nil {
			return out, err
		}
		if err := json.Unmarshal(refs, &m.Briefs); err != nil {
			return out, err
		}
		if call.Name != "" {
			call.ID = m.ID
			out.Calls[m.ID] = []domain.ToolCall{call}
		}
		out.Messages = append(out.Messages, m)
	}
	return out, rows.Err()
}

// Summarise writes a summary where the messages it stands in for end. It is a person's
// message rather than the model's — an assistant message would read as something the model
// said itself — and it carries the seq it replaces, which is what makes the request begin
// there next turn.
func (r *Repo) Summarise(ctx context.Context, id string, c *domain.Conversation, through int64,
	content string, usage domain.Usage) (*domain.Message, error) {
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
		WHERE id = $1 RETURNING next_message_seq`, c.ID).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("allocate summary seq: %w", err)
	}

	item := domain.Message{
		ID:              id,
		ConversationID:  c.ID,
		Role:            domain.RoleUser,
		Seq:             seq,
		Content:         content,
		Status:          domain.MessageComplete,
		Provider:        c.Provider,
		ModelID:         c.ModelID,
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
	if err := recordMessageUsage(ctx, tx, &item); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit summary: %w", err)
	}
	return &item, nil
}

// Rebuild the bounded list on each cut so that repeated summarization never
// has to transcribe an opaque ID. Only model previews are read, never raw rows.
func (r *Repo) RecentPreviews(ctx context.Context, cid string, through int64) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT context_content FROM messages
      WHERE conversation_id=$1 AND seq<=$2 AND role='tool_result'
        AND result_binding IS NOT NULL AND context_content IS NOT NULL
      ORDER BY seq DESC LIMIT 4`, cid, through)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		out = append(out, text)
	}
	return out, rows.Err()
}

// RecentArtifacts keeps the summary independent of a model's ability to
// transcribe opaque IDs. Only successful artifact tools set this column.
func (r *Repo) RecentArtifacts(ctx context.Context, cid string, through int64) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT artifact_ref FROM messages
        WHERE conversation_id=$1 AND seq<=$2 AND artifact_ref IS NOT NULL
        ORDER BY seq DESC LIMIT 24`, cid, through)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}
