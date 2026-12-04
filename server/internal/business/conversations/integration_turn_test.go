package conversations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
)

func TestScheduledAndWebhookTurnsUseTheDurableConversationQueue(t *testing.T) {
	type modelMessage struct {
		Role       string
		Content    string
		ToolCalls  []struct{ ID string } `json:"tool_calls"`
		ToolCallID string                `json:"tool_call_id"`
	}
	type request struct {
		Messages []modelMessage
		Tools    []struct{ Function domain.ToolSpec }
	}
	requests := make(chan request, 32)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- req
		w.Header().Set("Content-Type", "text/event-stream")
		if req.Messages[len(req.Messages)-1].Content == "seed with tool" {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"seed_call","type":"function","function":{"name":"channel_send","arguments":"{}"}}]}}]}`+"\n\n")
		} else {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Finished."}}]}`+"\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer model.Close()

	ctx := context.Background()
	var pool *sql.DB
	s, _, actor, fixture := serviceTurnFixture(t, model.URL, func(s *Service, conn *sql.DB) {
		pool = conn
		s.WithSpaces(groups.New(groups.NewRepo(conn), s.users, nil))
	})
	agent := domain.Agent{ID: db.NewID(), OwnerID: actor.ID, Provider: fixture.Provider, ModelID: fixture.ModelID,
		Name: map[string]string{"en": "Dispatch"}, DefaultLocale: "en", Tools: []string{}, Asks: true}
	if _, err := pool.ExecContext(ctx, `INSERT INTO agents(id,owner_id,provider_id,name,name_key,model_id)
 VALUES($1,$2,$3,'{"en":"Dispatch"}','Dispatch',$4)`, agent.ID, actor.ID, agent.Provider, agent.ModelID); err != nil {
		t.Fatal(err)
	}
	s.WithAgents(&handbookTestAgent{item: agent})
	sendCalls := 0
	s.WithChannelTools(func(context.Context, *domain.User, *domain.Conversation, *domain.TurnSource) ([]tooling.Tool, error) {
		return []tooling.Tool{tooling.Define("channel_send", "Send through an authorized channel.", func(context.Context, struct{}) (any, error) {
			sendCalls++
			return "delivered content", nil
		})}, nil
	})
	execute := func(turn *domain.Turn) {
		t.Helper()
		claimed, err := s.repo.ClaimTurn(ctx)
		if err != nil || claimed == nil || claimed.ID != turn.ID {
			t.Fatalf("claim queued turn: %+v %v", claimed, err)
		}
		s.executeTurn(ctx, claimed)
		detail, err := s.IntegrationRun(ctx, actor.ID, turn.ID)
		if err != nil || detail.Turn.Status != domain.TurnCompleted || len(detail.Output) != 1 {
			t.Fatalf("complete queued turn: %+v %v", detail, err)
		}
	}
	source, err := s.Create(ctx, actor, CreateConversationInput{AgentID: agent.ID}, "en")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := s.SubmitTurn(ctx, actor, source.ID, SubmitTurnInput{ClientMessageID: "seed", Content: "seed with tool"}, "en")
	if err != nil {
		t.Fatal(err)
	}
	execute(seed.Turn)
	if sendCalls != 1 || len(requests) != 2 {
		t.Fatalf("seed observation mismatch: %d sends, %d requests", sendCalls, len(requests))
	}
	<-requests
	<-requests
	point, err := s.CreateCheckpoint(ctx, actor, source.ID, "Finished example")
	if err != nil {
		t.Fatal(err)
	}
	if checkpoints, err := s.ListCheckpoints(ctx, actor, source.ID); err != nil ||
		len(checkpoints) != 1 || checkpoints[0].ID != point.ID {
		t.Fatalf("missing checkpoint %+v %v", checkpoints, err)
	}
	team := workspace.WithGroup(ctx, db.NewID())
	if checkpoints, err := s.ListCheckpoints(team, actor, ""); err != nil || len(checkpoints) != 0 {
		t.Fatalf("team checkpoint list included a personal checkpoint: %+v %v", checkpoints, err)
	}
	if err := s.CheckIntegrationTarget(team, actor.ID, "conversation", source.ID, point.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("team accepted a personal conversation as its trigger target: %v", err)
	}

	fixed := IntegrationTurnInput{TargetType: "conversation", TargetID: source.ID, Context: "fixed", EventID: "first",
		Content: "continue the fixed thread", Instructions: "This task uses the operations handbook.",
		BindingID: db.NewID(), Name: "Operations webhook", Kind: "webhook"}
	take := func(in IntegrationTurnInput) *TurnSubmission {
		t.Helper()
		out, err := s.StartIntegration(ctx, actor.ID, in)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	continued := take(fixed)
	if continued.Turn.ConversationID != source.ID || continued.Turn.Status != domain.TurnQueued ||
		continued.Turn.LeaseToken != "" || continued.Turn.Source.TargetConversationID != source.ID {
		t.Fatalf("expected durable fixed turn: %+v", continued.Turn)
	}
	if replay := take(fixed); replay.Turn.ID != continued.Turn.ID {
		t.Fatal("fixed event replay made a second turn")
	}
	fixed.EventID = "second"
	if _, err := s.StartIntegration(ctx, actor.ID, fixed); !errors.Is(err, ErrIntegrationBusy) {
		t.Fatalf("fixed concurrent event should be busy: %v", err)
	}
	execute(continued.Turn)
	if len(requests) != 1 {
		t.Fatalf("fixed turn ran %d model requests", len(requests))
	}
	req := <-requests
	if !strings.Contains(req.Messages[0].Content, fixed.Instructions) ||
		req.Messages[len(req.Messages)-1].Content != fixed.Content ||
		strings.Contains(req.Messages[0].Content, fixed.BindingID) {
		t.Fatalf("instructions or source leaked into wrong model channel: %+v", req.Messages)
	}

	checkpoint := IntegrationTurnInput{TargetType: "agent", TargetID: agent.ID, Context: "checkpoint", CheckpointID: point.ID,
		EventID: "third", BindingID: db.NewID(), Name: "Weekly operations", Kind: "cron", Content: "run from checkpoint"}
	branch := take(checkpoint)
	if branch.Turn.ConversationID == source.ID || branch.Turn.Source.CheckpointID != point.ID ||
		take(checkpoint).Turn.ID != branch.Turn.ID {
		t.Fatalf("checkpoint branch was not detached and stable: %+v", branch.Turn)
	}
	execute(branch.Turn)
	req = <-requests
	contents := map[string]bool{}
	var historicalCall, historicalResult string
	for _, m := range req.Messages {
		contents[m.Content] = true
		if len(m.ToolCalls) > 0 {
			historicalCall = m.ToolCalls[0].ID
		}
		if m.Role == "tool" {
			historicalResult = m.ToolCallID
		}
	}
	if !contents["seed with tool"] || contents[fixed.Content] ||
		historicalCall == "" || historicalCall != historicalResult || sendCalls != 1 {
		t.Fatalf("checkpoint replay lost the frozen tool exchange or executed it again: %+v", req.Messages)
	}

	fixed.Test = true
	test := take(fixed)
	if test.Turn.ConversationID == source.ID {
		t.Fatal("test changed its fixed source conversation")
	}
	execute(test.Turn)
	req = <-requests
	for _, tool := range req.Tools {
		if tool.Function.Name == "channel_send" {
			t.Fatal("dry-run offered a live outbound tool")
		}
	}
	stored, err := s.IntegrationRun(ctx, actor.ID, continued.Turn.ID)
	if err != nil || len(stored.Turn.ChannelTools) != 1 || stored.Turn.ChannelTools[0].Name != "channel_send" {
		t.Fatalf("run did not retain the offered channel schema: %+v %v", stored, err)
	}
	if err := s.CheckIntegrationTarget(ctx, actor.ID, "conversation", fixture.ID, point.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("a checkpoint was accepted for the wrong conversation: %v", err)
	}

	external := IntegrationTurnInput{TargetType: "agent", TargetID: agent.ID, Context: "external", Kind: "webhook",
		BindingID: db.NewID(), ConnectionID: db.NewID(), EventID: "external-one", Content: "first delivery", ThreadKey: "order-42"}
	first := take(external)
	execute(first.Turn)
	<-requests
	external.EventID, external.Content = "external-two", "follow up on delivery"
	second := take(external)
	if second.Turn.ConversationID != first.Turn.ConversationID {
		t.Fatal("same webhook thread key did not continue the existing conversation")
	}
	execute(second.Turn)
	req = <-requests
	scoped := func(req request, text string) bool {
		for _, row := range req.Messages {
			if row.Content == text {
				return true
			}
		}
		return false
	}
	if !scoped(req, "first delivery") {
		t.Fatal("continuation did not include previous input")
	}
	external.EventID, external.ThreadKey = "external-three", "order-43"
	third := take(external)
	if third.Turn.ConversationID == first.Turn.ConversationID {
		t.Fatal("different webhook thread key reused previous conversation")
	}
	execute(third.Turn)
	if scoped(<-requests, "first delivery") {
		t.Fatal("different webhook thread key saw previous input")
	}
	external.EventID, external.ThreadKey, external.Test = "external-test", "order-42", true
	dryRun := take(external)
	if dryRun.Turn.ConversationID == first.Turn.ConversationID {
		t.Fatal("dry run reused real external conversation")
	}
	execute(dryRun.Turn)
	if scoped(<-requests, "first delivery") {
		t.Fatal("dry run read the previous input")
	}
	external.EventID, external.ThreadKey, external.Test = "external-invalid", "", false
	if _, err := s.StartIntegration(ctx, actor.ID, external); err == nil {
		t.Fatal("webhook continuation without a key was accepted")
	}
}

