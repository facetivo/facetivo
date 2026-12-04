package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
)

type briefReaderFunc func(context.Context, *domain.User, string, string) (*domain.Brief, error)

func (f briefReaderFunc) Published(ctx context.Context, actor *domain.User, group, id string) (*domain.Brief, error) {
	return f(ctx, actor, group, id)
}

func TestBriefsInRequestArePerMessageAndKeepPictureParts(t *testing.T) {
	reference := domain.BriefReference{ID: db.NewID(), Title: "July policy", Version: 2, Href: "/s/me/handbook/source?tab=briefs"}
	full := briefContextText([]domain.BriefEvidence{{BriefReference: reference, Body: "Complete fact body"}})
	history := []domain.Message{
		{ID: "past", Role: domain.RoleUser, Content: "Previous request", Briefs: []domain.BriefReference{reference}},
		{ID: "new", Role: domain.RoleUser, Content: "Newest request", Briefs: []domain.BriefReference{reference}},
	}
	picture := &provider.Image{Type: "image/png", Bytes: []byte("picture")}
	parts := map[string][]provider.Part{"new": {{Text: "Newest request"}, {Image: picture}}}
	messages := requestMessages("system", history, nil, parts, full)
	if messages[0].Content != "system" || !strings.Contains(messages[1].Content, reference.Href) || strings.Contains(messages[1].Content, "Complete fact body") {
		t.Fatalf("past fact or instructions changed: %+v", messages)
	}
	if len(messages[2].Parts) != 3 || messages[2].Parts[1].Image != picture || !strings.Contains(messages[2].Parts[2].Text, "Complete fact body") {
		t.Fatalf("full evidence or original image missing: %+v", messages[2])
	}
	if len(parts["new"]) != 2 || history[1].Content != "Newest request" {
		t.Fatal("model request construction changed the stored transcript")
	}
}

