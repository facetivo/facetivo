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

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
)

func TestScheduledConversationUsesHistoryAndIsolatesTestRuns(t *testing.T) {
	requests := make(chan string, 8)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- string(request)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Finished partition 2026-12-03.\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer model.Close()

	ctx := context.Background()
	var pool *sql.DB
	s, _, actor, conversation := serviceTurnFixture(t, model.URL, func(_ *Service, conn *sql.DB) { pool = conn })
	agent := domain.Agent{ID: db.NewID(), OwnerID: actor.ID, Provider: conversation.Provider, ModelID: conversation.ModelID,
		Name: map[string]string{"en": "Warehouse"}, DefaultLocale: "en"}
	if _, err := pool.ExecContext(ctx, `INSERT INTO agents(id,owner_id,provider_id,name,name_key,model_id)
 VALUES($1,$2,$3,'{"en":"Warehouse"}','Warehouse',$4)`, agent.ID, actor.ID, agent.Provider, agent.ModelID); err != nil {
		t.Fatal(err)
	}
	s.WithAgents(&handbookTestAgent{item: agent})
	start := func(bindingID, event, mode string, test bool) (*TurnSubmission, error) {
		return s.StartIntegration(ctx, actor.ID, IntegrationTurnInput{TargetType: "agent", TargetID: agent.ID,
			Context: mode, EventID: event, Content: event, Name: "Warehouse", Kind: "schedule", BindingID: bindingID, Test: test})
	}
	submit := func(bindingID, event, mode string, test bool) *domain.Turn {
		t.Helper()
		out, err := start(bindingID, event, mode, test)
		if err != nil {
			t.Fatal(err)
		}
		return out.Turn
	}
	execute := func(queued *domain.Turn) string {
		t.Helper()
		turn, err := s.repo.ClaimTurn(ctx)
		if err != nil || turn == nil || turn.ID != queued.ID {
			t.Fatalf("claim %s: %+v %v", queued.ID, turn, err)
		}
		s.executeTurn(ctx, turn)
		detail, err := s.IntegrationRun(ctx, actor.ID, turn.ID)
		if err != nil || detail.Turn.Status != domain.TurnCompleted || len(detail.Output) != 1 {
			t.Fatalf("complete turn: %+v %v", detail, err)
		}
		select {
		case request := <-requests:
			return request
		default:
			t.Fatal("turn did not reach the model")
			return ""
		}
	}

	bindingID := db.NewID()
	first := submit(bindingID, "first scheduled batch", "continuous", false)
	if replay := submit(bindingID, "first scheduled batch", "continuous", false); replay.ID != first.ID {
		t.Fatal("retry created a duplicate turn")
	}
	if _, err := start(bindingID, "concurrent batch", "fresh", false); !errors.Is(err, ErrIntegrationBusy) {
		t.Fatalf("same trigger bypassed serialization via another conversation: %v", err)
	}
	execute(first)

	dry := submit(bindingID, "isolated test batch", "continuous", true)
	if dry.ConversationID == first.ConversationID || !dry.Source.Test {
		t.Fatal("test submitted into the production conversation")
	}
	if request := execute(dry); !strings.Contains(request, "Finished partition 2026-12-03.") {
		t.Fatal("test did not receive the settled conversation history")
	}
	second := submit(bindingID, "next scheduled batch", "continuous", false)
	if second.ConversationID != first.ConversationID {
		t.Fatal("continuous mode opened another production conversation")
	}
	if request := execute(second); !strings.Contains(request, "Finished partition 2026-12-03.") || strings.Contains(request, "isolated test batch") {
		t.Fatal("production did not continue its own history")
	}
	fresh := submit(bindingID, "fresh batch", "fresh", false)
	if fresh.ConversationID == first.ConversationID || strings.Contains(execute(fresh), "Finished partition 2026-12-03.") {
		t.Fatal("fresh mode inherited earlier context")
	}
	other := submit(db.NewID(), "other trigger batch", "continuous", false)
	if other.ConversationID == first.ConversationID || strings.Contains(execute(other), "Finished partition 2026-12-03.") {
		t.Fatal("distinct triggers sharing an Agent also shared their history")
	}
}
