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

	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestInboundTurnExposesItsReplyAndDeclaredDestinationsAndDoesNotResendOnReplay(t *testing.T) {
	type modelRequest struct {
		Messages []provider.ChatMessage
		Tools    []struct{ Function domain.ToolSpec }
	}
	requests := make(chan modelRequest, 8)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input modelRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- input
		lastMessage := input.Messages[len(input.Messages)-1]
		if lastMessage.Role == "user" && lastMessage.Content == "Fail this request." {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		firstAutomaticStep := lastMessage.Role == "user" &&
			(lastMessage.Content == "Look up a tool first." || lastMessage.Content == "Look up a tool without answering.")
		emptyFinalStep := lastMessage.Role == "tool" && slices.ContainsFunc(input.Messages, func(m provider.ChatMessage) bool {
			return m.Role == "user" && m.Content == "Look up a tool without answering."
		})
		switch {
		case lastMessage.Role == "user" && lastMessage.Content == "Stream a final reply.":
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Provisional text."}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_final","type":"function","function":{"name":"begin_final_answer","arguments":"{}"}}]}}]}`+"\n\n")
		case lastMessage.Role == "tool" && len(input.Tools) == 1 && input.Tools[0].Function.Name == beginFinalAnswer:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"First "}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning_content":"Private reasoning."}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"and last."}}]}`+"\n\n")
		case lastMessage.Role == "user" && lastMessage.Content == "Send a short status.":
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_reply","type":"function","function":{"name":"channel_reply","arguments":"{\"content\":\"Delivery complete.\"}"}}]}}]}`+"\n\n")
		case firstAutomaticStep:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"I will look it up."}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_schema","type":"function","function":{"name":"tool_schema","arguments":"{\"name\":\"channel_send\"}"}}]}}]}`+"\n\n")
		case emptyFinalStep:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning_content":"Private reasoning with no answer."}}]}`+"\n\n")
		default:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Internal assistant text."}}]}`+"\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer model.Close()

	ctx := context.Background()
	var pool *sql.DB
	s, _, user, seed := serviceTurnFixture(t, model.URL, func(s *Service, conn *sql.DB) {
		pool = conn
		s.WithSpaces(groups.New(groups.NewRepo(conn), s.users, nil))
	})
	agent := domain.Agent{ID: db.NewID(), OwnerID: user.ID, Provider: seed.Provider, ModelID: seed.ModelID,
		Name: map[string]string{"en": "Dispatch"}, DefaultLocale: "en", Tools: []string{}, Asks: true}
	if _, err := pool.ExecContext(ctx, `INSERT INTO agents (id, owner_id, provider_id, name, name_key, model_id)
 VALUES ($1, $2, $3, '{"en":"Dispatch"}', 'Dispatch', $4)`, agent.ID, user.ID, seed.Provider, seed.ModelID); err != nil {
		t.Fatal(err)
	}
	s.WithAgents(&handbookTestAgent{item: agent}).WithChannelTools(func(_ context.Context, _ *domain.User, thread *domain.Conversation, source *domain.TurnSource) ([]tooling.Tool, error) {
		if source == nil || source.Kind != "test-chat" || thread.AgentID != agent.ID {
			return nil, nil
		}
		return []tooling.Tool{tooling.Define("channel_send", "Send published summaries to the declared status channel.", func(context.Context, struct{}) (any, error) {
			return nil, errors.New("the model should reply through the callback")
		})}, nil
	})
	var delivered []string
	reply := tooling.Define("channel_reply", "Respond in the current conversation.", func(_ context.Context, in struct {
		Content string `json:"content"`
	}) (any, error) {
		delivered = append(delivered, in.Content)
		return map[string]bool{"sent": true}, nil
	})
	in := InboundTurnInput{ConnectorID: db.NewID(), ConnectorName: "Ops bot", ChannelKind: "test-chat", ChannelPrivate: true,
		ChatType: "group", ChatID: "private-chat-id", SenderID: "private-sender-id", AgentID: agent.ID,
		EventID: "event-one", Content: "Send a short status.", Context: "external"}
	setRouteKeys := func(in *InboundTurnInput) {
		in.SourcePeerKey = externalKey(in.ChannelKind, in.ChatType, in.ChatID)
		in.ConversationKey = externalKey(user.ID, in.AgentID, in.ChannelKind, in.ConnectorID, in.ChatType, in.ChatID)
	}
	setRouteKeys(&in)
	for range cap(s.executorSlots) {
		s.executorSlots <- struct{}{}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.RunInbound(cancelled, user, in, reply); err != context.Canceled {
		t.Fatalf("cancelled inbound should leave the shared worker queue: %v", err)
	}
	if len(s.executorSlots) != cap(s.executorSlots) {
		t.Fatal("cancelled inbound consumed another worker's slot")
	}
	for range cap(s.executorSlots) {
		<-s.executorSlots
	}
	if err := s.RunInbound(ctx, user, in, reply); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 {
		t.Fatalf("want a tool call followed by its result, got %d requests", len(requests))
	}
	original := <-requests
	if !strings.Contains(original.Messages[0].Content, "channel_reply — Respond in the current conversation.") {
		t.Fatal("system prompt did not include the reply tool instructions")
	}
	if !slices.ContainsFunc(original.Tools, func(tool struct{ Function domain.ToolSpec }) bool { return tool.Function.Name == "channel_reply" }) {
		t.Fatalf("model request did not include the reply tool: %+v", original.Tools)
	}
	if !slices.ContainsFunc(original.Tools, func(tool struct{ Function domain.ToolSpec }) bool {
		return tool.Function.Name == "channel_send" && strings.Contains(tool.Function.Description, "published summaries")
	}) {
		t.Fatal("external turn missed its configured outbound capability")
	}
	for _, tool := range original.Tools {
		if tool.Function.Name == "ask_user" {
			t.Fatalf("external model received an unrelated capability: %+v", tool.Function)
		}
	}
	body, _ := json.Marshal(original)
	if got := original.Messages[len(original.Messages)-1].Content; got != in.Content ||
		strings.Contains(string(body), in.ConnectorID) || strings.Contains(string(body), in.ChatID) || strings.Contains(string(body), in.SenderID) {
		t.Fatalf("inbound source was inserted into the model request: %s", body)
	}
	<-requests
	if !slices.Equal(delivered, []string{"Delivery complete."}) {
		t.Fatalf("delivery included content other than the tool argument: %v", delivered)
	}
	items, _, err := s.List(ctx, user, "", "", "", "", 10)
	if err != nil || len(items) != 1 || items[0].ID != seed.ID {
		t.Fatalf("private channel conversation leaked into Workbench history: %v %v", items, err)
	}
	external, err := s.repo.ExternalConversation(ctx, user.ID, in.ConversationKey)
	if err != nil || !external.ChannelPrivate {
		t.Fatalf("channel conversation was not kept private: %+v %v", external, err)
	}
	if _, err := s.Snapshot(ctx, user, external.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("Workbench could load a private transcript: %v", err)
	}
	turn, err := s.repo.LatestTurn(ctx, external.ID)
	if err != nil || turn.Status != domain.TurnCompleted || turn.Source == nil ||
		turn.Source.ChannelName != in.ConnectorName || turn.Source.ConnectorID != in.ConnectorID || turn.Source.PeerKey != in.SourcePeerKey {
		t.Fatalf("expected a completed private turn: %+v %v", turn, err)
	}
	if _, err := s.IntegrationRun(ctx, user.ID, turn.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("private turn could be loaded through run history: %v", err)
	}
	if err := s.RunInbound(ctx, user, in, reply); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 0 || len(delivered) != 1 {
		t.Fatal("replayed event triggered another model call or send")
	}
	in.EventID, in.Content = "event-two", "引用的企业微信消息\n\n> 原消息\n\nKeep this internal."
	if err := s.RunInbound(ctx, user, in, reply); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || len(delivered) != 1 {
		t.Fatal("assistant message with no tool call was sent")
	}
	next := <-requests
	if got := next.Messages[len(next.Messages)-1]; got.Role != "user" || got.Content != in.Content {
		t.Fatalf("the quote was not preserved in the model input: %+v", got)
	}
	if !slices.ContainsFunc(next.Messages, func(m provider.ChatMessage) bool { return m.Content == "Send a short status." }) {
		t.Fatal("sender did not continue its existing thread")
	}
	in.EventID, in.SenderID = "event-three", "other-group-member"
	if err := s.RunInbound(ctx, user, in, reply); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 {
		t.Fatal("new sender did not reach the model")
	}
	if request := <-requests; !slices.ContainsFunc(request.Messages, func(m provider.ChatMessage) bool { return m.Content == "Send a short status." }) {
		t.Fatal("a second sender in the same group did not inherit the group conversation")
	}
	read := func(eventID, context, chatType, chatID, sender string) string {
		t.Helper()
		if chatType == "single" {
			chatID = sender
		}
		in.EventID, in.Context, in.ChatType, in.ChatID, in.SenderID = eventID, context, chatType, chatID, sender
		setRouteKeys(&in)
		result, err := s.RunChannelInbound(ctx, user, in, reply)
		if err != nil || result.Turn.Status != domain.TurnCompleted {
			t.Fatalf("inbound %q: %+v %v", eventID, result, err)
		}
		<-requests
		return result.Turn.ConversationID
	}
	if read("another-group", "external", "group", "another-room", in.SenderID) == external.ID {
		t.Fatal("separate groups shared a thread")
	}
	direct := read("direct-1", "external", "single", "", "person-a")
	if read("direct-2", "external", "single", "", "person-a") != direct ||
		read("direct-3", "external", "single", "", "person-b") == direct {
		t.Fatal("private chats are not isolated by sending user")
	}
	fresh := read("new-1", "", "single", "", "person-a")
	if fresh == direct || read("new-2", "fresh", "single", "", "person-a") == fresh {
		t.Fatal("fresh messages reused a conversation")
	}
	invalid := in
	invalid.AgentID, invalid.ConversationID, invalid.Context = "", seed.ID, "fixed"
	if _, err := s.RunChannelInbound(ctx, user, invalid, reply); err == nil {
		t.Fatal("private channel accepted an existing Workbench conversation as target")
	}
	in.ReplyWithAssistant = true
	in.EventID, in.Content = "automatic-final", "Look up a tool first."
	result, err := s.RunChannelInbound(ctx, user, in)
	if err != nil || result.Turn.Status != domain.TurnCompleted || result.AssistantReply != "Internal assistant text." || len(requests) != 2 {
		t.Fatalf("want only the final answered step: %+v %v, %d model requests", result, err, len(requests))
	}
	for range 2 {
		req := <-requests
		if strings.Contains(req.Messages[0].Content, "channel_reply") ||
			slices.ContainsFunc(req.Tools, func(tool struct{ Function domain.ToolSpec }) bool { return tool.Function.Name == "channel_reply" }) {
			t.Fatal("automatic mode exposed the explicit reply tool")
		}
	}
	result, err = s.RunChannelInbound(ctx, user, in)
	if err != nil || result.AssistantReply != "" || len(requests) != 0 {
		t.Fatalf("duplicate event produced another reply: %+v %v", result, err)
	}
	in.EventID, in.Content = "automatic-empty", "Look up a tool without answering."
	result, err = s.RunChannelInbound(ctx, user, in)
	if err != nil || result.Turn.Status != domain.TurnCompleted || result.AssistantReply != "" || len(requests) != 2 {
		t.Fatalf("empty final step produced a reply: %+v %v", result, err)
	}
	<-requests
	<-requests
	in.EventID, in.Content = "automatic-failed", "Fail this request."
	result, err = s.RunChannelInbound(ctx, user, in)
	if err != nil || result.Turn.Status != domain.TurnFailed || result.AssistantReply != "" {
		t.Fatalf("failed turn produced a reply: %+v %v", result, err)
	}
	<-requests
	in.EventID, in.Content = "automatic-stream", "Stream a final reply."
	var started int
	var deltas []string
	in.OnAccepted = func() { started++ }
	in.OnAnswerDelta = func(text string) { deltas = append(deltas, text) }
	result, err = s.RunChannelInbound(ctx, user, in)
	if err != nil || result.Turn.Status != domain.TurnCompleted || result.AssistantReply != "First and last." ||
		started != 1 || !slices.Equal(deltas, []string{"First ", "and last."}) || len(requests) != 2 {
		t.Fatalf("streamed only the final answer: %+v %v, started %d, streamed %q, model requests %d",
			result, err, started, deltas, len(requests))
	}
	<-requests
	finalRequest := <-requests
	if len(finalRequest.Tools) != 1 || finalRequest.Tools[0].Function.Name != beginFinalAnswer {
		t.Fatalf("final answer step had other tools: %+v", finalRequest.Tools)
	}
	result, err = s.RunChannelInbound(ctx, user, in)
	if err != nil || result.AssistantReply != "" || started != 1 || len(requests) != 0 {
		t.Fatalf("duplicate started a stream: %+v %v", result, err)
	}
	in.EventID, in.Content, in.Test = "automatic-test", "Test the trigger.", true
	result, err = s.RunChannelInbound(ctx, user, in)
	if err != nil || result.Turn.Status != domain.TurnCompleted || result.AssistantReply != "" || started != 1 {
		t.Fatalf("manual test produced a live reply: %+v %v", result, err)
	}
}