func TestBriefTurnPostgresPersistsCitationsAndChecksEligibility(t *testing.T) {
	requests := make(chan []provider.ChatMessage, 1)
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []provider.ChatMessage `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- input.Messages
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Verified answer\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer mock.Close()
	s, _, user, c := serviceTurnFixture(t, mock.URL)
	ctx := context.Background()
	briefID, otherID, hiddenID := db.NewID(), db.NewID(), db.NewID()
	const privateBody = "Scope is North only; exclude July 14–16."
	items := map[string]*domain.Brief{
		briefID: {ID: briefID, OwnerID: user.ID, Title: "Sales policy", Body: privateBody, Source: "Finance memo", Applicability: "North", Version: 1, Published: true},
		otherID: {ID: otherID, OwnerID: user.ID, Title: "Exemptions", Body: "Holiday adjustment", Version: 3, Published: true},
	}
	s.WithBriefs(briefReaderFunc(func(_ context.Context, actor *domain.User, group, id string) (*domain.Brief, error) {
		if actor.ID == user.ID && group == c.GroupID && items[id] != nil {
			return items[id], nil
		}
		return nil, httpx.ErrNotFound
	}))
	invalid := SubmitTurnInput{ClientMessageID: "hidden", Content: "Check this", BriefIDs: []string{hiddenID}}
	var validation *httpx.Error
	if _, err := s.SubmitTurn(ctx, user, c.ID, invalid, ""); !errors.As(err, &validation) || validation.Fields["briefIds"] == "" {
		t.Fatalf("unavailable evidence should be rejected: %v", err)
	}
	send := SubmitTurnInput{ClientMessageID: "briefs", Content: "What rules apply?", BriefIDs: []string{briefID, otherID}}
	accepted, err := s.SubmitTurn(ctx, user, c.ID, send, "")
	if err != nil {
		t.Fatal(err)
	}
	if !sameBriefIDs(accepted.Message.Briefs, send.BriefIDs) || accepted.Message.Content != send.Content {
		t.Fatalf("receipt lost references or changed the user message: %+v", accepted.Message)
	}
	snapshot, err := s.Snapshot(ctx, user, c.ID)
	if err != nil || len(snapshot.Items) != 1 || !slices.Equal(snapshot.Items[0].Briefs, accepted.Message.Briefs) {
		t.Fatalf("snapshot does not preserve ordered references: %+v %v", snapshot, err)
	}
	events, err := s.Events(ctx, user, c.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var projected bool
	for _, event := range events {
		var item domain.ConversationEvent
		if err := json.Unmarshal(event.Data, &item); err != nil {
			t.Fatal(err)
		}
		if item.Message != nil && item.Message.ID == accepted.Message.ID {
			projected = sameBriefIDs(item.Message.Briefs, send.BriefIDs)
		}
		if strings.Contains(string(event.Data), privateBody) {
			t.Fatal("private evidence leaked to the durable event stream")
		}
	}
	if !projected {
		t.Fatal("the durable event stream did not carry the ordered references")
	}
	items[briefID].Version, items[briefID].Body = 2, "New body"
	text, err := s.currentBriefContext(ctx, user, c, snapshot.Items)
	if err != nil || !strings.Contains(text, privateBody) || !strings.Contains(text, "Holiday adjustment") || strings.Contains(text, "New body") {
		t.Fatalf("expected full evidence as selected, got %q %v", text, err)
	}
	turn, err := s.repo.ClaimTurn(ctx)
	if err != nil || turn == nil || turn.ID != accepted.Turn.ID {
		t.Fatalf("claim: %+v %v", turn, err)
	}
	s.executeTurn(ctx, turn)
	select {
	case payload := <-requests:
		if len(payload) != 2 || strings.Contains(payload[0].Content, privateBody) || !strings.Contains(payload[1].Content, send.Content) || !strings.Contains(payload[1].Content, privateBody) || !strings.Contains(payload[1].Content, "Holiday adjustment") {
			t.Fatalf("executor should send the whole published briefs along with the current user message: %+v", payload)
		}
	default:
		t.Fatal("the executor did not send the evidence to the model")
	}
	settled, err := s.repo.GetTurn(ctx, turn.ID)
	if err != nil || settled.Status != domain.TurnCompleted {
		t.Fatalf("brief-backed turn did not complete: %+v %v", settled, err)
	}
	delete(items, briefID)
	text, err = s.currentBriefContext(ctx, user, c, snapshot.Items)
	if err != nil || strings.Contains(text, privateBody) || !strings.Contains(text, "unavailable") || !strings.Contains(text, "Holiday adjustment") {
		t.Fatalf("expected a marker for removed evidence with the remaining body intact, got %q %v", text, err)
	}
	retry, err := s.SubmitTurn(ctx, user, c.ID, send, "")
	if err != nil || accepted.Turn.ID != retry.Turn.ID || !slices.Equal(accepted.Message.Briefs, retry.Message.Briefs) {
		t.Fatalf("idempotent retry should retain its original receipt: %+v %v", retry, err)
	}
	send.BriefIDs = []string{otherID, briefID}
	if _, err := s.SubmitTurn(ctx, user, c.ID, send, ""); !errors.As(err, &validation) || validation.Status != 409 {
		t.Fatalf("changing attachment order on a retry should conflict, got %v", err)
	}
	shared, err := s.publishItems(ctx, c.ID, snapshot.Items, true)
	if err != nil || len(shared) != 1 || shared[0].Content != send.Content {
		t.Fatalf("sharing user text should leave private citation material out: %+v %v", shared, err)
	}
	call, err := s.repo.RecordToolCall(ctx, c.ID, briefReadTool, `{"id":"`+otherID+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.FinishToolCall(ctx, call.ID, `{"body":"Private brief"}`, domain.ToolOK, ""); err != nil {
		t.Fatal(err)
	}
	messages, err := s.repo.Messages(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	shared, err = s.publishItems(ctx, c.ID, messages, true)
	if err != nil || len(shared) != 2 || shared[0].Content != send.Content || shared[1].Content != "Verified answer" {
		t.Fatalf("sharing with tools enabled should leave the raw brief result out: %+v %v", shared, err)
	}
}
