package conversations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestWeComReminderExecutesInOriginalPrivateConversation(t *testing.T) {
	const (
		originalMessage = "稍后重新查一下华东库存。"
		originalAnswer  = "已记录。此前库存为 12。"
		reminderTask    = "重新查询华东库存并通知我。"
		finalAnswer     = "刚查到华东库存为 37。"
		queryTool       = "inventory_read"
		revokedTool     = "inventory_revoked"
		newTool         = "inventory_new"
		scheduleTool    = "schedule_reminder"
		sendTool        = "channel_send"
		replyTool       = "channel_reply"
	)
	type modelRequest struct {
		Messages []provider.ChatMessage
		Tools    []struct{ Function domain.ToolSpec }
	}
	requests := make(chan modelRequest, 8)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input modelRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Messages) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- input
		latest := input.Messages[len(input.Messages)-1]
		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case latest.Role == "user" && latest.Content == originalMessage:
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q}}]}`+"\n\n", originalAnswer)
		case latest.Role == "user" && latest.Content == reminderTask:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"让我更新库存。"}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"fresh_inventory","type":"function","function":{"name":"inventory_read","arguments":"{\"region\":\"华东\"}"}}]}}]}`+"\n\n")
		case latest.Role == "tool" && strings.Contains(latest.Content, `"quantity":37`):
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q}}]}`+"\n\n", finalAnswer)
		default:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"The model got unexpected input."}}]}`+"\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer model.Close()
	readRequest := func() modelRequest {
		t.Helper()
		select {
		case request := <-requests:
			return request
		default:
			t.Fatal("the turn did not reach the model")
			return modelRequest{}
		}
	}
	containsTool := func(request modelRequest, name string) bool {
		return slices.ContainsFunc(request.Tools, func(tool struct{ Function domain.ToolSpec }) bool {
			return tool.Function.Name == name
		})
	}
	ctx := context.Background()
	var pool *sql.DB
	svc, _, actor, seed := serviceTurnFixture(t, model.URL, func(_ *Service, conn *sql.DB) { pool = conn })
	agents := &handbookTestAgent{item: domain.Agent{ID: db.NewID(), OwnerID: actor.ID, Provider: seed.Provider,
		ModelID: seed.ModelID, Name: map[string]string{"en": "Inventory"}, DefaultLocale: "en", Tools: []string{queryTool, revokedTool}}}
	if _, err := pool.ExecContext(ctx, `INSERT INTO agents(id,owner_id,provider_id,name,name_key,model_id)
 VALUES($1,$2,$3,'{"en":"Inventory"}','Inventory',$4)`, agents.item.ID, actor.ID, seed.Provider, seed.ModelID); err != nil {
		t.Fatal(err)
	}
	svc.WithAgents(agents)
	neverCall := func(name string) tooling.Tool {
		return tooling.Define(name, "Not needed by this mock model.", func(context.Context, struct{}) (any, error) {
			t.Fatalf("unexpected call to %s", name)
			return nil, nil
		})
	}
	type inventoryInput struct {
		Region string `json:"region"`
	}
	var originalConversationID string
	queryCalls := 0
	query := tooling.Define(queryTool, "Read current inventory.", func(ctx context.Context, in inventoryInput) (any, error) {
		queryCalls++
		runtime, ok := tooling.RuntimeFrom(ctx)
		if !ok || !runtime.FreshData || !runtime.Unattended || runtime.ConversationID != originalConversationID ||
			runtime.AgentID != agents.item.ID || runtime.Actor == nil || runtime.Actor.ID != actor.ID || runtime.Locale != "zh" || in.Region != "华东" {
			t.Fatalf("unexpected reminder runtime %+v, input %+v", runtime, in)
		}
		return map[string]int{"quantity": 37}, nil
	})
	svc.WithTools(tooling.NewToolRegistry(harness.HarnessTools(),
		tooling.ProviderOf("data", "", query, neverCall(revokedTool), neverCall(newTool))).AlwaysVisible())
	outboundResolutions := 0
	svc.WithChannelTools(func(context.Context, *domain.User, *domain.Conversation, *domain.TurnSource) ([]tooling.Tool, error) {
		outboundResolutions++
		return []tooling.Tool{neverCall(sendTool)}, nil
	})
	connectorID, bindingID, reminderID := db.NewID(), db.NewID(), db.NewID()
	chatID := "private-recipient"
	inbound, err := svc.RunChannelInbound(ctx, actor, InboundTurnInput{
		ChannelKind: "wecom", ConnectorID: connectorID, ConnectorName: "Inventory bot", BindingID: bindingID,
		ChatType: "single", ChatID: chatID, SenderID: chatID, EventID: "original-event",
		AgentID: agents.item.ID, Content: originalMessage, Locale: "zh", ReplyWithAssistant: true,
		ChannelPrivate: true, SourcePeerKey: domain.WeComPeerKey("single", chatID),
	}, neverCall(scheduleTool), neverCall(replyTool))
	if err != nil || inbound.Turn.Status != domain.TurnCompleted || inbound.AssistantReply != originalAnswer {
		t.Fatalf("original WeCom turn %+v, %v", inbound, err)
	}
	originalConversationID = inbound.Turn.ConversationID
	conversation, err := svc.repo.GetConversation(ctx, originalConversationID)
	if err != nil || !conversation.ChannelPrivate {
		t.Fatalf("original WeCom conversation %+v, %v", conversation, err)
	}
	originalRequest := readRequest()
	for _, name := range []string{queryTool, revokedTool, scheduleTool, sendTool, replyTool} {
		if !containsTool(originalRequest, name) {
			t.Fatalf("original turn did not offer %s", name)
		}
	}
	agents.item.Tools = []string{queryTool, newTool}
	rechecked := 0
	svc.WithReminderAuthorization(func(_ context.Context, id, conversationID string) error {
		if id != reminderID {
			t.Fatalf("checked unexpected reminder %s", id)
		}
		if conversationID != originalConversationID {
			return httpx.ErrNotFound
		}
		rechecked++
		return nil
	})
	reminder := ReminderTurn{ID: reminderID, ConversationID: originalConversationID, Task: reminderTask, Locale: "zh"}
	wrongConversation := reminder
	wrongConversation.ConversationID = seed.ID
	if _, err := svc.SubmitReminder(ctx, wrongConversation); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("reminder accepted a different conversation: %v", err)
	}
	turnID, err := svc.SubmitReminder(ctx, reminder)
	if err != nil || turnID == "" || turnID == inbound.Turn.ID {
		t.Fatalf("submit reminder turn %s, %v", turnID, err)
	}
	assertReplay := func() {
		t.Helper()
		if id, err := svc.SubmitReminder(ctx, reminder); err != nil || id != turnID {
			t.Fatalf("same reminder returned turn %s, %v, want %s", id, err, turnID)
		}
	}
	assertReplay()
	if ready, err := svc.ReminderFinished(ctx, reminderID, turnID); err != nil || ready {
		t.Fatalf("queued reminder ready %v, err %v", ready, err)
	}
	turn, err := svc.repo.ClaimTurn(ctx)
	if err != nil || turn == nil || turn.ID != turnID || turn.ConversationID != originalConversationID ||
		turn.Source == nil || turn.Source.Kind != "reminder" || turn.Source.ReminderID != reminderID || turn.Source.PeerKey != "" {
		t.Fatalf("unexpected claimed reminder turn %+v, %v", turn, err)
	}
	rechecked = 0
	svc.executeTurn(ctx, turn)
	first, second := readRequest(), readRequest()
	firstLatest := first.Messages[len(first.Messages)-1]
	if firstLatest.Role != "user" || firstLatest.Content != reminderTask || !strings.Contains(first.Messages[0].Content, "using fresh queries") {
		t.Fatalf("unexpected reminder prompt %+v", first.Messages)
	}
	if !slices.ContainsFunc(first.Messages, func(message provider.ChatMessage) bool { return message.Content == originalAnswer }) {
		t.Fatal("reminder lost the preceding chat history")
	}
	for _, request := range []modelRequest{first, second} {
		if !containsTool(request, queryTool) {
			t.Fatal("reminder did not offer the current query tool")
		}
		for _, rejected := range []string{revokedTool, newTool, scheduleTool, sendTool, replyTool, "ask_user"} {
			if containsTool(request, rejected) || strings.Contains(request.Messages[0].Content, rejected) {
				t.Fatalf("reminder offered %s", rejected)
			}
		}
	}
	if queryCalls != 1 || rechecked != 1 || outboundResolutions != 1 {
		t.Fatalf("expected one fresh query and authorization recheck and no follow-up outbound resolution, got %d, %d, %d", queryCalls, rechecked, outboundResolutions)
	}
	if ready, err := svc.ReminderFinished(ctx, reminderID, turnID); err != nil || !ready {
		t.Fatalf("reminder complete %v, err %v", ready, err)
	}
	turn, err = svc.repo.GetTurn(ctx, turnID)
	if err != nil {
		t.Fatal(err)
	}
	if content, err := svc.ChannelFinalReply(ctx, turnID, turn.StepIndex); err != nil || content != finalAnswer {
		t.Fatalf("final conversation reply %q, err %v", content, err)
	}
	if _, err := svc.ReminderFinished(ctx, db.NewID(), turnID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("a different reminder accessed this result: %v", err)
	}
	if _, err := svc.IntegrationRun(ctx, actor.ID, turnID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("private reminder visible in run history: %v", err)
	}
	assertReplay()
	if next, err := svc.repo.ClaimTurn(ctx); err != nil || next != nil || len(requests) != 0 {
		t.Fatalf("reminder replay queued work: %+v, %v", next, err)
	}
}
func TestReminderQueuesInConversationWithoutChannelIdentity(t *testing.T) {
	ctx := context.Background()
	svc, _, actor, conversation := serviceTurnFixture(t, "http://127.0.0.1:1")
	id := db.NewID()
	svc.WithReminderAuthorization(func(_ context.Context, reminderID, conversationID string) error {
		if reminderID != id || conversationID != conversation.ID {
			return httpx.ErrForbidden
		}
		return nil
	})
	in := ReminderTurn{ID: id, ConversationID: conversation.ID, Task: "Check the count again.", Locale: "en"}
	queued, err := svc.SubmitReminder(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if repeated, err := svc.SubmitReminder(ctx, in); err != nil || repeated != queued {
		t.Fatalf("retry returned %s, %v; expected %s", repeated, err, queued)
	}
	turn, err := svc.repo.GetTurn(ctx, queued)
	if err != nil {
		t.Fatal(err)
	}
	if turn.ConversationID != conversation.ID || turn.ActorID != actor.ID ||
		turn.Source == nil || *turn.Source != (domain.TurnSource{Kind: "reminder", ReminderID: id}) {
		t.Fatalf("unexpected reminder turn %+v", turn)
	}
}
