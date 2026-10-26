package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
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
			return nil, ErrNotFound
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

func (s *Store) Task(ctx context.Context, id, owner string) (*domain.ScheduledTask, error) {
	return scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM scheduled_tasks WHERE id=$1 AND owner_id=$2`, id, owner))
}
func (s *Store) Tasks(ctx context.Context, owner string) ([]domain.ScheduledTask, error) {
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
func (s *Store) SaveTask(ctx context.Context, t domain.ScheduledTask) error {
	if t.PresetKeys == nil {
		t.PresetKeys = []string{}
	}
	keys, _ := json.Marshal(t.PresetKeys)
	days, _ := json.Marshal(t.Weekdays)
	if t.ID == "" {
		t.ID = newID()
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
func (s *Store) DeleteTask(ctx context.Context, id, owner string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM scheduled_tasks WHERE id=$1 AND owner_id=$2`, id, owner)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

const runColumns = `id::text,task_id::text,scheduled_for,status,COALESCE(conversation_id::text,''),result,error,started_at,finished_at,delivery_status,delivery_attempts,delivery_error,delivered_at`

func scanRun(row interface{ Scan(...any) error }) (*domain.ScheduledTaskRun, error) {
	var r domain.ScheduledTaskRun
	var finished, delivered sql.NullTime
	err := row.Scan(&r.ID, &r.TaskID, &r.ScheduledFor, &r.Status, &r.ConversationID, &r.Result, &r.Error, &r.StartedAt, &finished,
		&r.DeliveryStatus, &r.DeliveryAttempts, &r.DeliveryError, &delivered)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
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
func (s *Store) TaskRuns(ctx context.Context, id, owner string) ([]domain.ScheduledTaskRun, error) {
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
func (s *Store) BeginTaskRun(ctx context.Context, taskID string, at time.Time) (*domain.ScheduledTaskRun, error) {
	return scanRun(s.db.QueryRowContext(ctx, `INSERT INTO scheduled_task_runs (id,task_id,scheduled_for,status,delivery_connector_id,delivery_chat_type,delivery_chat_id)
 SELECT $1,id,$2,'running',notify_connector_id,notify_chat_type,notify_chat_id FROM scheduled_tasks WHERE id=$3 RETURNING `+runColumns, newID(), at, taskID))
}
func (s *Store) FinishTaskRun(ctx context.Context, id, conversationID, result, failure string) error {
	status := "completed"
	if failure != "" {
		status = "failed"
	}
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_task_runs SET status=$2,conversation_id=NULLIF($3,'')::uuid,result=$4,error=$5,finished_at=now(),
 delivery_status=CASE WHEN $2='completed' AND delivery_connector_id IS NOT NULL AND (delivery_chat_id<>'' OR delivery_chat_type='webhook') THEN 'pending' ELSE 'none' END,
 delivery_next_attempt_at=CASE WHEN $2='completed' AND delivery_connector_id IS NOT NULL AND (delivery_chat_id<>'' OR delivery_chat_type='webhook') THEN now() ELSE NULL END
 WHERE id=$1 AND status='running'`, id, status, conversationID, result, failure)
	return err
}
func (s *Store) TaskRunConversation(ctx context.Context, id, conversationID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_task_runs SET conversation_id=$2 WHERE id=$1`, id, conversationID)
	return err
}
func (s *Store) ExpireTaskRuns(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_task_runs SET status='failed', error='Run interrupted or timed out',finished_at=now() WHERE status='running' AND started_at < now()-interval '12 minutes'`)
	return err
}

// ClaimDue serializes due-slot claims across API replicas. Updating next_run_at and recording the
// slot are atomic; a second process cannot claim it, even while the first turn is still running.
func (s *Store) ClaimDue(ctx context.Context, now time.Time, next func(*domain.ScheduledTask) (time.Time, error)) (*domain.ScheduledTaskRun, *domain.ScheduledTask, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	task, err := scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM scheduled_tasks t WHERE enabled AND next_run_at <= $1
 AND NOT EXISTS (SELECT 1 FROM scheduled_task_runs r WHERE r.task_id=t.id AND r.status='running')
 ORDER BY next_run_at LIMIT 1 FOR UPDATE OF t SKIP LOCKED`, now))
	if errors.Is(err, ErrNotFound) {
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
		newID(), task.ID, slot, task.NotifyConnectorID, task.NotifyChatType, task.NotifyChatID))
	if err != nil {
		return nil, nil, fmt.Errorf("claim task: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return nil, nil, err
	}
	return run, task, nil
}

const connectorColumns = `id::text,owner_id::text,kind,name,COALESCE(bot_id,''),secret_hint,COALESCE(agent_id::text,''),allowed_users,allowed_chats,mention_name,enabled,status,last_error,connected_at,created_at,updated_at`

