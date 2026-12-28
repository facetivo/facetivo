package store

import (
	"context"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// RecordUnstoredUsage is for requests without a saved message, e.g. title
// generation or a rejected summary. A cancelled request can still consume
// tokens. This measurement is independent of the turn's remaining lease.
func (r *Repo) RecordUnstoredUsage(ctx context.Context, actor, model, kind, messageID string, usage domain.Usage) {
	if actor == "" || (usage.PromptTokens <= 0 && usage.CompletionTokens <= 0) {
		return
	}
	if messageID == "" {
		messageID = platformdb.NewID()
	}
	write, cancel := context.WithTimeout(platformdb.WithoutLease(context.WithoutCancel(ctx)), 2*time.Second)
	defer cancel()
	_, err := r.db.ExecContext(write, `
		INSERT INTO model_token_usage(id,actor_id,model_id,kind,prompt_tokens,completion_tokens,cached_tokens,cache_write_tokens)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (id) DO NOTHING`,
		messageID, actor, model, kind, max(0, usage.PromptTokens), max(0, usage.CompletionTokens),
		max(0, usage.CachedTokens), max(0, usage.CacheWriteTokens))
	if err != nil {
		httpx.Logger(ctx).Warn("could not record model usage", "kind", kind, "error", err)
	}
}
