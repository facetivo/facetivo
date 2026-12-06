package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type resumableTestTool struct{ tooling.Tool }

func (resumableTestTool) AuthorizationTarget() (string, int64) { return "test-connection", 3 }

func TestOAuthResumeClaimsOriginalToolCallOnce(t *testing.T) {
	s, _, actor, conversation := serviceTurnFixture(t, "http://127.0.0.1:1")
	ctx := context.Background()
	calls := 0
	operation := resumableTestTool{tooling.Define("external_test", "Test operation", func(ctx context.Context, input struct{ Value string }) (any, error) {
		calls++
		rt, _ := tooling.RuntimeFrom(ctx)
		if !rt.ResumedAuthorization || rt.Unattended || input.Value != "original" {
			t.Fatalf("wrong invocation: %+v %q", rt, input.Value)
		}
		return "authorized", nil
	})}
	if _, err := s.SubmitTurn(ctx, actor, conversation.ID, SubmitTurnInput{ClientMessageID: "oauth-test", Content: "Call the tool"}, "en"); err != nil {
		t.Fatal(err)
	}
	first, err := s.repo.ClaimTurn(ctx)
	if err != nil || first == nil {
		t.Fatal(first, err)
	}
	writer := store.WithTurnLease(ctx, first)
	if err := s.repo.AdvanceTurn(writer, 1); err != nil {
		t.Fatal(err)
	}
	call, err := s.repo.RecordToolCall(writer, conversation.ID, operation.Name(), `{"Value":"original"}`)
	if err != nil {
		t.Fatal(err)
	}
	await, err := json.Marshal(tooling.Await{Kind: "oauth", ConnectionID: "test-connection", ConnectionName: "Test connection", ConnectionVersion: 3})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.FinishToolCall(writer, call.ID, string(await), domain.ToolAwaiting, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.repo.FinishTurn(ctx, first, domain.TurnWaiting, "", ""); err != nil {
		t.Fatal(err)
	}
	pending, err := s.PendingQuestion(ctx, actor, conversation.ID)
	if err != nil || pending == nil || pending.Kind != "oauth" || pending.ID != call.ID {
		t.Fatal(pending, err)
	}
	if err := s.ResumeOAuth(ctx, actor, call.ID, pending.Version+1); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("stale callback: %v", err)
	}
	if err := s.ResumeOAuth(ctx, actor, call.ID, pending.Version); err != nil {
		t.Fatal(err)
	}
	if err := s.ResumeOAuth(ctx, actor, call.ID, pending.Version); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("callback replay: %v", err)
	}
	resumed, err := s.repo.ClaimTurn(ctx)
	if err != nil || resumed == nil || resumed.ID != first.ID || resumed.LeaseToken == first.LeaseToken {
		t.Fatal(resumed, err)
	}
	rt := ToolRuntime{
		Runtime: tooling.Runtime{Actor: actor},
		Tools:   s.tools.ForTurn(nil, false, nil, operation),
	}
	writer = store.WithTurnLease(ctx, resumed)
	for range 2 {
		if err := s.resumeOAuthCall(writer, resumed, rt); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("invoked %d times", calls)
	}
	completed, err := s.repo.GetToolCall(ctx, call.ID)
	if err != nil || completed.Status != domain.ToolOK || completed.Result != `"authorized"` {
		t.Fatal(completed, err)
	}
}