func scanConnector(row interface{ Scan(...any) error }) (*domain.IMConnector, error) {
	var c domain.IMConnector
	var users, chats []byte
	var connected sql.NullTime
	err := row.Scan(&c.ID, &c.OwnerID, &c.Kind, &c.Name, &c.BotID, &c.SecretHint, &c.AgentID, &users, &chats, &c.MentionName,
		&c.Enabled, &c.Status, &c.LastError, &connected, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err = json.Unmarshal(users, &c.AllowedUsers); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(chats, &c.AllowedChats); err != nil {
		return nil, err
	}
	if connected.Valid {
		c.ConnectedAt = &connected.Time
	}
	return &c, nil
}
func (s *Store) Connector(ctx context.Context, id, owner string) (*domain.IMConnector, error) {
	return scanConnector(s.db.QueryRowContext(ctx, `SELECT `+connectorColumns+` FROM im_connectors WHERE id=$1 AND owner_id=$2`, id, owner))
}
func (s *Store) Connectors(ctx context.Context, owner string) ([]domain.IMConnector, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+connectorColumns+` FROM im_connectors WHERE owner_id=$1 ORDER BY created_at DESC`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.IMConnector{}
	for rows.Next() {
		c, e := scanConnector(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}
func (s *Store) EnabledConnectors(ctx context.Context) ([]domain.IMConnector, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+connectorColumns+` FROM im_connectors WHERE enabled ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.IMConnector{}
	for rows.Next() {
		c, e := scanConnector(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}
func (s *Store) ConnectorSecret(ctx context.Context, id string) ([]byte, error) {
	var b []byte
	err := s.db.QueryRowContext(ctx, `SELECT secret_ciphertext FROM im_connectors WHERE id=$1`, id).Scan(&b)
	return b, err
}

// ConnectorLease holds a session-level advisory lock until its release function is called.
// Only the lease holder may connect a given bot: a second WebSocket disconnects the first.
func (s *Store) ConnectorLease(ctx context.Context, id string) (func(), bool, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, false, err
	}
	var ok bool
	if err = conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,0))`, id).Scan(&ok); err != nil || !ok {
		conn.Close()
		return nil, false, err
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(releaseCtx, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, id)
		_ = conn.Close()
	}, true, nil
}
func (s *Store) SaveConnector(ctx context.Context, c domain.IMConnector, sealed []byte) error {
	users, _ := json.Marshal(c.AllowedUsers)
	chats, _ := json.Marshal(c.AllowedChats)
	if c.ID == "" {
		c.ID = newID()
	}
	status := "disconnected"
	if (c.Kind == "wecom_webhook" || c.Kind == "custom_webhook") && c.Enabled {
		status = "ready"
	}
	if len(sealed) == 0 {
		result, err := s.db.ExecContext(ctx, `UPDATE im_connectors SET name=$4,bot_id=NULLIF($5,''),secret_hint=$6,
 agent_id=NULLIF($7,'')::uuid,allowed_users=$8,enabled=$9,allowed_chats=$10,mention_name=$11,
 status=$12,last_error='',updated_at=now() WHERE id=$1 AND owner_id=$2 AND kind=$3`,
			c.ID, c.OwnerID, c.Kind, c.Name, c.BotID, c.SecretHint, c.AgentID, users, c.Enabled, chats, c.MentionName, status)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO im_connectors(id,owner_id,kind,name,bot_id,secret_ciphertext,secret_hint,agent_id,allowed_users,enabled,allowed_chats,mention_name,status)
 VALUES($1,$2,$3,$4,NULLIF($5,''),$6,$7,NULLIF($8,'')::uuid,$9,$10,$11,$12,$13)
 ON CONFLICT(id) DO UPDATE SET name=$4,bot_id=NULLIF($5,''),secret_ciphertext=$6,secret_hint=$7,
 agent_id=NULLIF($8,'')::uuid,allowed_users=$9,enabled=$10,allowed_chats=$11,mention_name=$12,status=$13,last_error='',updated_at=now()
 WHERE im_connectors.owner_id=$2 AND im_connectors.kind=$3`,
		c.ID, c.OwnerID, c.Kind, c.Name, c.BotID, sealed, c.SecretHint, c.AgentID, users, c.Enabled, chats, c.MentionName, status)
	return err
}
func (s *Store) DeleteConnector(ctx context.Context, id, owner string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM im_connectors WHERE id=$1 AND owner_id=$2`, id, owner)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	_, err = tx.ExecContext(ctx, `UPDATE scheduled_task_runs SET delivery_status='failed',delivery_error='Connector deleted',delivery_next_attempt_at=NULL,delivery_claimed_until=NULL
 WHERE task_id IN (SELECT id FROM scheduled_tasks WHERE owner_id=$1) AND delivery_status IN ('pending','sending') AND delivery_connector_id IS NULL`, owner)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE scheduled_tasks SET notify_chat_id='',notify_chat_type='single',updated_at=now()
 WHERE owner_id=$1 AND notify_connector_id IS NULL AND (notify_chat_id<>'' OR notify_chat_type<>'single')`, owner)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) ConnectorStatus(ctx context.Context, id string, updatedAt time.Time, status, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE im_connectors SET status=$2,last_error=$3,connected_at=CASE WHEN $2='connected' THEN now() ELSE connected_at END
 WHERE id=$1 AND updated_at=$4 AND enabled`, id, status, reason, updatedAt)
	return err
}
func (s *Store) RememberIMMessage(ctx context.Context, id, msgID string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO im_messages(connector_id,msg_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, id, msgID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
func (s *Store) ForgetIMMessage(ctx context.Context, id, msgID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM im_messages WHERE connector_id=$1 AND msg_id=$2`, id, msgID)
	return err
}
func (s *Store) PruneIMMessages(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM im_messages WHERE received_at < now() - interval '30 days'`)
	return err
}
func (s *Store) IMThread(ctx context.Context, id, chatType, peerID string) (string, error) {
	var conv string
	err := s.db.QueryRowContext(ctx, `SELECT conversation_id::text FROM im_threads WHERE connector_id=$1 AND chat_type=$2 AND peer_id=$3`, id, chatType, peerID).Scan(&conv)
	return conv, err
}
func (s *Store) LinkIMThread(ctx context.Context, id, chatType, peerID, conversation string) (string, error) {
	var conv string
	err := s.db.QueryRowContext(ctx, `INSERT INTO im_threads(connector_id,chat_type,peer_id,conversation_id) VALUES($1,$2,$3,$4)
 ON CONFLICT(connector_id,chat_type,peer_id) DO UPDATE SET peer_id=EXCLUDED.peer_id RETURNING conversation_id::text`,
		id, chatType, peerID, conversation).Scan(&conv)
	return conv, err
}
