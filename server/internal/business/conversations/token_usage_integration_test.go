package conversations

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/analytics"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/business/titles"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
)

func TestTurnPostgresTokenUsageAcrossModelCalls(t *testing.T) {
	ctx := t.Context()
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Test conversation"}}],"usage":{"prompt_tokens":50,"completion_tokens":2}}

data: [DONE]

`)
	}))
	defer mock.Close()
	var insights *analytics.Service
	s, _, user, c := serviceTurnFixture(t, mock.URL, func(service *Service, db *sql.DB) {
		insights = analytics.New(analytics.NewRepo(db), nil)
		service.WithTitles(titles.New(titles.NewRepo(db), nil, service.providers))
	})
	if _, err := s.titles.Set(ctx, user, titles.TitleModel{ProviderID: c.Provider, ModelID: "title-model"}); err != nil {
		t.Fatal(err)
	}
	// A title costs tokens even if it happens to match the provisional title.
	s.replaceTitle(ctx, c.ID, user.ID, c.Title, "first question")
	if _, err := s.SubmitTurn(ctx, user, c.ID, SubmitTurnInput{ClientMessageID: "usage", Content: "check"}, "en"); err != nil {
		t.Fatal(err)
	}
	turn, err := s.repo.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	writer := store.WithTurnLease(ctx, turn)
	for i, kind := range []string{"mixed", "tool", "empty", "unreported"} {
		if err := s.repo.AdvanceTurn(writer, i+1); err != nil {
			t.Fatal(err)
		}
		client := stepClient{run: func(emit func(provider.Delta) error) (provider.StreamResult, error) {
			out := provider.StreamResult{Usage: domain.Usage{PromptTokens: 100, CompletionTokens: 10, CachedTokens: 40, CacheWriteTokens: 12}}
			switch kind {
			case "mixed":
				if err := emit(provider.Delta{Reasoning: "thought"}); err != nil {
					return out, err
				}
				return out, emit(provider.Delta{Text: "answer"})
			case "tool":
				out.ToolCalls = []domain.ToolCall{{Name: "tool_schema", Arguments: "{}"}}
			case "unreported":
				return provider.StreamResult{}, emit(provider.Delta{Text: "done"})
			}
			return out, nil
		}}
		msg, _, err := s.streamStep(writer, client, user, c, "system", provider.ChatOptions{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if kind == "mixed" {
			// A repeat delivery following an ambiguous commit must be idempotent.
			s.repo.RecordUnstoredUsage(writer, user.ID, c.ModelID, "reply", msg.ID, msg.Usage)
		}
	}
	// Both attempted summaries cost tokens. Only one is retained in history.
	for _, text := range []string{"ok", "A useful handover."} {
		p := testStep(4096, domain.Message{Role: domain.RoleUser, Seq: 1, Content: strings.Repeat("9", 3080)},
			domain.Message{Role: domain.RoleAssistant, Seq: 2, Content: "ok"}, domain.Message{Role: domain.RoleUser, Seq: 3, Content: "next"})
		p.conversation.ID = c.ID
		p.conversation.CreatedBy = user.ID
		client := stepClient{run: func(emit func(provider.Delta) error) (provider.StreamResult, error) {
			return provider.StreamResult{Usage: domain.Usage{PromptTokens: 3000, CompletionTokens: 12}}, emit(provider.Delta{Text: text})
		}}
		if err := s.compact(writer, client, p, inputLimit(4096, 0), 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.repo.FinishTurn(ctx, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	history, err := s.repo.Messages(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	var summaries int
	for _, m := range history {
		if m.ReplacesThrough > 0 {
			summaries++
		}
	}
	if summaries != 1 {
		t.Fatalf("expected one saved summary, got %d", summaries)
	}
	report, err := insights.TokenUsage(ctx, user, analytics.Window{
		From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Zone: "UTC", Actor: user.ID,
	}, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := analytics.TokenCounts{Requests: 6, PromptTokens: 6350, CompletionTokens: 56, TotalTokens: 6406,
		CachedTokens: 120, CacheWriteTokens: 36, SummaryTokens: 6024, TitleTokens: 52}
	if report.Totals != want || len(report.Items) != 3 || report.Items[2].ModelID != "title-model" {
		t.Fatalf("model calls were lost or counted twice: %+v", report)
	}
}
