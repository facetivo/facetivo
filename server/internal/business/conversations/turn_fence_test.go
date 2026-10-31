package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

func TestTurnPostgresSideEffectsFencedAndCancelled(t *testing.T) {
	s, cid, uid := turnTestStore(t)
	ctx := context.Background()
	mustTurn(t, s, cid, uid, "side-effects")
	turn, err := s.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	writer := WithTurnLease(ctx, turn)
	if err := s.ReadSnapshot(writer, func(read *Repo) error {
		_, err := read.ConversationCursor(writer, cid)
		return err
	}); err != nil {
		t.Fatalf("leased read-only query must not use FOR UPDATE: %v", err)
	}
	if err := s.testWriteMemory(writer, uid, "before", cid); err != nil {
		t.Fatal(err)
	}
	if err := s.testWriteNote(writer, cid, "before"); err != nil {
		t.Fatal(err)
	}
	assembly := domain.Assembly{Playbook: platformdb.NewID()}
	if err := s.SetConversationAssembly(ctx, cid, assembly); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("unfenced assembly write was not rejected: %v", err)
	}
	if err := s.SetConversationAssembly(writer, cid, assembly); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CancelTurn(ctx, turn); err != nil {
		t.Fatal(err)
	}
	if err := s.testWriteMemory(writer, uid, "cancelled", cid); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("side effect was allowed after cancellation: %v", err)
	}
	m, err := s.OpenSegment(writer, cid, domain.RoleAssistant)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendChunk(writer, m.ID, 1, "Received before cancellation"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(ctx, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.testWriteNote(writer, cid, "released"); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("note write was allowed after lease release: %v", err)
	}
	items, err := s.SnapshotMessages(ctx, cid)
	if err != nil || items[len(items)-1].Status != domain.MessagePartial {
		t.Fatalf("cancelled output was not kept as partial: %+v %v", items, err)
	}
	var kept int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM memories WHERE owner_id = $1`, uid).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != 1 {
		t.Fatalf("cancelled side effect was persisted: %d rows", kept)
	}
}

func TestTurnPostgresToolAuthorityAndJSONParity(t *testing.T) {
	s, cid, uid := turnTestStore(t)
	ctx := context.Background()
	conversation, err := s.GetConversation(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT conversation_json(c) FROM conversations c WHERE id=$1`, cid).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(conversation)
	var a, b any
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &b); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"createdAt", "updatedAt"} {
		value, err := time.Parse(time.RFC3339Nano, a.(map[string]any)[field].(string))
		if err != nil {
			t.Fatal(err)
		}
		a.(map[string]any)[field] = value.UTC().Format(time.RFC3339Nano)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("Go and trigger JSON differ: %s / %s", raw, encoded)
	}
	mustTurn(t, s, cid, uid, "tools")
	turn, err := s.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	writer := WithTurnLease(ctx, turn)
	call, err := s.RecordToolCall(writer, cid, "test", `{"x":1}`)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.GetMessage(ctx, call.ID)
	if err != nil || m.ToolCallID != m.ID || m.TurnID != turn.ID {
		t.Fatalf("tool_call projection is missing its association: %+v %v", m, err)
	}
	if _, err := s.AppendToolMessage(writer, domain.Message{ConversationID: cid, Role: domain.RoleToolResult, ToolCallID: platformdb.NewID(), Content: "bad"}); !platformdb.IsSerializationFailure(err) {
		t.Fatalf("invalid association was not rejected: %v", err)
	}
	if err := s.FinishToolCall(writer, call.ID, "authoritative", domain.ToolOK, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendToolMessage(writer, domain.Message{ConversationID: cid, Role: domain.RoleToolResult, ToolCallID: call.ID, Content: "duplicate"}); !platformdb.IsUniqueViolation(err) {
		t.Fatalf("duplicate result was not rejected: %v", err)
	}
	projected, err := s.GetToolCall(ctx, call.ID)
	if err != nil || projected.Result != "authoritative" {
		t.Fatalf("incorrect authoritative result: %+v %v", projected, err)
	}
	if err := s.FinishTurn(ctx, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	conversation, err = s.GetConversation(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConversation(ctx, cid, conversation.Version); err != nil {
		t.Fatalf("fencing or a foreign key blocked conversation cascade deletion: %v", err)
	}
}

func TestTurnPostgresParkedCancelSettlesToolAndConcurrentCAS(t *testing.T) {
	s, cid, uid := turnTestStore(t)
	ctx := context.Background()
	park := func(key string) (*domain.Turn, *domain.ToolCall) {
		mustTurn(t, s, cid, uid, key)
		turn, err := s.ClaimTurn(ctx)
		if err != nil || turn == nil {
			t.Fatal(err)
		}
		writer := WithTurnLease(ctx, turn)
		call, err := s.RecordToolCall(writer, cid, "ask_user", `{"question":"continue?"}`)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishToolCall(writer, call.ID, call.Arguments, domain.ToolAwaiting, ""); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishTurn(ctx, turn, domain.TurnWaiting, "", ""); err != nil {
			t.Fatal(err)
		}
		call, err = s.GetToolCall(ctx, call.ID)
		if err != nil {
			t.Fatal(err)
		}
		return turn, call
	}
	turn, call := park("cancel")
	if _, err := s.CancelTurn(ctx, turn); err != nil {
		t.Fatal(err)
	}
	if pending, err := s.PendingQuestion(ctx, cid); err != nil || pending != nil {
		t.Fatalf("cancelled parked turn left a pending question: %+v %v", pending, err)
	}
	call, err := s.GetToolCall(ctx, call.ID)
	if err != nil || call.Status != domain.ToolCancelled || call.Result == "" {
		t.Fatalf("cancellation did not settle the tool result: %+v %v", call, err)
	}
	if _, err := s.RespondInteraction(ctx, call, RespondInput{RequestID: "late", ExpectedVersion: 2, Action: "skip"}); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("answer was allowed after cancellation: %v", err)
	}
	_, call = park("cas")
	if _, err := s.RespondInteraction(ctx, call, RespondInput{RequestID: "stale", ExpectedVersion: call.Version - 1, Action: "skip"}); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("stale interaction CAS was not rejected: %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	versions := make(chan int64, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			turn, err := s.RespondInteraction(ctx, call, RespondInput{RequestID: "same", ExpectedVersion: call.Version, Action: "skip"})
			if err != nil {
				errs <- err
			} else {
				versions <- turn.Version
			}
		}()
	}
	wg.Wait()
	close(errs)
	close(versions)
	for err := range errs {
		t.Fatal(err)
	}
	var version int64
	for got := range versions {
		if version != 0 && got != version {
			t.Fatal("concurrent idempotent replays returned different versions")
		}
		version = got
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE role='tool_result' AND tool_call_id=$1`, call.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("concurrent answers stored multiple results: %d %v", count, err)
	}
}

func TestTurnPostgresLockOrderAndExpiredCompaction(t *testing.T) {
	s, cid, uid := turnTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	mustTurn(t, s, cid, uid, "locks")
	turn, err := s.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	writer := WithTurnLease(ctx, turn)
	m, err := s.OpenSegment(writer, cid, domain.RoleAssistant)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendChunk(writer, m.ID, 1, "prefix"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 30)
	for i := 0; i < 10; i++ {
		wg.Add(3)
		go func() { defer wg.Done(); _, err := s.HeartbeatTurn(ctx, turn); errs <- err }()
		go func() { defer wg.Done(); errs <- s.SetReasoningSignature(ctx, m.ID, "unfenced") }()
		go func() { defer wg.Done(); errs <- s.SetConversationTitle(writer, cid, "updated") }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !platformdb.IsSerializationFailure(err) {
			t.Fatal(err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE conversation_turns SET lease_expires_at=now()-interval '1 second' WHERE id=$1`, turn.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.testWriteMemory(writer, uid, "expired", cid); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("side effect was allowed after lease expiration: %v", err)
	}
	if _, err := s.CompactMessage(writer, m.ID, Compact{Content: "prefix", Status: domain.MessageComplete}, m.Version); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expired compaction was not fenced: %v", err)
	}
	if err := s.InterruptExpiredTurns(ctx); err != nil {
		t.Fatal(err)
	}
	m, err = s.GetMessage(ctx, m.ID)
	if err != nil || m.Status != domain.MessagePartial || m.Content != "prefix" {
		t.Fatalf("expired output was incorrectly marked complete: %+v %v", m, err)
	}
}

// testWriteMemory and testWriteNote are the rows a run may leave behind, written through the same
// fenced connection the domain repositories use.
func (r *Repo) testWriteMemory(ctx context.Context, ownerID, content, conversationID string) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO memories (id, owner_id, content, source_conversation_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, now(), now())`, platformdb.NewID(), ownerID, content, conversationID)
	return err
}

func (r *Repo) testWriteNote(ctx context.Context, conversationID, content string) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO conversation_notes (id, conversation_id, content, created_at, updated_at)
		VALUES ($1, $2, $3, now(), now())`, platformdb.NewID(), conversationID, content)
	return err
}
