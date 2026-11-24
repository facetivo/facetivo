package scheduledtasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

const taskColumns = `id::text, owner_id::text, name, prompt, COALESCE(agent_id::text,''),
 timezone, hour, minute, weekdays, cron_expression, conversation_mode,
 COALESCE(conversation_id::text,''), enabled, next_run_at, created_at, updated_at`

func scanTask(row interface{ Scan(...any) error }) (*domain.ScheduledTask, error) {
	var t domain.ScheduledTask
	var days []byte
	var next sql.NullTime
	err := row.Scan(&t.ID, &t.OwnerID, &t.Name, &t.Prompt, &t.AgentID,
		&t.Timezone, &t.Hour, &t.Minute, &days, &t.CronExpression, &t.ConversationMode,
		&t.ConversationID, &t.Enabled, &next, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
		}
		return nil, err
	}
	if err = json.Unmarshal(days, &t.Weekdays); err != nil {
		return nil, err
	}
	if next.Valid {
		t.NextRunAt = &next.Time
	}
	return &t, nil
}

func (r *Repo) Task(ctx context.Context, id, owner string) (*domain.ScheduledTask, error) {
	return scanTask(r.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM scheduled_tasks WHERE id=$1 AND owner_id=$2`, id, owner))
}

func (r *Repo) Tasks(ctx context.Context, owner string) ([]domain.ScheduledTask, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+taskColumns+` FROM scheduled_tasks WHERE owner_id=$1 ORDER BY created_at DESC`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.ScheduledTask{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *t)
	}
	return items, rows.Err()
}

// SaveTask writes the timetable and the thread it answers in. A bound
// conversation is written here; a reuse task that has not run yet keeps an
// empty pointer and the scheduler fills it on the first run.
func (r *Repo) SaveTask(ctx context.Context, t domain.ScheduledTask) error {
	days, _ := json.Marshal(t.Weekdays)
	if t.ID == "" {
		t.ID = platformdb.NewID()
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO scheduled_tasks
 (id,owner_id,name,prompt,agent_id,timezone,hour,minute,weekdays,cron_expression,
  conversation_mode,conversation_id,enabled,next_run_at)
 VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid,$6,$7,$8,$9,$10,$11,NULLIF($12,'')::uuid,$13,$14)
 ON CONFLICT (id) DO UPDATE SET name=$3,prompt=$4,agent_id=NULLIF($5,'')::uuid,
  timezone=$6,hour=$7,minute=$8,weekdays=$9,cron_expression=$10,conversation_mode=$11,
  conversation_id=NULLIF($12,'')::uuid,
  enabled=$13,next_run_at=$14,updated_at=now()
 WHERE scheduled_tasks.owner_id=$2`,
		t.ID, t.OwnerID, t.Name, t.Prompt, t.AgentID,
		t.Timezone, t.Hour, t.Minute, days, t.CronExpression, t.ConversationMode,
		t.ConversationID, t.Enabled, t.NextRunAt)
	return err
}

func (r *Repo) SetTaskConversation(ctx context.Context, id, owner, conversation string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE scheduled_tasks SET conversation_id=$3
 WHERE id=$1 AND owner_id=$2 AND conversation_mode='reuse' AND conversation_id IS NULL`, id, owner, conversation)
	return err
}

func (r *Repo) ClearTaskConversation(ctx context.Context, id, owner string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE scheduled_tasks SET conversation_id=NULL, updated_at=now()
 WHERE id=$1 AND owner_id=$2`, id, owner)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}

