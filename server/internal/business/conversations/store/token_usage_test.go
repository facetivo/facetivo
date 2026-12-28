package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

func TestTurnPostgresUsageWithoutTurn(t *testing.T) {
	r, cid, owner := turnTestStore(t)
	ctx := t.Context()
	m, err := r.OpenSegment(ctx, cid, domain.RoleAssistant)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CompactMessage(ctx, m.ID, Compact{
		Content: "answer", Status: domain.MessageComplete, Usage: domain.Usage{PromptTokens: 42},
	}, m.Version); err != nil {
		t.Fatal(err)
	}
	// Historical imports and repairs can write messages directly. Only a
	// model request recorded through the Go store should affect the report.
	imported, err := r.OpenSegment(ctx, cid, domain.RoleAssistant)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE messages SET status='complete',prompt_tokens=50 WHERE id=$1`, imported.ID); err != nil {
		t.Fatal(err)
	}
	var count, tokens int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*), sum(prompt_tokens) FROM model_token_usage WHERE actor_id=$1`,
		owner).Scan(&count, &tokens); err != nil || count != 1 || tokens != 42 {
		t.Fatalf("owner usage: %d requests, %d tokens: %v", count, tokens, err)
	}
}

func TestTurnPostgresUsageFollowsMessageTransaction(t *testing.T) {
	r, cid, owner := turnTestStore(t)
	ctx := t.Context()
	actor := platformdb.NewID()
	if _, err := r.db.ExecContext(ctx, `INSERT INTO users(id,username,name,role_key,status)
		VALUES($1,'other','Other','member','active')`, actor); err != nil {
		t.Fatal(err)
	}
	mustTurn(t, r, cid, actor, "usage")
	turn, err := r.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	writer := WithTurnLease(ctx, turn)
	if err := r.AdvanceTurn(writer, 1); err != nil {
		t.Fatal(err)
	}
	m, err := r.OpenSegment(writer, cid, domain.RoleReasoning)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.AppendChunk(writer, m.ID, 1, "thought"); err != nil {
		t.Fatal(err)
	}
	usage := domain.Usage{PromptTokens: 90, CompletionTokens: 10, CachedTokens: 18}
	in := Compact{Content: "thought", Status: domain.MessagePartial, Usage: usage}
	summaryID := platformdb.NewID()
	c := &domain.Conversation{ID: cid, CreatedBy: owner, ModelID: "summary-model"}

	// The test has its own schema. Force a usage write to fail after the
	// message write and verify that both message paths roll back.
	if _, err := r.db.ExecContext(ctx, `ALTER TABLE model_token_usage ADD CONSTRAINT fail_usage CHECK (prompt_tokens<>90)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CompactMessage(writer, m.ID, in, m.Version); err == nil {
		t.Fatal("compaction committed without its usage")
	}
	if saved, err := r.GetMessage(ctx, m.ID); err != nil || saved.Status != domain.MessageStreaming || saved.Version != m.Version {
		t.Fatalf("compaction did not roll back: %+v %v", saved, err)
	}
	if text, err := r.Chunks(ctx, m.ID); err != nil || text != "thought" {
		t.Fatalf("chunks lost: %q %v", text, err)
	}
	if _, err := r.Summarise(writer, summaryID, c, 1, "summary", usage); err == nil {
		t.Fatal("summary committed without its usage")
	}
	if _, err := r.GetMessage(ctx, summaryID); !errors.Is(err, platformdb.ErrNotFound) {
		t.Fatalf("summary did not roll back: %v", err)
	}
	if _, err := r.db.ExecContext(ctx, `ALTER TABLE model_token_usage DROP CONSTRAINT fail_usage`); err != nil {
		t.Fatal(err)
	}

	saved, err := r.CompactMessage(writer, m.ID, in, m.Version)
	if err != nil || saved.Status != domain.MessagePartial || saved.Usage != usage {
		t.Fatalf("saved reply: %+v %v", saved, err)
	}
	if _, err := r.CompactMessage(writer, m.ID, in, m.Version); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("repeated compaction: %v", err)
	}
	summary, err := r.Summarise(writer, summaryID, c, 1, "summary", usage)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate concurrent retries after the successful commit acknowledgements
	// were lost. A cancelled turn still owns any counts the model returned.
	cancelled, cancel := context.WithCancel(writer)
	cancel()
	var attempts sync.WaitGroup
	for range 4 {
		attempts.Go(func() {
			r.RecordUnstoredUsage(cancelled, owner, m.ModelID, "reply", m.ID, usage)
			r.RecordUnstoredUsage(cancelled, owner, c.ModelID, "summary", summaryID, usage)
		})
	}
	attempts.Wait()
	r.RecordUnstoredUsage(cancelled, owner, "empty", "reply", "", domain.Usage{CompletionTokens: 2})
	if err := r.FinishTurn(ctx, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	current, err := r.GetConversation(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteConversation(ctx, cid, current.Version); err != nil {
		t.Fatal(err)
	}
	var count, tokens int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*), sum(prompt_tokens+completion_tokens)
		FROM model_token_usage WHERE actor_id=$1`, actor).Scan(&count, &tokens); err != nil || count != 3 || tokens != 202 {
		t.Fatalf("after deletion: %d calls, %d tokens: %v", count, tokens, err)
	}
	for kind, msg := range map[string]*domain.Message{"reply": saved, "summary": summary} {
		var at time.Time
		var model string
		var hit int
		err := r.db.QueryRowContext(ctx, `SELECT occurred_at,model_id,cached_tokens FROM model_token_usage
			WHERE id=$1 AND kind=$2 AND actor_id=$3`, msg.ID, kind, actor).Scan(&at, &model, &hit)
		if err != nil || !at.Equal(msg.CreatedAt.Truncate(time.Microsecond)) || model != msg.ModelID || hit != 18 {
			t.Fatalf("%s metadata: %v %q %d: %v", kind, at, model, hit, err)
		}
	}
}
