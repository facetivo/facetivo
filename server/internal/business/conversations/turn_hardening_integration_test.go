package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestTurnPostgresMixedDeltaAndContextProjection(t *testing.T) {
	s, _, user, c := serviceTurnFixture(t, "http://127.0.0.1:1")
	ctx := context.Background()
	if _, err := s.SubmitTurn(ctx, user, c.ID, SubmitTurnInput{ClientMessageID: "mixed", Content: "test"}, ""); err != nil {
		t.Fatal(err)
	}
	turn, err := s.repo.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	writer := store.WithTurnLease(ctx, turn)
	client := stepClient{run: func(emit func(provider.Delta) error) (provider.StreamResult, error) {
		if err := emit(provider.Delta{Reasoning: "reason", Text: "answer"}); err != nil {
			return provider.StreamResult{}, err
		}
		return provider.StreamResult{Reasoning: "reason", Text: "answer", Usage: domain.Usage{PromptTokens: 80, CompletionTokens: 10}}, nil
	}}
	if _, _, err := s.streamStep(writer, client, nil, c, "system", provider.ChatOptions{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.runTool(writer, ToolRuntime{Runtime: tooling.Runtime{Actor: user, Disclosed: map[string]domain.ToolDisclosure{}, Schemas: s.tools.Schemas()}, Tools: s.tools}, c.ID, 0, domain.ToolCall{Name: "unknown", Arguments: `{"huge":"argument"}`}); err != nil {
		t.Fatal(err)
	}
	if err := s.repo.FinishTurn(ctx, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.Snapshot(ctx, user, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Items) != 5 || snapshot.Items[1].Content != "reason" || snapshot.Items[2].Content != "answer" {
		t.Fatalf("mixed delta lost content: %+v", snapshot.Items)
	}
	for _, m := range snapshot.Items {
		if m.Call != nil {
			t.Fatal("snapshot duplicated tool arguments")
		}
	}
	if len(snapshot.Tools) != 1 || snapshot.Tools[0].Arguments == "" || snapshot.Tools[0].Result != "" || snapshot.Tools[0].ResultMessageID == "" {
		t.Fatal("snapshot is missing authoritative tool data")
	}
	events, err := s.Events(ctx, user, c.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range events {
		var event domain.ConversationEvent
		if err := json.Unmarshal(e.Data, &event); err != nil {
			t.Fatal(err)
		}
		if event.Type == "context.upsert" {
			found = true
			if event.Context == nil || !event.Context.Measured || event.Context.LastPrompt != 80 || !event.Context.Estimated || event.Context.Used <= 0 {
				t.Fatalf("context event is missing usage: %s", e.Data)
			}
		}
	}
	if !found {
		t.Fatal("step did not persist context.upsert")
	}
}

func TestTurnPostgresExecutorCancelBeforeFirstToken(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer mock.Close()
	defer close(release)
	s, _, user, c := serviceTurnFixture(t, mock.URL)
	ctx := context.Background()
	out, err := s.SubmitTurn(ctx, user, c.ID, SubmitTurnInput{ClientMessageID: "first-token", Content: "test"}, "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.repo.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	process, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan struct{})
	go func() { defer close(done); s.executeTurn(process, turn) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("model request did not start")
	}
	if _, err := s.CancelTurn(ctx, user, out.Turn.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancellation before the first token did not stop the executor")
	}
	snapshot, err := s.Snapshot(ctx, user, c.ID)
	if err != nil || snapshot.Turn.Status != domain.TurnCancelled || len(snapshot.Items) != 1 {
		t.Fatalf("incorrect cancellation state before the first token: %+v %v", snapshot, err)
	}
}

func TestTurnPostgresExecutorCancelToolDoesNotRetry(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_hold\",\"type\":\"function\",\"function\":{\"name\":\"hold\",\"arguments\":\"{}\"}}]}}]}\n\ndata: [DONE]\n\n")
	}))
	defer mock.Close()
	s, _, user, c := serviceTurnFixture(t, mock.URL)
	started := make(chan struct{}, 1)
	var calls atomic.Int32
	tool := tooling.Define("hold", "test", func(ctx context.Context, _ struct{}) (any, error) {
		calls.Add(1)
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	s.tools = tooling.NewToolRegistry(append(harness.HarnessTools(), tool))
	ctx := context.Background()
	if _, err := s.SubmitTurn(ctx, user, c.ID, SubmitTurnInput{ClientMessageID: "tool-cancel", Content: "test"}, ""); err != nil {
		t.Fatal(err)
	}
	turn, err := s.repo.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	process, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan struct{})
	go func() { defer close(done); s.executeTurn(process, turn) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("tool did not start")
	}
	if _, err := s.CancelTurn(ctx, user, turn.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("tool cancellation did not stop the executor")
	}
	snapshot, err := s.Snapshot(ctx, user, c.ID)
	if err != nil || snapshot.Turn.Status != domain.TurnCancelled || len(snapshot.Tools) != 1 || snapshot.Tools[0].Status != domain.ToolCancelled || snapshot.Tools[0].ResultMessageID == "" || snapshot.Tools[0].Result != "" {
		t.Fatalf("tool cancellation was not settled: %+v %v", snapshot, err)
	}
	if claimed, err := s.repo.ClaimTurn(ctx); err != nil || claimed != nil || calls.Load() != 1 {
		t.Fatalf("tool with unknown side effects was retried after cancellation: %+v %v", claimed, err)
	}
}

func TestTurnPostgresExecutorIdentityReload(t *testing.T) {
	s, accountsRepo, user, c := serviceTurnFixture(t, "http://127.0.0.1:1")
	ctx := context.Background()
	if _, err := s.SubmitTurn(ctx, user, c.ID, SubmitTurnInput{ClientMessageID: "identity", Content: "test"}, ""); err != nil {
		t.Fatal(err)
	}
	turn, err := s.repo.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	status := domain.StatusSuspended
	if _, err := accountsRepo.Update(ctx, accounts.UpdateParams{ID: user.ID, ExpectedVersion: user.Version, Status: &status}); err != nil {
		t.Fatal(err)
	}
	user.Status = domain.StatusActive
	user.RoleRank = 999
	if err := s.executeSteps(store.WithTurnLease(ctx, turn), turn); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("executor trusted a modified in-memory identity: %v", err)
	}
	loaded, err := accountsRepo.GetByID(ctx, user.ID)
	if err != nil || loaded.Status != status || loaded.RoleRank == user.RoleRank {
		t.Fatalf("identity was not loaded from the database: %+v %v", loaded, err)
	}
}
