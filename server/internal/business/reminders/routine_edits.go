package reminders

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type RoutineEdit struct {
	ID        string    `json:"proposalId"`
	RoutineID string    `json:"routineId"`
	Task      string    `json:"task"`
	Status    string    `json:"status"`
	ConfirmBy time.Time `json:"confirmBy"`
}

const routineEditColumns = `id::text,routine_id::text,task,status,confirm_by`

func scanRoutineEdit(row *sql.Row) (RoutineEdit, error) {
	var edit RoutineEdit
	err := row.Scan(&edit.ID, &edit.RoutineID, &edit.Task, &edit.Status, &edit.ConfirmBy)
	return edit, err
}

// ProposeRoutineEdit records revised content for a routine authorized by the caller in this transaction.
func (s *Service) ProposeRoutineEdit(ctx context.Context, tx *sql.Tx, origin Reminder, routineID string) (RoutineEdit, error) {
	if err := validateRequest(ctx, tx, &origin); err != nil {
		return RoutineEdit{}, err
	}
	routine, err := lockRoutine(ctx, tx, routineID)
	if err != nil {
		return RoutineEdit{}, err
	}
	if routine.Status != "active" && routine.Status != "paused" {
		return RoutineEdit{}, httpx.NewError(http.StatusConflict, "routine_not_editable", "Choose an active or paused routine to edit.")
	}
	edit, err := scanRoutineEdit(tx.QueryRowContext(ctx, `SELECT `+routineEditColumns+` FROM conversation_routine_edits WHERE id=$1`, origin.ToolCallID))
	if err == nil {
		if edit.RoutineID != routine.ID {
			return RoutineEdit{}, httpx.ErrConflict
		}
		return edit, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return RoutineEdit{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE conversation_routine_edits SET status='superseded'
		WHERE routine_id=$1 AND status='pending_confirmation'`, routine.ID); err != nil {
		return RoutineEdit{}, err
	}
	return scanRoutineEdit(tx.QueryRowContext(ctx, `INSERT INTO conversation_routine_edits (id,routine_id,task,confirm_by)
		VALUES ($1,$2,$3,clock_timestamp()+$4*interval '1 second') RETURNING `+routineEditColumns,
		origin.ToolCallID, routine.ID, origin.Task, int(routineConfirmTTL.Seconds())))
}

// ConfirmRoutineEdit updates the content used when the next occurrence is materialized.
func (s *Service) ConfirmRoutineEdit(ctx context.Context, tx *sql.Tx, routineID, editID string) (Routine, error) {
	if !validateID(editID) {
		return Routine{}, httpx.ErrNotFound
	}
	routine, err := lockRoutine(ctx, tx, routineID)
	if err != nil {
		return Routine{}, err
	}
	var task, status string
	var expired bool
	err = tx.QueryRowContext(ctx, `SELECT task,status,confirm_by<=clock_timestamp() FROM conversation_routine_edits
		WHERE id=$1 AND routine_id=$2`, editID, routine.ID).Scan(&task, &status, &expired)
	if errors.Is(err, sql.ErrNoRows) {
		return Routine{}, httpx.ErrNotFound
	}
	if err != nil {
		return Routine{}, err
	}
	if status == "applied" {
		return routine, nil
	}
	if expired || status == "superseded" {
		return Routine{}, httpx.NewError(http.StatusGone, "routine_edit_expired", "This edit proposal expired or was replaced. Request a new edit.")
	}
	if routine.Status != "active" && routine.Status != "paused" {
		return Routine{}, httpx.ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE conversation_reminder_series SET task=$2,updated_at=clock_timestamp() WHERE id=$1`, routine.ID, task); err != nil {
		return Routine{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE conversation_routine_edits SET status='applied' WHERE id=$1`, editID); err != nil {
		return Routine{}, err
	}
	routine.Task = task
	return routine, nil
}
