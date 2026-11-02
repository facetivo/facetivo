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

const taskColumns = `id::text, owner_id::text, name, prompt, COALESCE(agent_id::text,''), COALESCE(provider_id::text,''), model_id, context_window, reasoning_effort, system_prompt, COALESCE(group_id::text,''), preset_keys, COALESCE(notify_connector_id::text,''), notify_chat_type, notify_chat_id, timezone, hour, minute, weekdays, cron_expression, enabled, next_run_at, created_at, updated_at`

func scanTask(row interface{ Scan(...any) error }) (*domain.ScheduledTask, error) {
	var t domain.ScheduledTask
	var keys, days []byte
	var next sql.NullTime
	err := row.Scan(&t.ID, &t.OwnerID, &t.Name, &t.Prompt, &t.AgentID, &t.ProviderID, &t.ModelID,
		&t.ContextWindow, &t.ReasoningEffort, &t.SystemPrompt, &t.GroupID, &keys, &t.NotifyConnectorID, &t.NotifyChatType, &t.NotifyChatID, &t.Timezone,
		&t.Hour, &t.Minute, &days, &t.CronExpression, &t.Enabled, &next, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
		}
		return nil, err
	}
	if err = json.Unmarshal(keys, &t.PresetKeys); err != nil {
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

func (s *Repo) Task(ctx context.Context, id, owner string) (*domain.ScheduledTask, error) {
	return scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM scheduled_tasks WHERE id=$1 AND owner_id=$2`, id, owner))
}
func (s *Repo) Tasks(ctx context.Context, owner string) ([]domain.ScheduledTask, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+taskColumns+` FROM scheduled_tasks WHERE owner_id=$1 ORDER BY created_at DESC`, owner)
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
func (s *Repo) SaveTask(ctx context.Context, t domain.ScheduledTask) error {
	if t.PresetKeys == nil {
		t.PresetKeys = []string{}
	}
	keys, _ := json.Marshal(t.PresetKeys)
	days, _ := json.Marshal(t.Weekdays)
	if t.ID == "" {
		t.ID = platformdb.NewID()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO scheduled_tasks
 (id,owner_id,name,prompt,agent_id,provider_id,model_id,context_window,reasoning_effort,system_prompt,group_id,preset_keys,timezone,hour,minute,weekdays,enabled,next_run_at,notify_connector_id,notify_chat_type,notify_chat_id,cron_expression)
 VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,$7,$8,$9,$10,NULLIF($11,'')::uuid,$12,$13,$14,$15,$16,$17,$18,NULLIF($19,'')::uuid,$20,$21,$22)
 ON CONFLICT (id) DO UPDATE SET name=$3,prompt=$4,agent_id=NULLIF($5,'')::uuid,provider_id=NULLIF($6,'')::uuid,
 model_id=$7,context_window=$8,reasoning_effort=$9,system_prompt=$10,group_id=NULLIF($11,'')::uuid,
 preset_keys=$12,timezone=$13,hour=$14,minute=$15,weekdays=$16,enabled=$17,next_run_at=$18,
 notify_connector_id=NULLIF($19,'')::uuid,notify_chat_type=$20,notify_chat_id=$21,cron_expression=$22,updated_at=now()
 WHERE scheduled_tasks.owner_id=$2`, t.ID, t.OwnerID, t.Name, t.Prompt, t.AgentID, t.ProviderID, t.ModelID,
		t.ContextWindow, string(t.ReasoningEffort), t.SystemPrompt, t.GroupID, keys, t.Timezone, t.Hour, t.Minute, days, t.Enabled, t.NextRunAt,
		t.NotifyConnectorID, t.NotifyChatType, t.NotifyChatID, t.CronExpression)
	return err
}
func (s *Repo) DeleteTask(ctx context.Context, id, owner string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM scheduled_tasks WHERE id=$1 AND owner_id=$2`, id, owner)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}

const runColumns = `id::text,task_id::text,scheduled_for,status,COALESCE(conversation_id::text,''),result,error,started_at,finished_at,
 COALESCE((SELECT d.status FROM im_deliveries d WHERE d.source_run_id=scheduled_task_runs.id),'none'),
 COALESCE((SELECT d.attempts FROM im_deliveries d WHERE d.source_run_id=scheduled_task_runs.id),0),
 COALESCE((SELECT d.error FROM im_deliveries d WHERE d.source_run_id=scheduled_task_runs.id),''),
 (SELECT d.delivered_at FROM im_deliveries d WHERE d.source_run_id=scheduled_task_runs.id)`

func scanRun(row interface{ Scan(...any) error }) (*domain.ScheduledTaskRun, error) {
	var r domain.ScheduledTaskRun
	var finished, delivered sql.NullTime
	err := row.Scan(&r.ID, &r.TaskID, &r.ScheduledFor, &r.Status, &r.ConversationID, &r.Result, &r.Error, &r.StartedAt, &finished,
		&r.DeliveryStatus, &r.DeliveryAttempts, &r.DeliveryError, &delivered)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
		}
		return nil, err
	}
	if finished.Valid {
		r.FinishedAt = &finished.Time
	}
	if delivered.Valid {
		r.DeliveredAt = &delivered.Time
	}
	return &r, nil
}
func (s *Repo) TaskRuns(ctx context.Context, id, owner string) ([]domain.ScheduledTaskRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+runColumns+` FROM scheduled_task_runs WHERE task_id=$1 AND EXISTS (SELECT 1 FROM scheduled_tasks WHERE id=$1 AND owner_id=$2) ORDER BY started_at DESC LIMIT 30`, id, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.ScheduledTaskRun{}
	for rows.Next() {
		r, e := scanRun(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, *r)
	}
	return items, rows.Err()
}
func (s *Repo) BeginTaskRun(ctx context.Context, taskID string, at time.Time) (*domain.ScheduledTaskRun, error) {
	return scanRun(s.db.QueryRowContext(ctx, `INSERT INTO scheduled_task_runs (id,task_id,scheduled_for,status,delivery_connector_id,delivery_chat_type,delivery_chat_id)
 SELECT $1,id,$2,'running',notify_connector_id,notify_chat_type,notify_chat_id FROM scheduled_tasks WHERE id=$3 RETURNING `+runColumns, platformdb.NewID(), at, taskID))
}
func (s *Repo) FinishTaskRun(ctx context.Context, id, conversationID, result, failure string) error {
	status := "completed"
	if failure != "" {
		status = "failed"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	updated, err := tx.ExecContext(ctx, `UPDATE scheduled_task_runs SET status=$2,conversation_id=NULLIF($3,'')::uuid,
 result=$4,error=$5,finished_at=now() WHERE id=$1 AND status='running'`, id, status, conversationID, result, failure)
	if err != nil {
		return err
	}
	count, err := updated.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return platformdb.ErrNotFound
	}
	if status == "completed" {
		_, err = tx.ExecContext(ctx, `INSERT INTO im_deliveries
 (id,connector_id,name,chat_type,chat_id,content,conversation_id,source_run_id)
 SELECT r.id,c.id,t.name,r.delivery_chat_type,r.delivery_chat_id,r.result,r.conversation_id,r.id
 FROM scheduled_task_runs r JOIN scheduled_tasks t ON t.id=r.task_id
 JOIN im_connectors c ON c.id=r.delivery_connector_id AND c.owner_id=t.owner_id AND c.enabled
 WHERE r.id=$1 AND (c.kind IN ('wecom_webhook','custom_webhook') AND r.delivery_chat_type='webhook' AND r.delivery_chat_id=''
 OR c.kind='wecom' AND r.delivery_chat_id<>''
 AND EXISTS(SELECT 1 FROM im_destinations dest WHERE dest.connector_id=c.id
 AND dest.chat_type=r.delivery_chat_type AND dest.chat_id=r.delivery_chat_id)
 AND (r.delivery_chat_type='single' AND c.allowed_users ? r.delivery_chat_id
 OR r.delivery_chat_type='group' AND c.allowed_chats ? r.delivery_chat_id))
 ON CONFLICT(id) DO NOTHING`, id)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Repo) TaskRunConversation(ctx context.Context, id, conversationID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_task_runs SET conversation_id=$2 WHERE id=$1`, id, conversationID)
	return err
}
func (s *Repo) ExpireTaskRuns(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_task_runs SET status='failed', error='Run interrupted or timed out',finished_at=now() WHERE status='running' AND started_at < now()-interval '12 minutes'`)
	return err
}

// ClaimDue serializes due-slot claims across API replicas. Updating next_run_at and recording the
// slot are atomic; a second process cannot claim it, even while the first turn is still running.
func (s *Repo) ClaimDue(ctx context.Context, now time.Time, next func(*domain.ScheduledTask) (time.Time, error)) (*domain.ScheduledTaskRun, *domain.ScheduledTask, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	task, err := scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM scheduled_tasks t WHERE enabled AND next_run_at <= $1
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
	run, err := scanRun(tx.QueryRowContext(ctx, `INSERT INTO scheduled_task_runs (id,task_id,scheduled_for,status,delivery_connector_id,delivery_chat_type,delivery_chat_id)
 VALUES($1,$2,$3,'running',NULLIF($4,'')::uuid,$5,$6) RETURNING `+runColumns,
		platformdb.NewID(), task.ID, slot, task.NotifyConnectorID, task.NotifyChatType, task.NotifyChatID))
	if err != nil {
		return nil, nil, fmt.Errorf("claim task: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return nil, nil, err
	}
	return run, task, nil
}
