package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

func TestTurnPostgresContextKeepsOnlyActiveMessagesAndPrivatePreviews(t *testing.T) {
	repo, cid, uid := turnTestStore(t)
	ctx := t.Context()
	first := mustTurn(t, repo, cid, uid, "original")
	turn, err := repo.ClaimTurn(ctx)
	if err != nil || turn == nil || turn.ID != first.ID {
		t.Fatal(err)
	}
	writer := WithTurnLease(ctx, turn)
	if err := repo.AdvanceTurn(writer, 1); err != nil {
		t.Fatal(err)
	}
	private := "private-binding"
	payload := `{"columns":["id"],"rows":[[12],[35]]}`
	ask, err := repo.RecordToolCall(writer, cid, "dataset_ask", `{"sql":"select id from sales"}`)
	if err != nil {
		t.Fatal(err)
	}
	view := ResultContext{Binding: private}
	messageID := view.MessageID()
	preview := `{"messageId":"` + messageID + `","columns":["id"],"rows":[[12]],"omittedRows":1}`
	view.Preview = preview
	if err := repo.FinishToolResult(writer, ask.ID, payload, domain.ToolOK, "", view); err != nil {
		t.Fatal(err)
	}
	h, err := repo.RequestHistory(ctx, cid)
	if err != nil || len(h.Messages) != 3 || h.Messages[2].Content != preview || h.Calls[ask.ID][0].Arguments != ask.Arguments {
		t.Fatalf("history: %+v %v", h, err)
	}
	all, err := repo.Messages(ctx, cid)
	if err != nil || len(all) != 3 || all[2].Content != payload || all[2].ID != messageID || messageID == ask.ID {
		t.Fatal("transcript lost original rows", err)
	}
	events, err := repo.ConversationEvents(ctx, cid, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if strings.Contains(string(event.Data), private) || strings.Contains(string(event.Data), "omittedRows") {
			t.Fatal("internal metadata on stream")
		}
	}
	args, key, body, err := repo.QueryResultMessage(ctx, uid, cid, messageID)
	if err != nil || args != ask.Arguments || key != private || body != payload {
		t.Fatal("authorized query message unavailable", err)
	}
	for _, ids := range [][3]string{{platformdb.NewID(), cid, messageID}, {uid, platformdb.NewID(), messageID}, {uid, cid, ask.ID}, {uid, cid, first.UserMessageID}} {
		if _, _, data, e := repo.QueryResultMessage(ctx, ids[0], ids[1], ids[2]); !errors.Is(e, platformdb.ErrNotFound) || data != "" {
			t.Fatalf("unexpected message access: %v", e)
		}
	}
	if err := repo.AdvanceTurn(writer, 2); err != nil {
		t.Fatal(err)
	}
	thought, err := repo.OpenSegment(writer, cid, domain.RoleReasoning)
	if err != nil {
		t.Fatal(err)
	}
	providerID := platformdb.NewID()
	if _, err := repo.CompactMessage(writer, thought.ID, Compact{Content: "reasoning", PromptEstimate: 2300, ProviderID: providerID, Usage: domain.Usage{PromptTokens: 2200}, Status: domain.MessageComplete}, thought.Version); err != nil {
		t.Fatal(err)
	}
	latest, err := repo.RecordToolCall(writer, cid, "other", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishToolCall(writer, latest.ID, "latest", domain.ToolOK, ""); err != nil {
		t.Fatal(err)
	}
	c := &domain.Conversation{ID: cid, Provider: providerID, ModelID: "mock"}
	if _, err := repo.Summarise(writer, platformdb.NewID(), c, h.Messages[2].Seq, "mid-turn handoff", domain.Usage{PromptTokens: 999}); err != nil {
		t.Fatal(err)
	}
	h, err = repo.RequestHistory(ctx, cid)
	if err != nil || len(h.Messages) != 5 || h.Messages[0].Content != "mid-turn handoff" || h.Messages[1].ID != first.UserMessageID || h.Messages[2].ID != thought.ID || h.Messages[4].ToolCallID != latest.ID || len(h.Calls) != 1 || h.Calls[latest.ID] == nil {
		t.Fatalf("mid-turn cutoff: %+v %v", h, err)
	}
	if h.Calibration.ProviderID != providerID || h.Calibration.Tokens != 2200 || h.Calibration.Estimated != 2300 {
		t.Fatalf("calibration from wrong step %+v", h.Calibration)
	}
	if _, n, err := repo.ResidentTools(ctx, cid, 8); err != nil || n != 1 {
		t.Fatalf("summary advanced residency %d %v", n, err)
	}
	if err := repo.FinishTurn(writer, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	next := mustTurn(t, repo, cid, uid, "followup")
	h, err = repo.RequestHistory(ctx, cid)
	if err != nil || len(h.Messages) != 5 || h.Messages[2].ID != latest.ID || h.Messages[4].ID != next.UserMessageID || h.Calibration.Tokens != 2200 {
		t.Fatalf("followup: %+v %v", h, err)
	}
	turn, err = repo.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	writer = WithTurnLease(ctx, turn)
	through := h.Messages[3].Seq
	if _, err := repo.Summarise(writer, platformdb.NewID(), c, through, "second handoff", domain.Usage{}); err != nil {
		t.Fatal(err)
	}
	h, err = repo.RequestHistory(ctx, cid)
	if err != nil || len(h.Messages) != 2 || h.Messages[0].Content != "second handoff" || h.Messages[1].ID != next.UserMessageID || len(h.Calls) != 0 {
		t.Fatalf("second cut %+v %v", h, err)
	}
	refs, err := repo.RecentPreviews(ctx, cid, through)
	if err != nil || len(refs) != 1 || refs[0] != preview {
		t.Fatalf("lost locator at second cut %v %v", refs, err)
	}
	if _, _, data, err := repo.QueryResultMessage(ctx, uid, cid, messageID); err != nil || data != payload {
		t.Fatal("lost original query message at second cut", err)
	}
	if err := repo.FinishTurn(writer, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
}
