package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Only the last segment of a model step carries counts. A summary is a
// synthetic user message. Both are recorded in the message transaction.
func recordMessageUsage(ctx context.Context, tx *sql.Tx, m *domain.Message) error {
	if m.Status == domain.MessageStreaming || !hasUsage(m.Usage) {
		return nil
	}
	kind := "reply"
	if m.ReplacesThrough > 0 {
		kind = "summary"
	} else if m.Role != domain.RoleAssistant && m.Role != domain.RoleReasoning {
		return nil
	}

	lease, _ := platformdb.LeaseOf(ctx)
	actor := lease.ActorID
	if actor == "" {
		// Legacy messages without a turn belong to the conversation owner.
		// The executor already has the actor, so it never needs this read.
		var owner sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT created_by FROM conversations WHERE id=$1`, m.ConversationID).Scan(&owner); err != nil {
			return fmt.Errorf("read usage owner: %w", err)
		}
		actor = owner.String
	}
	return insertUsage(ctx, tx, m.ID, actor, m.ModelID, kind, m.CreatedAt, m.Usage)
}

func hasUsage(u domain.Usage) bool {
	return u.PromptTokens > 0 || u.CompletionTokens > 0
}

// A lost commit acknowledgement can cause the executor to retry the same
// count outside the message transaction. Its original ID makes that safe.
func insertUsage(ctx context.Context, db conversationInserter, id, actor, model, kind string, at time.Time, u domain.Usage) error {
	if actor == "" {
		return nil
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO model_token_usage(id,actor_id,model_id,kind,occurred_at,prompt_tokens,completion_tokens,cached_tokens,cache_write_tokens)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (id) DO NOTHING`,
		id, actor, model, kind, at, max(0, u.PromptTokens), max(0, u.CompletionTokens),
		max(0, u.CachedTokens), max(0, u.CacheWriteTokens))
	if err != nil {
		return fmt.Errorf("record model usage: %w", err)
	}
	return nil
}

// RecordUnstoredUsage is for requests without a saved message, e.g. title
// generation or a rejected summary. A cancelled request can still consume
// tokens. This measurement is independent of the turn's remaining lease.
func (r *Repo) RecordUnstoredUsage(ctx context.Context, actor, model, kind, messageID string, usage domain.Usage) {
	if lease, ok := platformdb.LeaseOf(ctx); ok && lease.ActorID != "" {
		actor = lease.ActorID
	}
	if actor == "" || !hasUsage(usage) {
		return
	}
	if messageID == "" {
		messageID = platformdb.NewID()
	}
	write, cancel := context.WithTimeout(platformdb.WithoutLease(context.WithoutCancel(ctx)), 2*time.Second)
	defer cancel()
	if err := insertUsage(write, r.db, messageID, actor, model, kind, time.Now().UTC(), usage); err != nil {
		httpx.Logger(ctx).Warn("could not record model usage", "kind", kind, "error", err)
	}
}
