package reminders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

// ErrConversationBusy keeps a reminder queued until its conversation can accept another turn.
var ErrConversationBusy = errors.New("the reminder conversation is busy")

const (
	MaxTaskBytes        = 8000
	MaxDays             = 365
	MaxHorizon          = MaxDays * 24 * time.Hour
	reminderGracePeriod = 24 * time.Hour
)

// Reminder is a deferred task belonging to the conversation that requested it.
type Reminder struct {
	ID, ConversationID, OriginTurnID, ToolCallID, TurnID, Task, Locale string
	DueAt, ExpiresAt                                                   time.Time
}

type Service struct {
	db       *sql.DB
	submit   func(context.Context, Reminder) (string, error)
	finished func(context.Context, Reminder) (bool, error)
}

func validateID(raw string) bool {
	id, err := uuid.Parse(raw)
	return err == nil && id.String() == raw
}

// New wires the conversation executor. A reminder records whether the turn ran.
func New(db *sql.DB, submit func(context.Context, Reminder) (string, error),
	finished func(context.Context, Reminder) (bool, error)) *Service {
	return &Service{db: db, submit: submit, finished: finished}
}

func validateRequest(ctx context.Context, tx *sql.Tx, reminder *Reminder) error {
	lease, fenced := platformdb.LeaseOf(ctx)
	if reminder.OriginTurnID == "" {
		reminder.OriginTurnID = lease.ID
	}
	if !fenced || lease.ID != reminder.OriginTurnID || !validateID(lease.ID) || !validateID(lease.Token) ||
		!validateID(reminder.ToolCallID) || !validateID(reminder.ConversationID) {
		return httpx.ErrForbidden
	}
	reminder.Task = strings.TrimSpace(reminder.Task)
	if reminder.Task == "" || len(reminder.Task) > MaxTaskBytes || strings.ContainsRune(reminder.Task, 0) {
		return httpx.ValidationError(map[string]string{"task": "Enter a reminder task of at most 8000 bytes."})
	}
	err := tx.QueryRowContext(ctx, `SELECT t.locale FROM conversation_turns t
		JOIN tool_calls call ON call.turn_id=t.id AND call.conversation_id=t.conversation_id
		WHERE t.id=$1 AND call.id=$2 AND call.status='pending' AND t.conversation_id=$3
		  AND t.status='running' AND t.lease_token=$4 AND t.lease_expires_at>clock_timestamp()
		  AND t.cancel_requested_at IS NULL FOR UPDATE OF t`,
		reminder.OriginTurnID, reminder.ToolCallID, reminder.ConversationID, lease.Token).Scan(&reminder.Locale)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrForbidden
	}
	return err
}

// Schedule creates one execution in the caller's authorized transaction.
func (s *Service) Schedule(ctx context.Context, tx *sql.Tx, reminder Reminder) (Reminder, error) {
	if err := validateRequest(ctx, tx, &reminder); err != nil {
		return Reminder{}, err
	}
	err := tx.QueryRowContext(ctx, `SELECT id,task,due_at,expires_at FROM conversation_reminders WHERE tool_call_id=$1 AND routine_id IS NULL`,
		reminder.ToolCallID).Scan(&reminder.ID, &reminder.Task, &reminder.DueAt, &reminder.ExpiresAt)
	if err == nil {
		return reminder, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Reminder{}, err
	}
	now := time.Now()
	if !reminder.DueAt.After(now) || reminder.DueAt.After(now.Add(MaxHorizon)) {
		return Reminder{}, httpx.ValidationError(map[string]string{"dueAt": "Choose a future time within 365 days."})
	}
	reminder.ID = platformdb.NewID()
	reminder.DueAt = reminder.DueAt.UTC()
	reminder.ExpiresAt = reminder.DueAt.Add(reminderGracePeriod)
	_, err = tx.ExecContext(ctx, `INSERT INTO conversation_reminders
		(id,conversation_id,origin_turn_id,tool_call_id,task,locale,due_at,expires_at,available_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$7)`, reminder.ID, reminder.ConversationID, reminder.OriginTurnID,
		reminder.ToolCallID, reminder.Task, reminder.Locale, reminder.DueAt, reminder.ExpiresAt)
	if err != nil {
		return Reminder{}, err
	}
	return reminder, nil
}

