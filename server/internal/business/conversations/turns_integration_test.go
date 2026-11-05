package conversations

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/providers"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
)

func serviceTurnFixture(t *testing.T, baseURL string) (*Service, *accounts.Repo, *domain.User, *domain.Conversation) {
	t.Helper()
	dsn := os.Getenv("TURN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set TURN_TEST_DATABASE_URL to run executor integration tests")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Scheme == "" || (strings.TrimPrefix(parsed.Path, "/") != "facetivo_turn_hardening" && !strings.Contains(parsed.Path, "_test_")) {
		t.Fatal("Integration tests require an isolated test database")
	}
	ctx := context.Background()
	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil {
		t.Fatal(err)
	}
	key := hex.EncodeToString(token[:])
	root, err := db.Open(ctx, dsn, 1)
	if err != nil {
		t.Fatal(err)
	}
	schema := "executor_test_" + key
	if _, err := root.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		root.Close()
		t.Fatal(err)
	}
	root.Close()
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	dsn = parsed.String()
	if err := db.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(ctx, dsn, 12)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	accountsRepo := accounts.NewRepo(conn)
	repo := NewRepo(conn)
	user, err := accountsRepo.Create(ctx, accounts.CreateParams{Username: "worker-" + key, Name: "Test worker", Role: domain.RoleOwner, Status: domain.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	providerRepo := providers.NewRepo(conn)
	p, err := providerRepo.CreateProvider(ctx, providers.Write{Slug: "worker-" + key, Name: "Test provider", Kind: domain.ProviderOpenAI, BaseURL: baseURL, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := repo.CreateConversation(ctx, user.ID, ConversationWrite{Title: "Test conversation", ProviderID: p.ID, ModelID: "mock", Asks: true})
	if err != nil {
		t.Fatal(err)
	}
	users := accounts.NewUserService(accountsRepo, "", true)
	providerService := providers.NewService(providerRepo, accountsRepo, nil)
	return New(repo, providerService, NewToolRegistry(HarnessTools()), users), accountsRepo, user, conversation
}

type stepClient struct {
	provider.Client
	run func(func(provider.Delta) error) (provider.StreamResult, error)
}

func (c stepClient) Stream(_ context.Context, _ string, _ []provider.ChatMessage, _ provider.ChatOptions, emit func(provider.Delta) error) (provider.StreamResult, error) {
	return c.run(emit)
}

func TestTurnPostgresReasoningFlushAndPrivateSignature(t *testing.T) {
	s, _, user, c := serviceTurnFixture(t, "http://127.0.0.1:1")
	ctx := context.Background()
	submitted, err := s.SubmitTurn(ctx, user, c.ID, SubmitTurnInput{ClientMessageID: "reasoning", Content: "Run the test"}, "zh")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.repo.ClaimTurn(ctx)
	if err != nil || turn == nil || turn.ID != submitted.Turn.ID {
		t.Fatalf("claim: %+v %v", turn, err)
	}
	writer := WithTurnLease(ctx, turn)
	if err := s.repo.AdvanceTurn(writer, 1); err != nil {
		t.Fatal(err)
	}
	client := stepClient{run: func(emit func(provider.Delta) error) (provider.StreamResult, error) {
		if err := emit(provider.Delta{Reasoning: "Brief reasoning"}); err != nil {
			return provider.StreamResult{}, err
		}
		if err := emit(provider.Delta{Text: "Brief answer"}); err != nil {
			return provider.StreamResult{}, err
		}
		return provider.StreamResult{Text: "Brief answer", Reasoning: "Brief reasoning", ReasoningSignature: "private-signature"}, nil
	}}
	_, _, err = s.streamStep(writer, client, c, "system", nil, provider.ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	history, err := s.repo.MessageHistory(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 3 || history[1].Role != domain.RoleReasoning || history[1].Content != "Brief reasoning" || history[2].Content != "Brief answer" || history[1].ReasoningSignature != "private-signature" {
		t.Fatalf("role switch lost buffered content or signature: %+v", history)
	}
	snapshot, err := s.Snapshot(ctx, user, c.ID)
	if err != nil || snapshot.Items[1].ReasoningSignature != "" {
		t.Fatal("snapshot leaked a signature", err)
	}
	if err := s.repo.FinishTurn(ctx, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
}

func TestTurnPostgresReasoningTailAndCancellationKeepOutput(t *testing.T) {
	s, _, user, c := serviceTurnFixture(t, "http://127.0.0.1:1")
	ctx := context.Background()
	if _, err := s.SubmitTurn(ctx, user, c.ID, SubmitTurnInput{ClientMessageID: "cancel", Content: "Run the test"}, "zh"); err != nil {
		t.Fatal(err)
	}
	turn, err := s.repo.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	writer := WithTurnLease(ctx, turn)
	if err := s.repo.AdvanceTurn(writer, 1); err != nil {
		t.Fatal(err)
	}
	client := stepClient{run: func(emit func(provider.Delta) error) (provider.StreamResult, error) {
		if err := emit(provider.Delta{Reasoning: "Reasoning-only tail"}); err != nil {
			return provider.StreamResult{}, err
		}
		if _, err := s.CancelTurn(ctx, user, turn.ID); err != nil {
			return provider.StreamResult{}, err
		}
		return provider.StreamResult{Reasoning: "Reasoning-only tail", ReasoningSignature: "private"}, nil
	}}
	_, _, err = s.streamStep(writer, client, c, "system", nil, provider.ChatOptions{})
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("cancellation was not propagated: %v", err)
	}
	if err := s.repo.FinishTurn(ctx, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.Snapshot(ctx, user, c.ID)
	if err != nil || len(snapshot.Items) != 2 || snapshot.Items[1].Content != "Reasoning-only tail" || snapshot.Items[1].Status != domain.MessagePartial || snapshot.Turn.Status != domain.TurnCancelled {
		t.Fatalf("cancellation lost the reasoning tail: %+v %v", snapshot, err)
	}
}

func TestTurnPostgresExecutorOutlivesSubmitContext(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"First \"}}]}\n\n")
		w.(http.Flusher).Flush()
		started <- struct{}{}
		select {
		case <-r.Context().Done():
			return
		case <-release:
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"last\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer mock.Close()
	s, _, user, c := serviceTurnFixture(t, mock.URL)
	request, disconnect := context.WithCancel(context.Background())
	submitted, err := s.SubmitTurn(request, user, c.ID, SubmitTurnInput{ClientMessageID: "detached", Content: "Run the test"}, "zh")
	if err != nil {
		t.Fatal(err)
	}
	disconnect()
	process, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.RunExecutor(process) }()
	defer func() { stop(); <-done }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("executor did not claim the turn")
	}
	close(release)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("background turn did not finish")
		case <-ticker.C:
			turn, err := s.repo.GetTurn(context.Background(), submitted.Turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			if turn.Status == domain.TurnCompleted {
				snapshot, err := s.Snapshot(context.Background(), user, c.ID)
				if err != nil || snapshot.Items[len(snapshot.Items)-1].Content != "First last" {
					t.Fatalf("HTTP disconnect lost the result: %+v %v", snapshot, err)
				}
				return
			}
			if turn.Status == domain.TurnFailed || turn.Status == domain.TurnInterrupted {
				t.Fatalf("execution failed: %+v", turn)
			}
		}
	}
}

func TestTurnPostgresUnattendedReply(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Bot answer\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer mock.Close()
	s, _, user, conversation := serviceTurnFixture(t, mock.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.DisableAsks(ctx, user, conversation.ID); err != nil {
		t.Fatal(err)
	}
	process, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.RunExecutor(process) }()
	defer func() { stop(); <-done }()
	answer, err := s.RunUnattended(ctx, user, conversation.ID, "Hello", "zh")
	if err != nil || answer != "Bot answer" {
		t.Fatalf("unattended reply = %q, error = %v", answer, err)
	}
}