func TestIntegrationTargetChecksPersonalOwnershipAndCurrentTeamMembership(t *testing.T) {
	ctx := context.Background()
	var pool *sql.DB
	s, users, owner, _ := serviceTurnFixture(t, "http://127.0.0.1:1", func(s *Service, conn *sql.DB) {
		pool = conn
		s.WithSpaces(groups.New(groups.NewRepo(conn), s.users, nil))
	})
	member, err := users.Create(ctx, accounts.CreateParams{Username: "member", Name: "Member", Role: domain.RoleMember, Status: domain.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	agent := &handbookTestAgent{item: domain.Agent{ID: db.NewID(), OwnerID: owner.ID, Visibility: domain.AgentPlatform}}
	s.WithAgents(agent)
	if err := s.CheckIntegrationTarget(ctx, member.ID, "agent", agent.item.ID, ""); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("accepted another user's personal agent as a binding target: %v", err)
	}
	group := db.NewID()
	exec(`INSERT INTO groups(id,name,created_by) VALUES($1,'Team',$2)`, group, owner.ID)
	exec(`INSERT INTO group_members(group_id,user_id,role) VALUES($1,$2,'member')`, group, member.ID)
	agent.item.GroupID = group
	team := workspace.WithGroup(ctx, group)
	if err := s.CheckIntegrationTarget(team, member.ID, "agent", agent.item.ID, ""); err != nil {
		t.Fatalf("member could not use team agent: %v", err)
	}
	exec(`DELETE FROM group_members WHERE group_id=$1 AND user_id=$2`, group, member.ID)
	if err := s.CheckIntegrationTarget(team, member.ID, "agent", agent.item.ID, ""); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("removed member retained integration access through a public agent: %v", err)
	}
}