// AuthorizeConversation restricts an execution to the conversation that scheduled it.
func (s *Service) AuthorizeConversation(ctx context.Context, id, conversationID string) error {
	if !validateID(id) || !validateID(conversationID) {
		return httpx.ErrForbidden
	}
	var allowed bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM conversation_reminders r
		WHERE r.id=$1 AND r.conversation_id=$2 AND r.due_at<=clock_timestamp() AND r.expires_at>clock_timestamp()
		AND r.status IN ('pending','submitted')
		AND (r.routine_id IS NULL OR EXISTS (SELECT 1 FROM conversation_reminder_series series
			WHERE series.id=r.routine_id AND series.status='active' AND series.generation=r.routine_generation)))`, id, conversationID).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return httpx.ErrForbidden
	}
	return nil
}

func (s *Service) Start(ctx context.Context) {
	go s.maintain(ctx)
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			materialize, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := s.materializeRoutines(materialize, time.Now())
			cancel()
			if err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "could not schedule reminder series", "error", err)
			}
			for n := 0; n < 16 && ctx.Err() == nil; n++ {
				process, cancel := context.WithTimeout(ctx, 20*time.Second)
				found, err := s.processReminder(process)
				cancel()
				if err != nil && ctx.Err() == nil {
					slog.WarnContext(ctx, "could not process a reminder", "error", err)
				}
				if !found || err != nil {
					break
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (s *Service) maintain(ctx context.Context) {
	settlement := time.NewTicker(5 * time.Second)
	defer settlement.Stop()
	pruning := time.NewTicker(time.Hour)
	defer pruning.Stop()
	run := func(task func(context.Context) error, message string) {
		limited, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := task(limited); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, message, "error", err)
		}
	}
	settle := func() { run(s.expire, "could not expire reminders") }
	prune := func() { run(s.prune, "could not prune old reminders") }
	settle()
	prune()
	for {
		select {
		case <-ctx.Done():
			return
		case <-settlement.C:
			settle()
		case <-pruning.C:
			prune()
		}
	}
}

func (s *Service) processReminder(ctx context.Context) (bool, error) {
	var reminder Reminder
	var status string
	lease := platformdb.NewID()
	err := s.db.QueryRowContext(ctx, `UPDATE conversation_reminders SET lease_token=$1,available_at=now()+interval '60 seconds',updated_at=now()
		WHERE id=(SELECT r.id FROM conversation_reminders r JOIN conversation_turns origin ON origin.id=r.origin_turn_id
			WHERE r.status IN ('pending','submitted') AND r.due_at<=now() AND r.available_at<=now() AND r.expires_at>now()
			AND origin.status NOT IN ('queued','running','waiting')
			AND (r.routine_id IS NULL OR EXISTS(SELECT 1 FROM conversation_reminder_series series WHERE series.id=r.routine_id
				AND series.status='active' AND series.generation=r.routine_generation))
			ORDER BY r.available_at,r.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED)
		RETURNING id,conversation_id,origin_turn_id,tool_call_id,COALESCE(turn_id::text,''),task,locale,due_at,expires_at,status`, lease).
		Scan(&reminder.ID, &reminder.ConversationID, &reminder.OriginTurnID, &reminder.ToolCallID,
			&reminder.TurnID, &reminder.Task, &reminder.Locale, &reminder.DueAt, &reminder.ExpiresAt, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if status == "pending" {
		if reminder.TurnID == "" {
			reminder.TurnID, err = s.submit(ctx, reminder)
			if err != nil {
				return true, s.retryReminder(ctx, reminder.ID, lease, err)
			}
		}
		_, err = s.db.ExecContext(ctx, `UPDATE conversation_reminders SET status='submitted',turn_id=$3,lease_token=NULL,available_at=now(),updated_at=now()
			WHERE id=$1 AND lease_token=$2 AND status='pending'`, reminder.ID, lease, reminder.TurnID)
		return true, err
	}
	ready, err := s.finished(ctx, reminder)
	if err != nil {
		if ready {
			return true, s.failReminder(ctx, reminder.ID, lease, "turn_failed")
		}
		return true, s.retryReminder(ctx, reminder.ID, lease, err)
	}
	if !ready {
		return true, s.releaseReminder(ctx, reminder.ID, lease)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE conversation_reminders SET status='completed',lease_token=NULL,updated_at=now()
		WHERE id=$1 AND lease_token=$2 AND status='submitted'`, reminder.ID, lease)
	return true, err
}

func (s *Service) retryReminder(ctx context.Context, id, lease string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !errors.Is(err, ErrConversationBusy) {
		var failure *httpx.Error
		if errors.As(err, &failure) && failure.Status >= 400 && failure.Status < 500 && failure.Status != http.StatusTooManyRequests {
			return s.failReminder(ctx, id, lease, failure.Code)
		}
		slog.WarnContext(ctx, "reminder will retry", "reminder_id", id, "error_type", fmt.Sprintf("%T", err))
	}
	return s.releaseReminder(ctx, id, lease)
}

func (s *Service) releaseReminder(ctx context.Context, id, lease string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE conversation_reminders SET lease_token=NULL,available_at=now()+interval '5 seconds',updated_at=now()
		WHERE id=$1 AND lease_token=$2 AND status IN ('pending','submitted')`, id, lease)
	return err
}

func (s *Service) failReminder(ctx context.Context, id, lease, code string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE conversation_reminders SET status='failed',failure_code=$3,lease_token=NULL,updated_at=now()
		WHERE id=$1 AND lease_token=$2 AND status IN ('pending','submitted')`, id, lease, code)
	return err
}

func (s *Service) expire(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, query := range []string{
		`UPDATE conversation_reminder_series SET status='expired',updated_at=now() WHERE status='pending_confirmation' AND confirm_by<=now()`,
		`UPDATE conversation_reminders SET status='failed',failure_code='expired',lease_token=NULL,updated_at=now()
		 WHERE status IN ('pending','submitted') AND expires_at<=now()`,
	} {
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) prune(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM conversation_routine_edits WHERE confirm_by<now()-interval '30 days'`); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM conversation_reminders
		WHERE status IN ('completed','failed') AND expires_at<now()-interval '30 days'`)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM conversation_reminder_series
		WHERE status IN ('canceled','expired') AND updated_at<now()-interval '30 days'`)
	return err
}
