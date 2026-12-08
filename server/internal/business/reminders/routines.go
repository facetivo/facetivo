package reminders

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/schedule"
)

const routineConfirmTTL = 15 * time.Minute

// Routine is the persistent schedule for a conversation reminder.
type Routine struct {
	ID, Task, Status string
	Schedule         schedule.Spec
	NextAt           *time.Time
	ConfirmBy        time.Time
}

// ProposeRoutine records a schedule awaiting confirmation in the caller's transaction.
func (s *Service) ProposeRoutine(ctx context.Context, tx *sql.Tx, origin Reminder, spec schedule.Spec) (string, error) {
	if _, err := compileRoutine(spec); err != nil {
		return "", err
	}
	if err := validateRequest(ctx, tx, &origin); err != nil {
		return "", err
	}
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM conversation_reminder_series WHERE tool_call_id=$1`, origin.ToolCallID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	encoded, err := json.Marshal(spec)
	if err != nil {
		return "", err
	}
	id = platformdb.NewID()
	_, err = tx.ExecContext(ctx, `INSERT INTO conversation_reminder_series
		(id,conversation_id,origin_turn_id,tool_call_id,task,locale,schedule,confirm_by)
		VALUES($1,$2,$3,$4,$5,$6,$7,clock_timestamp()+$8*interval '1 second')`, id, origin.ConversationID, origin.OriginTurnID,
		origin.ToolCallID, origin.Task, origin.Locale, encoded, int(routineConfirmTTL.Seconds()))
	if err != nil {
		return "", err
	}
	return id, nil
}

func compileRoutine(spec schedule.Spec) (schedule.Plan, error) {
	plan, err := schedule.Compile(spec)
	if err != nil {
		return plan, httpx.ValidationError(map[string]string{"schedule": err.Error()})
	}
	fields := strings.Fields(spec.Cron)
	if spec.Mode != "cron" || spec.RunAt != nil || len(fields) != 5 || fields[2] != "*" || fields[3] != "*" || !plan.HasSingleTimeOfDay() {
		return plan, httpx.ValidationError(map[string]string{"schedule": "Choose a daily, weekday, or weekly recurrence at one local time."})
	}
	return plan, nil
}

const routineColumns = `id::text,task,status,schedule,next_at,confirm_by`

func scanRoutine(row interface{ Scan(...any) error }) (Routine, error) {
	var routine Routine
	var raw []byte
	var next sql.NullTime
	if err := row.Scan(&routine.ID, &routine.Task, &routine.Status, &raw, &next, &routine.ConfirmBy); err != nil {
		return routine, err
	}
	if next.Valid {
		routine.NextAt = &next.Time
	}
	return routine, json.Unmarshal(raw, &routine.Schedule)
}

// ListRoutines reads the routines the caller has selected and authorized.
func (s *Service) ListRoutines(ctx context.Context, tx *sql.Tx, ids []string) ([]Routine, error) {
	routines := make([]Routine, 0, len(ids))
	if len(ids) == 0 {
		return routines, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+routineColumns+` FROM conversation_reminder_series
		WHERE id=ANY($1::uuid[]) AND (status IN ('active','paused') OR status='pending_confirmation' AND confirm_by>clock_timestamp())
		ORDER BY created_at DESC,id`, platformdb.UUIDArray(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		routine, err := scanRoutine(rows)
		if err != nil {
			return nil, err
		}
		routines = append(routines, routine)
	}
	return routines, rows.Err()
}

// ManageRoutine updates a routine the caller has authorized in the same transaction.
func (s *Service) ManageRoutine(ctx context.Context, tx *sql.Tx, action, id string) (Routine, error) {
	if !validateID(id) {
		return Routine{}, httpx.ErrNotFound
	}
	routine, err := scanRoutine(tx.QueryRowContext(ctx, `SELECT `+routineColumns+` FROM conversation_reminder_series WHERE id=$1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Routine{}, httpx.ErrNotFound
	}
	if err != nil {
		return Routine{}, err
	}
	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return Routine{}, err
	}
	status, err := nextRoutineStatus(routine, action, now)
	if err != nil {
		return Routine{}, err
	}
	if status == routine.Status {
		return routine, nil
	}
	routine.Status = status
	routine.NextAt = nil
	if status == "active" {
		plan, err := compileRoutine(routine.Schedule)
		if err != nil {
			return Routine{}, err
		}
		var previous sql.NullTime
		if err := tx.QueryRowContext(ctx, `SELECT max(due_at) FROM conversation_reminders WHERE routine_id=$1`, id).Scan(&previous); err != nil {
			return Routine{}, err
		}
		routine.NextAt = nextRoutineTime(plan, now, previous.Time)
		if routine.NextAt == nil {
			return Routine{}, httpx.ValidationError(map[string]string{"schedule": "This recurrence has no upcoming times."})
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE conversation_reminder_series SET status=$2,next_at=$3,
		generation=generation+CASE WHEN $2='active' THEN 0 ELSE 1 END,updated_at=clock_timestamp() WHERE id=$1`,
		id, routine.Status, routine.NextAt); err != nil {
		return Routine{}, err
	}
	if status != "active" {
		if err := retireRoutineOccurrences(ctx, tx, []string{id}); err != nil {
			return Routine{}, err
		}
	}
	return routine, nil
}

func nextRoutineStatus(routine Routine, action string, now time.Time) (string, error) {
	if routine.Status == "expired" || routine.Status == "pending_confirmation" && !routine.ConfirmBy.After(now) {
		return "", httpx.NewError(http.StatusGone, "routine_expired", "The confirmation has expired. Request a new recurring reminder.")
	}
	switch action {
	case "confirm":
		if routine.Status == "pending_confirmation" || routine.Status == "active" {
			return "active", nil
		}
	case "pause":
		if routine.Status == "active" || routine.Status == "paused" {
			return "paused", nil
		}
	case "resume":
		if routine.Status == "paused" || routine.Status == "active" {
			return "active", nil
		}
	case "cancel":
		return "canceled", nil
	}
	return "", httpx.ErrConflict
}

func nextRoutineTime(plan schedule.Plan, after, previous time.Time) *time.Time {
	location := plan.Location()
	previousYear, previousDay := previous.In(location).Year(), previous.In(location).YearDay()
	for _, next := range plan.Next(after, 2) {
		// A routine runs at most once per local day, including a repeated DST hour.
		local := next.In(location)
		if local.YearDay() != previousDay || local.Year() != previousYear {
			return &next
		}
	}
	return nil
}

func (s *Service) materializeRoutines(ctx context.Context, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.schedule,r.next_at
		FROM conversation_reminder_series r
		WHERE r.status='active' AND r.next_at<=$1
		ORDER BY r.next_at,r.id LIMIT 32 FOR UPDATE OF r SKIP LOCKED`, now)
	if err != nil {
		return err
	}
	type dueRoutine struct {
		id   string
		rule []byte
		due  time.Time
	}
	var due []dueRoutine
	for rows.Next() {
		var item dueRoutine
		if err := rows.Scan(&item.id, &item.rule, &item.due); err != nil {
			rows.Close()
			return err
		}
		due = append(due, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range due {
		var spec schedule.Spec
		if err := json.Unmarshal(item.rule, &spec); err != nil {
			return err
		}
		plan, err := compileRoutine(spec)
		if err != nil {
			return err
		}
		// Skip old slots after downtime, but still run if the current minute matches.
		slot := item.due
		currentMinute := now.Truncate(time.Minute)
		matches := !slot.Before(currentMinute)
		if !matches && plan.Matches(currentMinute) {
			slot, matches = currentMinute, true
		}
		next := nextRoutineTime(plan, now, slot)
		if next == nil {
			return errors.New("the reminder series has no more dates")
		}
		if matches {
			if _, err := tx.ExecContext(ctx, `INSERT INTO conversation_reminders
				(id,conversation_id,origin_turn_id,tool_call_id,task,locale,routine_id,routine_generation,due_at,expires_at,available_at)
				SELECT $1,conversation_id,origin_turn_id,tool_call_id,task,locale,id,generation,$2,$3,$2 FROM conversation_reminder_series WHERE id=$4
				ON CONFLICT (routine_id,due_at) WHERE routine_id IS NOT NULL DO NOTHING`, platformdb.NewID(),
				slot, slot.Add(reminderGracePeriod), item.id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE conversation_reminder_series SET next_at=$2,updated_at=clock_timestamp() WHERE id=$1`,
			item.id, next); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func retireRoutineOccurrences(ctx context.Context, tx *sql.Tx, ids []string) error {
	_, err := tx.ExecContext(ctx, `WITH stopped AS (
		UPDATE conversation_reminders SET status='failed',failure_code='routine_stopped',lease_token=NULL,updated_at=clock_timestamp()
		WHERE routine_id=ANY($1::uuid[]) AND status IN ('pending','submitted') RETURNING id
	) UPDATE conversation_turns t SET publish_reply=false
	  FROM conversation_reminders r WHERE r.routine_id=ANY($1::uuid[]) AND t.conversation_id=r.conversation_id AND t.publish_reply
	  AND (t.id=r.turn_id OR r.turn_id IS NULL AND t.source->>'reminderId'=r.id::text)`, platformdb.UUIDArray(ids))
	return err
}

// RevokeRoutines cancels the caller's selected series and prevents any pending executions.
func RevokeRoutines(ctx context.Context, tx *sql.Tx, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE conversation_reminder_series SET status='canceled',next_at=NULL,
		generation=generation+1,updated_at=clock_timestamp()
		WHERE id=ANY($1::uuid[]) AND status IN ('pending_confirmation','active','paused')`, platformdb.UUIDArray(ids)); err != nil {
		return err
	}
	return retireRoutineOccurrences(ctx, tx, ids)
}
