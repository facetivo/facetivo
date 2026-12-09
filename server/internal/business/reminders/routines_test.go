package reminders

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/schedule"
)

func TestRoutineRequiresConfirmationAndKeepsOriginalConversation(t *testing.T) {
	pool, repo, turn, origin := reminderFixture(t)
	ctx := context.Background()
	exec := reminderTestExec(t, pool)
	svc := New(pool, nil, nil)
	spec := schedule.Spec{Mode: "cron", Timezone: "Asia/Shanghai", Cron: "0 9 * * MON,WED,FRI"}
	fenced := store.WithTurnLease(ctx, turn)
	propose := func(ctx context.Context) (string, error) {
		return reminderTransaction(t, ctx, pool, func(tx *sql.Tx) (string, error) { return svc.ProposeRoutine(ctx, tx, origin, spec) })
	}
	if _, err := propose(ctx); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("unfenced tool call proposed a routine: %v", err)
	}
	id, err := propose(fenced)
	if err != nil {
		t.Fatal(err)
	}
	if repeated, err := propose(fenced); err != nil || repeated != id {
		t.Fatalf("replayed tool call produced a different proposal: %s %v", repeated, err)
	}
	if err := repo.FinishTurn(ctx, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
	list := func(ids []string) []Routine {
		t.Helper()
		routines, err := reminderTransaction(t, ctx, pool, func(tx *sql.Tx) ([]Routine, error) { return svc.ListRoutines(ctx, tx, ids) })
		if err != nil {
			t.Fatal(err)
		}
		return routines
	}
	if routines := list(nil); len(routines) != 0 {
		t.Fatalf("list without IDs returned routines: %+v", routines)
	}
	if routines := list([]string{id}); len(routines) != 1 || routines[0].Status != "pending_confirmation" || routines[0].NextAt != nil {
		t.Fatalf("proposal should be pending without an occurrence: %+v", routines)
	}
	now := time.Now().UTC()
	count := func() int {
		t.Helper()
		var count int
		if err := pool.QueryRowContext(ctx, `SELECT count(*) FROM conversation_reminders WHERE routine_id=$1`, id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	materialize := func(at time.Time) {
		t.Helper()
		if err := svc.materializeRoutines(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	update := func(action string) (Routine, error) {
		return reminderTransaction(t, ctx, pool, func(tx *sql.Tx) (Routine, error) { return svc.ManageRoutine(ctx, tx, action, id) })
	}
	manage := func(action, status string) Routine {
		t.Helper()
		routine, err := update(action)
		if err != nil || routine.Status != status {
			t.Fatalf("%s: %+v %v", action, routine, err)
		}
		return routine
	}
	materialize(now.AddDate(0, 0, 7))
	if count() != 0 {
		t.Fatal("unconfirmed proposal ran")
	}
	active := manage("confirm", "active")
	if active.NextAt == nil || !active.NextAt.After(now) || active.Schedule != spec {
		t.Fatalf("could not activate selected weekdays: %+v", active)
	}
	if again := manage("confirm", "active"); !again.NextAt.Equal(*active.NextAt) {
		t.Fatal("retrying confirmation reset the schedule")
	}
	due := *active.NextAt
	materialize(due.Add(time.Second))
	// The same slot is idempotent even if recovered from a saved schedule.
	exec(`UPDATE conversation_reminder_series SET next_at=$2 WHERE id=$1`, id, due)
	materialize(due.Add(time.Second))
	if count() != 1 {
		t.Fatal("the first slot did not produce exactly one occurrence")
	}
	var firstID, conversation, occurrenceStatus string
	if err := pool.QueryRowContext(ctx, `SELECT id,conversation_id,status FROM conversation_reminders WHERE routine_id=$1`, id).
		Scan(&firstID, &conversation, &occurrenceStatus); err != nil || conversation != origin.ConversationID || occurrenceStatus != "pending" {
		t.Fatalf("occurrence lost original conversation: %s %s %v", conversation, occurrenceStatus, err)
	}
	manage("pause", "paused")
	manage("pause", "paused")
	if err := pool.QueryRowContext(ctx, `SELECT status FROM conversation_reminders WHERE id=$1`, firstID).Scan(&occurrenceStatus); err != nil || occurrenceStatus != "failed" {
		t.Fatalf("pause did not retire outstanding occurrence: %s %v", occurrenceStatus, err)
	}
	materialize(due.AddDate(0, 0, 10))
	if count() != 1 {
		t.Fatal("paused routine materialized more work")
	}
	resumed := manage("resume", "active")
	manage("resume", "active")
	if resumed.NextAt == nil {
		t.Fatal("resumed routine has no future time")
	}
	materialize(resumed.NextAt.Add(time.Second))
	if count() != 2 {
		t.Fatal("the next distinct slot did not produce its own occurrence")
	}
	// A completed execution may still be waiting for its reply to be published.
	exec(`UPDATE conversation_reminders SET status='completed',turn_id=origin_turn_id WHERE routine_id=$1 AND id<>$2`, id, firstID)
	exec(`UPDATE conversation_turns SET publish_reply=true WHERE id=$1`, origin.OriginTurnID)
	// Even a submitted execution from the previous generation cannot be resumed.
	exec(`UPDATE conversation_reminders SET due_at=now()-interval '1 second',status='submitted',turn_id=origin_turn_id WHERE id=$1`, firstID)
	if err := svc.AuthorizeConversation(ctx, firstID, origin.ConversationID); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("a previous generation could be delivered after resume: %v", err)
	}
	manage("cancel", "canceled")
	var publish bool
	if err := pool.QueryRowContext(ctx, `SELECT publish_reply FROM conversation_turns WHERE id=$1`, origin.OriginTurnID).Scan(&publish); err != nil || publish {
		t.Fatalf("canceled task left its reply publishable: %v, %v", publish, err)
	}
	if routines := list([]string{id}); len(routines) != 0 {
		t.Fatalf("canceled routine still listed: %+v", routines)
	}
	manage("cancel", "canceled")
	if _, err := update("resume"); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("canceled routine reactivated: %v", err)
	}
}

func TestHourlyRoutineMaterializesConsecutiveSlots(t *testing.T) {
	pool, _, turn, origin := reminderFixture(t)
	ctx := store.WithTurnLease(context.Background(), turn)
	svc := New(pool, nil, nil)
	spec := schedule.Spec{Mode: "cron", Timezone: "UTC", Cron: "0 * * * *"}
	id, err := reminderTransaction(t, ctx, pool, func(tx *sql.Tx) (string, error) {
		return svc.ProposeRoutine(ctx, tx, origin, spec)
	})
	if err != nil {
		t.Fatal(err)
	}
	active, err := reminderTransaction(t, ctx, pool, func(tx *sql.Tx) (Routine, error) {
		return svc.ManageRoutine(ctx, tx, "confirm", id)
	})
	if err != nil || active.NextAt == nil || active.Schedule != spec {
		t.Fatalf("could not activate hourly routine: %+v, %v", active, err)
	}
	first := active.NextAt.UTC()
	if first.Hour() == 23 {
		first = first.Add(time.Hour)
	}
	second := first.Add(time.Hour)
	for _, at := range []time.Time{first, second, second, second.Add(2*time.Hour + time.Minute)} {
		if err := svc.materializeRoutines(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	var earliest, latest, next time.Time
	if err := pool.QueryRowContext(ctx, `SELECT count(*),min(due_at),max(due_at) FROM conversation_reminders WHERE routine_id=$1`, id).
		Scan(&count, &earliest, &latest); err != nil || count != 2 || !earliest.Equal(first) || !latest.Equal(second) {
		t.Fatalf("want exactly %s and %s, got %d occurrences from %s to %s: %v", first, second, count, earliest, latest, err)
	}
	if err := pool.QueryRowContext(ctx, `SELECT next_at FROM conversation_reminder_series WHERE id=$1`, id).
		Scan(&next); err != nil || !next.Equal(second.Add(3*time.Hour)) {
		t.Fatalf("unexpected next slot after downtime: %s, %v", next, err)
	}
}

func TestRoutineConfirmationDoesNotOutliveItsProposal(t *testing.T) {
	pool, _, turn, origin := reminderFixture(t)
	ctx := context.Background()
	svc := New(pool, nil, nil)
	fenced := store.WithTurnLease(ctx, turn)
	id, err := reminderTransaction(t, fenced, pool, func(tx *sql.Tx) (string, error) {
		return svc.ProposeRoutine(fenced, tx, origin, schedule.Spec{Mode: "cron", Timezone: "Asia/Shanghai", Cron: "0 9 * * *"})
	})
	if err != nil {
		t.Fatal(err)
	}
	reminderTestExec(t, pool)(`UPDATE conversation_reminder_series SET confirm_by=clock_timestamp()-interval '1 second' WHERE id=$1`, id)
	for range 2 {
		_, err := reminderTransaction(t, ctx, pool, func(tx *sql.Tx) (Routine, error) { return svc.ManageRoutine(ctx, tx, "confirm", id) })
		var failure *httpx.Error
		if !errors.As(err, &failure) || failure.Status != http.StatusGone {
			t.Fatalf("expired confirmation: %v", err)
		}
		if err := svc.expire(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRoutineEditConfirmationAppliesOnlyCurrentProposal(t *testing.T) {
	pool, repo, turn, origin := reminderFixture(t)
	ctx := context.Background()
	fenced := store.WithTurnLease(ctx, turn)
	svc := New(pool, nil, nil)
	id, err := reminderTransaction(t, fenced, pool, func(tx *sql.Tx) (string, error) {
		return svc.ProposeRoutine(fenced, tx, origin, schedule.Spec{Mode: "cron", Timezone: "Asia/Shanghai", Cron: "0 * * * *"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reminderTransaction(t, ctx, pool, func(tx *sql.Tx) (Routine, error) {
		return svc.ManageRoutine(ctx, tx, "confirm", id)
	}); err != nil {
		t.Fatal(err)
	}
	propose := func(request Reminder) RoutineEdit {
		t.Helper()
		edit, err := reminderTransaction(t, fenced, pool, func(tx *sql.Tx) (RoutineEdit, error) {
			return svc.ProposeRoutineEdit(fenced, tx, request, id)
		})
		if err != nil {
			t.Fatal(err)
		}
		return edit
	}
	editRequest := func(task string) Reminder {
		t.Helper()
		call, err := repo.RecordToolCall(fenced, origin.ConversationID, RoutineEditToolName, "{}")
		if err != nil {
			t.Fatal(err)
		}
		return Reminder{ConversationID: origin.ConversationID, OriginTurnID: origin.OriginTurnID, ToolCallID: call.ID, Task: task}
	}
	confirm := func(edit RoutineEdit) (Routine, error) {
		t.Helper()
		return reminderTransaction(t, ctx, pool, func(tx *sql.Tx) (Routine, error) {
			return svc.ConfirmRoutineEdit(ctx, tx, id, edit.ID)
		})
	}
	firstRequest := editRequest("Report eastern region totals")
	first := propose(firstRequest)
	second := propose(editRequest("Report Shanghai totals"))
	if retry := propose(firstRequest); retry.ID != first.ID || retry.Status != "superseded" {
		t.Fatalf("replayed call replaced a newer proposal: %+v", retry)
	}
	assertUnavailable := func(edit RoutineEdit) {
		t.Helper()
		_, err := confirm(edit)
		var failure *httpx.Error
		if !errors.As(err, &failure) || failure.Status != http.StatusGone {
			t.Fatalf("unavailable proposal %s was accepted: %v", edit.ID, err)
		}
	}
	assertUnavailable(first)
	reminderTestExec(t, pool)(`UPDATE conversation_routine_edits SET confirm_by=clock_timestamp()-interval '1 second' WHERE id=$1`, second.ID)
	assertUnavailable(second)
	third := propose(editRequest("Report Suzhou totals"))
	if routine, err := confirm(third); err != nil || routine.Task != third.Task {
		t.Fatalf("could not apply the current edit: %+v, %v", routine, err)
	}
	latest := propose(editRequest("Report Hangzhou totals"))
	if routine, err := confirm(latest); err != nil || routine.Task != latest.Task {
		t.Fatalf("could not apply the subsequent edit: %+v, %v", routine, err)
	}
	if routine, err := confirm(third); err != nil || routine.ID != id || routine.Task != latest.Task {
		t.Fatalf("replayed confirmation changed the current task: %+v, %v", routine, err)
	}
}