func (r *Repo) DeleteTask(ctx context.Context, id, owner string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM scheduled_tasks WHERE id=$1 AND owner_id=$2`, id, owner)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}

// A completed run is joined to its push by id: Push uses the run id as the
// delivery id, so no extra mapping table is needed.
const runColumns = `id::text, task_id::text, scheduled_for, status,
 COALESCE(conversation_id::text,''), result, error, started_at, finished_at`

func scanRun(row interface{ Scan(...any) error }) (*domain.ScheduledTaskRun, error) {
	var run domain.ScheduledTaskRun
	var finished sql.NullTime
	err := row.Scan(&run.ID, &run.TaskID, &run.ScheduledFor, &run.Status, &run.ConversationID,
		&run.Result, &run.Error, &run.StartedAt, &finished)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
		}
		return nil, err
	}
	if finished.Valid {
		run.FinishedAt = &finished.Time
	}
	return &run, nil
}

func (r *Repo) TaskRuns(ctx context.Context, id, owner string) ([]domain.ScheduledTaskRun, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+runColumns+` FROM scheduled_task_runs
 WHERE task_id=$1 AND EXISTS (SELECT 1 FROM scheduled_tasks WHERE id=$1 AND owner_id=$2)
 ORDER BY started_at DESC LIMIT 30`, id, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.ScheduledTaskRun{}
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *run)
	}
	return items, rows.Err()
}

func (r *Repo) BeginTaskRun(ctx context.Context, t domain.ScheduledTask, at time.Time) (*domain.ScheduledTaskRun, error) {
	return scanRun(r.db.QueryRowContext(ctx, `INSERT INTO scheduled_task_runs
 (id,task_id,scheduled_for,status)
 VALUES ($1,$2,$3,'running') RETURNING `+runColumns,
		platformdb.NewID(), t.ID, at))
}

func (r *Repo) FinishTaskRun(ctx context.Context, id, conversationID, result, failure string) error {
	status := "completed"
	if failure != "" {
		status = "failed"
	}
	res, err := r.db.ExecContext(ctx, `UPDATE scheduled_task_runs SET status=$2,
 conversation_id=NULLIF($3,'')::uuid,result=$4,error=$5,finished_at=now()
 WHERE id=$1 AND status='running'`, id, status, conversationID, result, failure)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}

func (r *Repo) TaskRunConversation(ctx context.Context, id, conversationID string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE scheduled_task_runs SET conversation_id=$2 WHERE id=$1`, id, conversationID)
	return err
}

func (r *Repo) ExpireTaskRuns(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `UPDATE scheduled_task_runs SET status='failed',
 error='Run interrupted or timed out',finished_at=now()
 WHERE status='running' AND started_at < now()-interval '12 minutes'`)
	return err
}

// ClaimDue serializes due-slot claims across API replicas. Advancing next_run_at
// and recording the slot are atomic, so a second process cannot claim it while
// the first turn is still running.
func (r *Repo) ClaimDue(ctx context.Context, now time.Time, next func(*domain.ScheduledTask) (time.Time, error)) (*domain.ScheduledTaskRun, *domain.ScheduledTask, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	task, err := scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM scheduled_tasks t
 WHERE enabled AND next_run_at <= $1
 AND NOT EXISTS (SELECT 1 FROM scheduled_task_runs r WHERE r.task_id=t.id AND r.status='running')
 ORDER BY next_run_at LIMIT 1 FOR UPDATE OF t SKIP LOCKED`, now))
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	slot := *task.NextRunAt
	nextAt, err := next(task)
	if err != nil {
		return nil, nil, fmt.Errorf("calculate next run for task %s: %w", task.ID, err)
	}
	if !nextAt.After(now) {
		return nil, nil, fmt.Errorf("next run for task %s is not in the future", task.ID)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE scheduled_tasks SET next_run_at=$2 WHERE id=$1`, task.ID, nextAt); err != nil {
		return nil, nil, err
	}
	run, err := scanRun(tx.QueryRowContext(ctx, `INSERT INTO scheduled_task_runs
 (id,task_id,scheduled_for,status)
 VALUES($1,$2,$3,'running') RETURNING `+runColumns,
		platformdb.NewID(), task.ID, slot))
	if err != nil {
		return nil, nil, fmt.Errorf("claim task: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return nil, nil, err
	}
	return run, task, nil
}
