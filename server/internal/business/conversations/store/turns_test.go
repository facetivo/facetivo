package store

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func turnTestStore(t *testing.T) (*Repo, string, string) {
	t.Helper()
	dsn := os.Getenv("TURN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set TURN_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Scheme == "" || (strings.TrimPrefix(parsed.Path, "/") != "facetivo_turn_hardening" && !strings.Contains(parsed.Path, "_test_")) {
		t.Fatal("Integration tests require an isolated test database")
	}
	ctx := context.Background()
	root, err := platformdb.Open(ctx, dsn, 1)
	if err != nil {
		t.Fatal(err)
	}
	schema := "turn_test_" + strings.ReplaceAll(platformdb.NewID(), "-", "")
	if _, err := root.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		root.Close()
		t.Fatal(err)
	}
	root.Close()
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	dsn = parsed.String()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	conn, err := platformdb.Open(ctx, dsn, 12)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	s := NewRepo(conn)
	uid, cid := platformdb.NewID(), platformdb.NewID()
	_, err = s.db.ExecContext(ctx, `INSERT INTO users(id,username,name,role_key,status) VALUES($1,$2,'Test worker','owner','active')`, uid, "turn-"+strings.ReplaceAll(platformdb.NewID(), "-", "")[:20])
	if err != nil {
		t.Fatal(err)
	}
	pid := platformdb.NewID()
	_, err = s.db.ExecContext(ctx, `INSERT INTO providers(id,slug,name,base_url) VALUES($1,$2,'Test provider','http://127.0.0.1:1')`, pid, "turn-"+strings.ReplaceAll(pid, "-", "")[:20])
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO conversations(id,title,created_by,provider_id,model_id) VALUES($1,'Test conversation',$2,$3,'mock')`, cid, uid, pid)
	if err != nil {
		t.Fatal(err)
	}
	return s, cid, uid
}
func mustTurn(t *testing.T, s *Repo, cid, uid, key string) *domain.Turn {
	t.Helper()
	turn, _, err := s.SubmitTurn(context.Background(), cid, uid, key, "Test content", "zh", nil)
	if err != nil {
		t.Fatal(err)
	}
	return turn
}
func TestTurnPostgresAtomicIdempotencyAndEvents(t *testing.T) {
	s, cid, uid := turnTestStore(t)
	ctx := context.Background()
	const count = 12
	var wg sync.WaitGroup
	ids := make(chan string, count)
	errs := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			turn, _, err := s.SubmitTurn(ctx, cid, uid, "same", "Original content", "zh", nil)
			if err != nil {
				errs <- err
			} else {
				ids <- turn.ID
			}
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	id := ""
	for got := range ids {
		if id != "" && got != id {
			t.Fatal("idempotent submission created multiple turns")
		}
		id = got
	}
	if _, _, err := s.SubmitTurn(ctx, cid, uid, "same", "Different content", "zh", nil); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("different content did not conflict: %v", err)
	}
	if _, _, err := s.SubmitTurn(ctx, cid, uid, "other", "Original content", "zh", nil); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatalf("active turn did not enforce mutual exclusion: %v", err)
	}
	messages, err := s.SnapshotMessages(ctx, cid)
	if err != nil || len(messages) != 1 || messages[0].TurnID != id {
		t.Fatalf("atomic message creation: %+v %v", messages, err)
	}
	events, err := s.ConversationEvents(ctx, cid, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, event := range events {
		if event.Cursor != int64(i+1) {
			t.Fatal("cursor is not contiguous")
		}
		if strings.Contains(string(event.Data), "leaseToken") || strings.Contains(string(event.Data), "actorId") {
			t.Fatal("event leaked internal fields")
		}
	}
	turn, err := s.GetTurn(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.CancelTurn(ctx, turn)
	if err != nil || first.Status != domain.TurnCancelled {
		t.Fatalf("queued turn cancellation: %+v %v", first, err)
	}
	second, err := s.CancelTurn(ctx, turn)
	if err != nil || second.Version != first.Version {
		t.Fatal("cancellation is not idempotent")
	}
	if _, _, err := s.SubmitTurn(ctx, cid, uid, "same", "Original content", "zh", nil); err != nil {
		t.Fatal("idempotent replay failed after cancellation", err)
	}
	next := mustTurn(t, s, cid, uid, "next")
	if _, err := s.CancelTurn(ctx, next); err != nil {
		t.Fatal(err)
	}
}

func TestTurnPostgresChannelMetadataInSnapshotsAndEvents(t *testing.T) {
	s, cid, uid := turnTestStore(t)
	ctx := context.Background()
	before, err := s.ConversationCursor(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	source := domain.TurnSource{Kind: "webhook", ChannelName: "Inbound webhook", EventID: "event"}
	turn, _, err := s.SubmitChannelInbound(ctx, cid, uid, "event", "Input", "en", "", source, "private-peer-key")
	if err != nil || turn.Source == nil || *turn.Source != source {
		t.Fatalf("turn snapshot lost its source: %+v %v", turn, err)
	}
	if err := s.FinishTurn(ctx, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	events, err := s.ConversationEvents(ctx, cid, before)
	if err != nil {
		t.Fatal(err)
	}
	var linked bool
	var states []domain.TurnStatus
	for _, stored := range events {
		var event domain.ConversationEvent
		if err := json.Unmarshal(stored.Data, &event); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(stored.Data), "private-peer-key") || strings.Contains(string(stored.Data), "leaseToken") {
			t.Fatal("event leaked internal identifiers")
		}
		if event.Conversation != nil {
			linked = linked || event.Conversation.ExternalThread
		}
		if event.Turn != nil {
			if event.Turn.Source == nil || *event.Turn.Source != source {
				t.Fatal("turn event lost its source")
			}
			states = append(states, event.Turn.Status)
		}
	}
	if !linked || len(states) != 2 || states[0] != domain.TurnRunning || states[1] != domain.TurnCompleted {
		t.Fatalf("missing link or historical turn states: linked=%t states=%v", linked, states)
	}
}

func TestTurnPostgresStreamingFencingAndWaitingCAS(t *testing.T) {
	s, cid, uid := turnTestStore(t)
	ctx := context.Background()
	original := mustTurn(t, s, cid, uid, platformdb.NewID())
	claimed, err := s.ClaimTurn(ctx)
	if err != nil || claimed == nil || claimed.ID != original.ID {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	writer := WithTurnLease(ctx, claimed)
	if err := s.AdvanceTurn(writer, 7); err != nil {
		t.Fatal(err)
	}
	m, err := s.OpenSegment(writer, cid, domain.RoleReasoning)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendChunk(writer, m.ID, 1, "Reasoning prefix"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetReasoningSignature(writer, m.ID, "private-signature"); err != nil {
		t.Fatal(err)
	}
	prefix, err := s.SnapshotMessages(ctx, cid)
	if err != nil || prefix[len(prefix)-1].Content != "Reasoning prefix" || *prefix[len(prefix)-1].StepIndex != 7 {
		t.Fatalf("prefix snapshot: %+v %v", prefix, err)
	}
	events, err := s.ConversationEvents(ctx, cid, 0)
	if err != nil {
		t.Fatal(err)
	}
	deltas := 0
	for _, e := range events {
		var event domain.ConversationEvent
		if err := json.Unmarshal(e.Data, &event); err != nil {
			t.Fatal(err)
		}
		if event.Type == "message.delta" {
			deltas++
			if event.Text != "Reasoning prefix" || event.Message != nil {
				t.Fatal("delta resent a message")
			}
		}
		if strings.Contains(string(e.Data), "private-signature") {
			t.Fatal("signature leaked")
		}
	}
	if deltas != 1 {
		t.Fatalf("delta count: %d", deltas)
	}
	if _, err := s.CompactMessage(writer, m.ID, Compact{Content: "Reasoning prefix", Status: domain.MessageComplete}, 1); err != nil {
		t.Fatal(err)
	}
	call, err := s.RecordToolCall(writer, cid, "ask_user", `{"question":"Continue?"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishToolCall(writer, call.ID, `{"question":"Continue?"}`, domain.ToolAwaiting, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(ctx, claimed, domain.TurnWaiting, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendChunk(writer, m.ID, 2, "Stale write"); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale write was allowed after lease release: %v", err)
	}
	pending, err := s.PendingQuestion(ctx, cid)
	if err != nil || pending.Version != 2 || pending.TurnID != claimed.ID {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	content := "Continue"
	in := RespondInput{RequestID: "reply", ExpectedVersion: 2, Action: "answer", Content: &content}
	turn, err := s.RespondInteraction(ctx, pending, in)
	if err != nil || turn.Status != domain.TurnQueued || turn.StepIndex != 7 {
		t.Fatalf("answer: %+v %v", turn, err)
	}
	replay, err := s.RespondInteraction(ctx, pending, in)
	if err != nil || replay.Version != turn.Version {
		t.Fatal("answer could not be replayed", err)
	}
	in.RequestID = "another"
	if _, err := s.RespondInteraction(ctx, pending, in); !errors.Is(err, platformdb.ErrConflict) {
		t.Fatal("a different request did not conflict", err)
	}
	var stored string
	if err := s.db.QueryRowContext(ctx, `SELECT result FROM tool_calls WHERE id=$1`, pending.ID).Scan(&stored); err != nil || stored != "" {
		t.Fatalf("result was stored twice: %q %v", stored, err)
	}
	projected, err := s.GetToolCall(ctx, pending.ID)
	if err != nil || projected.Result != content {
		t.Fatalf("result projection: %+v %v", projected, err)
	}
	claimed, err = s.ClaimTurn(ctx)
	if err != nil || claimed == nil || claimed.StepIndex != 7 {
		t.Fatal("budget was lost across the interaction", err)
	}
	if _, err := s.CancelTurn(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(ctx, claimed, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	final, err := s.GetTurn(ctx, claimed.ID)
	if err != nil || final.Status != domain.TurnCancelled {
		t.Fatal("success overwrote cancellation", err)
	}
}
func TestTurnPostgresExpiredLeaseInterruptsAndSnapshotConsistency(t *testing.T) {
	s, cid, uid := turnTestStore(t)
	ctx := context.Background()
	mustTurn(t, s, cid, uid, platformdb.NewID())
	claimed, err := s.ClaimTurn(ctx)
	if err != nil || claimed == nil {
		t.Fatal(err)
	}
	writer := WithTurnLease(ctx, claimed)
	m, err := s.OpenSegment(writer, cid, domain.RoleAssistant)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendChunk(writer, m.ID, 1, "Written output"); err != nil {
		t.Fatal(err)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE conversation_turns SET lease_expires_at=now()-interval '1 second' WHERE id=$1`, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendChunk(writer, m.ID, 2, "Expired write"); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expired token was not fenced: %v", err)
	}
	if err := s.InterruptExpiredTurns(ctx); err != nil {
		t.Fatal(err)
	}
	ended, err := s.GetTurn(ctx, claimed.ID)
	if err != nil || ended.Status != domain.TurnInterrupted {
		t.Fatalf("expired turn was not interrupted: %+v %v", ended, err)
	}
	if turn, err := s.ClaimTurn(ctx); err != nil || turn != nil {
		t.Fatalf("turn with unknown side effects was automatically retried: %+v %v", turn, err)
	}
	kept, err := s.GetMessage(ctx, m.ID)
	if err != nil || kept.Content != "Written output" || kept.Status != domain.MessagePartial {
		t.Fatalf("output was lost: %+v %v", kept, err)
	}
	err = s.ReadSnapshot(ctx, func(read *Repo) error {
		first, err := read.ConversationCursor(ctx, cid)
		if err != nil {
			return err
		}
		if err := s.SetConversationTitle(ctx, cid, "New title"); err != nil {
			return err
		}
		second, err := read.ConversationCursor(ctx, cid)
		if err != nil {
			return err
		}
		if first != second {
			t.Fatal("transaction snapshot cursor drifted")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	latest, err := s.ConversationCursor(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConversationEvents(ctx, cid, latest+1); !errors.Is(err, ErrResync) {
		t.Fatalf("future cursor did not require resync: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM conversation_events WHERE conversation_id=$1 AND cursor=$2`, cid, latest); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConversationEvents(ctx, cid, latest-1); !errors.Is(err, ErrResync) {
		t.Fatalf("cursor gap did not require resync: %v", err)
	}
}

// A title written beside the turn must not overwrite one the person typed while the model was
// still thinking: the guarded rename is what makes "the summary lands only if nothing moved"
// true rather than hopeful.
func TestATitleIsOnlyReplacedIfItStillReadsAsExpected(t *testing.T) {
	s, cid, _ := turnTestStore(t)
	ctx := context.Background()

	replaced, err := s.SetConversationTitleIf(ctx, cid, "Test conversation", "Provisional line")
	if err != nil {
		t.Fatal(err)
	}
	if !replaced {
		t.Fatal("the provisional title was not written")
	}

	replaced, err = s.SetConversationTitleIf(ctx, cid, "Test conversation", "Model summary")
	if err != nil {
		t.Fatal(err)
	}
	if replaced {
		t.Fatal("a stale expectation replaced a title somebody had already changed")
	}
	if _, err := s.SetConversationTitleIf(ctx, cid, "Provisional line", "Model summary"); err != nil {
		t.Fatal(err)
	}
	item, err := s.GetConversation(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	if item.Title != "Model summary" {
		t.Fatalf("title = %q", item.Title)
	}
}
