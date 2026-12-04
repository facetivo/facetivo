package conversations

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestWorkbenchDialogueUsesDeclaredOutboundTools(t *testing.T) {
	const (
		preview = "Summarize the incident here for review."
		send    = "Post the incident summary to our WeCom incident room."
		content = "Incident resolved at 10:30."
	)
	type modelRequest struct {
		Messages []provider.ChatMessage
		Tools    []struct{ Function domain.ToolSpec }
	}
	requests := make(chan modelRequest, 8)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request modelRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- request
		w.Header().Set("Content-Type", "text/event-stream")
		last := request.Messages[len(request.Messages)-1]
		if last.Role == "user" && last.Content == send {
			arguments := fmt.Sprintf(`{"channelId":"incident","content":%q}`, content)
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_send","type":"function","function":{"name":"channel_send","arguments":%q}}]}}]}`+"\n\n", arguments)
		} else {
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q}}]}`+"\n\n", content)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer model.Close()

	ctx := context.Background()
	var pool *sql.DB
	s, _, actor, plain := serviceTurnFixture(t, model.URL, func(_ *Service, conn *sql.DB) { pool = conn })
	agent := domain.Agent{ID: db.NewID(), OwnerID: actor.ID, Provider: plain.Provider, ModelID: plain.ModelID,
		Name: map[string]string{"en": "Operations"}, DefaultLocale: "en", Tools: []string{}, Asks: true}
	if _, err := pool.ExecContext(ctx, `INSERT INTO agents(id,owner_id,provider_id,name,name_key,model_id)
 VALUES($1,$2,$3,'{"en":"Operations"}','Operations',$4)`, agent.ID, actor.ID, agent.Provider, agent.ModelID); err != nil {
		t.Fatal(err)
	}
	s.WithAgents(&handbookTestAgent{item: agent})
	create := func(title string) *domain.Conversation {
		t.Helper()
		thread, err := s.Create(ctx, actor, CreateConversationInput{AgentID: agent.ID, Title: title}, "en")
		if err != nil {
			t.Fatal(err)
		}
		return thread
	}
	incident, other := create("Incident"), create("Other conversation")
	if _, err := pool.ExecContext(ctx, `UPDATE conversations SET external_peer_key=$2 WHERE id=$1`, incident.ID, "fixed-peer"); err != nil {
		t.Fatal(err)
	}

	type sendInput struct {
		ChannelID string `json:"channelId"`
		Content   string `json:"content"`
	}
	var delivered []sendInput
	s.WithChannelTools(func(_ context.Context, who *domain.User, thread *domain.Conversation, source *domain.TurnSource) ([]tooling.Tool, error) {
		if who.ID != actor.ID || source != nil {
			return nil, fmt.Errorf("unexpected scope for a Workbench turn")
		}
		if thread.AgentID != agent.ID {
			return nil, nil
		}
		description := "Send to the Agent's status room when publishing a status report."
		if thread.ID == incident.ID {
			if !thread.ExternalThread {
				return nil, fmt.Errorf("expected the linked conversation")
			}
			description += " Use the incident room when publishing an incident summary."
		}
		return []tooling.Tool{tooling.Define("channel_send", description, func(ctx context.Context, args sendInput) (any, error) {
			runtime, ok := tooling.RuntimeFrom(ctx)
			if !ok || runtime.ConversationID != thread.ID || runtime.Actor == nil || runtime.Actor.ID != actor.ID {
				return nil, fmt.Errorf("delivery did not keep its conversation scope")
			}
			delivered = append(delivered, args)
			return map[string]bool{"delivered": true}, nil
		})}, nil
	})
	run := func(thread, key, prompt string) *IntegrationTurnDetail {
		t.Helper()
		submitted, err := s.SubmitTurn(ctx, actor, thread, SubmitTurnInput{ClientMessageID: key, Content: prompt}, "en")
		if err != nil {
			t.Fatal(err)
		}
		turn, err := s.repo.ClaimTurn(ctx)
		if err != nil || turn == nil || turn.ID != submitted.Turn.ID {
			t.Fatalf("claim dialog turn: %+v %v", turn, err)
		}
		s.executeTurn(ctx, turn)
		detail, err := s.IntegrationRun(ctx, actor.ID, turn.ID)
		if err != nil || detail.Turn.Status != domain.TurnCompleted || detail.Turn.Source != nil || detail.Input.Content != prompt {
			t.Fatalf("finish dialog turn: %+v %v", detail, err)
		}
		return detail
	}
	checkTools := func(request modelRequest, outbound, incident bool) {
		t.Helper()
		if slices.ContainsFunc(request.Tools, func(tool struct{ Function domain.ToolSpec }) bool {
			return tool.Function.Name == "channel_reply"
		}) {
			t.Fatal("ordinary dialogue was given a live inbound reply tool")
		}
		index := slices.IndexFunc(request.Tools, func(tool struct{ Function domain.ToolSpec }) bool {
			return tool.Function.Name == "channel_send"
		})
		if outbound != (index >= 0) {
			t.Fatalf("channel_send offered outside its scope: %+v", request.Tools)
		}
		if index >= 0 {
			desc := request.Tools[index].Function.Description
			if !strings.Contains(desc, "when publishing a status report") ||
				strings.Contains(desc, "when publishing an incident summary") != incident {
				t.Fatalf("wrong destination conditions: %q", desc)
			}
		}
	}

	ordinary := run(incident.ID, "preview", preview)
	if len(requests) != 1 || len(delivered) != 0 || len(ordinary.ToolCalls) != 0 {
		t.Fatal("an answer that did not call the tool caused delivery")
	}
	checkTools(<-requests, true, true)
	sent := run(incident.ID, "send", send)
	if len(requests) != 2 || !slices.Equal(delivered, []sendInput{{"incident", content}}) {
		t.Fatalf("expected one Agent-authored send: %+v", delivered)
	}
	checkTools(<-requests, true, true)
	<-requests
	if len(sent.Turn.ChannelTools) != 1 || sent.Turn.ChannelTools[0].Name != "channel_send" ||
		len(sent.ToolCalls) != 1 || sent.ToolCalls[0].Name != "channel_send" ||
		!strings.Contains(sent.ToolCalls[0].Arguments, content) || sent.ToolCalls[0].Status != domain.ToolOK {
		t.Fatalf("tool schema or execution not retained: %+v", sent)
	}

	run(other.ID, "preview", preview)
	checkTools(<-requests, true, false)
	run(plain.ID, "preview", preview)
	checkTools(<-requests, false, false)
}
