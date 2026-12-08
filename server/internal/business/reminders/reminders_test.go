package reminders

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func reminderTestPool(t *testing.T) *sql.DB {
	t.Helper()
	base := os.Getenv("INTEGRATION_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set INTEGRATION_TEST_DATABASE_URL to run reminders PostgreSQL regression")
	}
	dsn, err := url.Parse(base)
	if err != nil || !strings.Contains(dsn.Path, "_test_") {
		t.Fatal("test requires an isolated database")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, base, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	schema := "reminder_test_" + strings.ReplaceAll(db.NewID(), "-", "")
	if _, err := pool.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`) })
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	if err := db.Migrate(ctx, dsn.String()); err != nil {
		t.Fatal(err)
	}
	tenant, err := db.Open(ctx, dsn.String(), 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenant.Close() })
	return tenant
}

func reminderFixture(t *testing.T) (*sql.DB, *store.Repo, *domain.Turn, Reminder) {
	t.Helper()
	pool := reminderTestPool(t)
	ctx := context.Background()
	actor, err := accounts.NewRepo(pool).Create(ctx, accounts.CreateParams{
		Username: "reminder", Name: "Reminder", Role: domain.RoleOwner, Status: domain.StatusActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	provider := db.NewID()
	reminder := Reminder{ConversationID: db.NewID(), Task: "Report the new total", DueAt: time.Now().Add(time.Hour).Truncate(time.Second)}
	exec := reminderTestExec(t, pool)
	exec(`INSERT INTO providers(id,slug,name,base_url) VALUES($1,'reminders','Test provider','http://127.0.0.1:1')`, provider)
	exec(`INSERT INTO conversations(id,created_by,provider_id,title,model_id) VALUES($1,$2,$3,'Conversation','test')`,
		reminder.ConversationID, actor.ID, provider)

	repo := store.NewRepo(pool)
	if _, _, err := repo.SubmitTurn(ctx, reminder.ConversationID, actor.ID, "reminder-fixture", "Remind me afterwards.", "zh", nil); err != nil {
		t.Fatal(err)
	}
	origin, err := repo.ClaimTurn(ctx)
	if err != nil || origin == nil {
		t.Fatalf("claim origin turn: %+v %v", origin, err)
	}
	reminder.OriginTurnID = origin.ID
	call, err := repo.RecordToolCall(store.WithTurnLease(ctx, origin), reminder.ConversationID, "fixture_schedule", "{}")
	if err != nil {
		t.Fatal(err)
	}
	reminder.ToolCallID = call.ID
	return pool, repo, origin, reminder
}

func reminderTestExec(t *testing.T, pool *sql.DB) func(string, ...any) {
	t.Helper()
	return func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(context.Background(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
}

func reminderTransaction[T any](t *testing.T, ctx context.Context, pool *sql.DB, write func(*sql.Tx) (T, error)) (T, error) {
	t.Helper()
	tx, err := db.Fenced(pool).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	outcome, err := write(tx)
	if err != nil {
		return outcome, err
	}
	return outcome, tx.Commit()
}

func TestReminderUsesOriginalConversationAndRecoversTurn(t *testing.T) {
	pool, repo, origin, reminder := reminderFixture(t)
	ctx := context.Background()
	exec := reminderTestExec(t, pool)
	submissions := 0
	status := func(id string) string {
		t.Helper()
		var state string
		if err := pool.QueryRowContext(ctx, `SELECT status FROM conversation_reminders WHERE id=$1`, id).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	submit := func(ctx context.Context, r Reminder) (string, error) {
		submissions++
		if submissions == 1 {
			return "", ErrConversationBusy
		}
		if r.ConversationID != reminder.ConversationID || r.Locale != "zh" || r.Task != reminder.Task {
			t.Fatalf("changed original conversation or context: %+v", r)
		}
		turn, _, err := repo.SubmitTriggeredTurn(ctx, r.ConversationID, origin.ActorID, "reminder:"+r.ID, r.Task, r.Locale, "",
			domain.TurnSource{Kind: "reminder", ReminderID: r.ID})
		if err != nil {
			return "", err
		}
		return turn.ID, nil
	}
	finished := func(_ context.Context, r Reminder) (bool, error) {
		if r.TurnID == "" {
			t.Fatal("worker lost the persisted turn receipt")
		}
		return true, nil
	}
	worker := New(pool, submit, finished)
	save := func(ctx context.Context, r Reminder) (Reminder, error) {
		return reminderTransaction(t, ctx, pool, func(tx *sql.Tx) (Reminder, error) { return worker.Schedule(ctx, tx, r) })
	}
	fenced := store.WithTurnLease(ctx, origin)
	forged := reminder
	forged.ConversationID = db.NewID()
	if _, err := save(fenced, forged); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("another conversation was accepted: %v", err)
	}
	forged = reminder
	forged.ToolCallID = db.NewID()
	if _, err := save(fenced, forged); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("an unknown tool call was accepted: %v", err)
	}
	if _, err := save(ctx, reminder); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("unfenced tool call was accepted: %v", err)
	}
	saved, err := save(fenced, reminder)
	if err != nil || saved.ID == "" || saved.Locale != "zh" {
		t.Fatalf("could not save reminder: %+v %v", saved, err)
	}
	if again, err := save(fenced, reminder); err != nil || again.ID != saved.ID || !again.DueAt.Equal(saved.DueAt) {
		t.Fatalf("replaying the same tool call changed the reminder: %+v %v", again, err)
	}
	if err := worker.AuthorizeConversation(ctx, saved.ID, reminder.ConversationID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("authorized before due time: %v", err)
	}
	step := func(expected bool) {
		t.Helper()
		if found, err := worker.processReminder(ctx); err != nil || found != expected {
			t.Fatalf("unexpected claim: %t %v", found, err)
		}
	}
	step(false)
	exec(`UPDATE conversation_reminders SET due_at=now()-interval '5 seconds',available_at=now() WHERE id=$1`, saved.ID)
	step(false)
	if err := repo.FinishTurn(ctx, origin, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := worker.AuthorizeConversation(ctx, saved.ID, reminder.ConversationID); err != nil {
		t.Fatalf("could not authorize original conversation after due time: %v", err)
	}
	if err := worker.AuthorizeConversation(ctx, saved.ID, db.NewID()); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("authorized a different conversation: %v", err)
	}
	step(true)
	if state := status(saved.ID); state != "pending" {
		t.Fatalf("a busy conversation should leave the reminder pending, got %s", state)
	}
	exec(`UPDATE conversation_reminders SET available_at=now() WHERE id=$1`, saved.ID)
	step(true)
	if state := status(saved.ID); state != "submitted" {
		t.Fatalf("turn was not submitted: %s", state)
	}
	// A new worker can recover the turn receipt without resubmitting the task.
	worker = New(pool, submit, finished)
	step(true)
	step(false)
	if submissions != 2 || status(saved.ID) != "completed" {
		t.Fatalf("invalid execution: %d submissions, state %s", submissions, status(saved.ID))
	}
	if err := worker.AuthorizeConversation(ctx, saved.ID, reminder.ConversationID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("authorized after terminal state: %v", err)
	}
}

func TestReminderWithoutDeliveryCompletesInItsConversation(t *testing.T) {
	pool, repo, origin, reminder := reminderFixture(t)
	ctx := context.Background()
	var answerConversation string
	worker := New(pool, func(ctx context.Context, r Reminder) (string, error) {
		turn, _, err := repo.SubmitTriggeredTurn(ctx, r.ConversationID, origin.ActorID, "reminder:"+r.ID, r.Task, r.Locale, "",
			domain.TurnSource{Kind: "reminder", ReminderID: r.ID})
		if err != nil {
			return "", err
		}
		return turn.ID, nil
	}, func(ctx context.Context, r Reminder) (bool, error) {
		err := pool.QueryRowContext(ctx, `SELECT conversation_id FROM conversation_turns WHERE id=$1`, r.TurnID).Scan(&answerConversation)
		return true, err
	})
	fenced := store.WithTurnLease(ctx, origin)
	saved, err := reminderTransaction(t, fenced, pool, func(tx *sql.Tx) (Reminder, error) { return worker.Schedule(fenced, tx, reminder) })
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishTurn(ctx, origin, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	reminderTestExec(t, pool)(`UPDATE conversation_reminders SET due_at=now()-interval '1 second',available_at=now() WHERE id=$1`, saved.ID)
	for _, expected := range []bool{true, true, false} {
		if found, err := worker.processReminder(ctx); err != nil || found != expected {
			t.Fatalf("unexpected claim: %t %v", found, err)
		}
	}
	var state string
	if err := pool.QueryRowContext(ctx, `SELECT status FROM conversation_reminders WHERE id=$1`, saved.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "completed" || answerConversation != origin.ConversationID {
		t.Fatalf("conversation-only reminder ended in %q in conversation %q", state, answerConversation)
	}
}
