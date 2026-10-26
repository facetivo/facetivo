package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// RememberDestination only runs for callbacks sent by WeCom from an allowed user.
// Group entries can be discovered before their administrator approves the group.
func (s *Store) RememberDestination(ctx context.Context, connectorID, chatType, chatID string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO im_destinations(connector_id,chat_type,chat_id) VALUES($1,$2,$3)
 ON CONFLICT(connector_id,chat_type,chat_id) DO UPDATE SET last_seen_at=now()`, connectorID, chatType, chatID)
	return err
}

func (s *Store) Destinations(ctx context.Context, connectorID, ownerID string) ([]domain.IMDestination, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT chat_type,chat_id,last_seen_at FROM im_destinations
 WHERE connector_id=$1 AND EXISTS(SELECT 1 FROM im_connectors WHERE id=$1 AND owner_id=$2)
 ORDER BY last_seen_at DESC LIMIT 200`, connectorID, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.IMDestination{}
	for rows.Next() {
		var item domain.IMDestination
		if err := rows.Scan(&item.ChatType, &item.ChatID, &item.LastSeenAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) KnownDestination(ctx context.Context, connectorID, chatType, chatID string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM im_destinations WHERE connector_id=$1 AND chat_type=$2 AND chat_id=$3)`, connectorID, chatType, chatID).Scan(&exists)
	return exists, err
}

type IMReport struct {
	Name        string
	Result      string
	DeliveredAt time.Time
}

// RecentIMReports adds context for follow-up questions about completed reports
// in this exact conversation, never including other groups or private chats.
func (s *Store) RecentIMReports(ctx context.Context, connectorID, chatType, chatID string) ([]IMReport, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.name,left(r.result,4000),r.delivered_at
 FROM scheduled_task_runs r JOIN scheduled_tasks t ON t.id=r.task_id
 WHERE r.delivery_connector_id=$1 AND r.delivery_chat_type=$2 AND r.delivery_chat_id=$3
 AND r.delivery_status='sent' AND r.status='completed' AND r.delivered_at IS NOT NULL
 ORDER BY r.delivered_at DESC LIMIT 2`, connectorID, chatType, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []IMReport{}
	for rows.Next() {
		var report IMReport
		if err := rows.Scan(&report.Name, &report.Result, &report.DeliveredAt); err != nil {
			return nil, err
		}
		result = append(result, report)
	}
	return result, rows.Err()
}

// An administrator removing a recipient must not leave its queued reports pending forever.
func (s *Store) RevokeIMDeliveries(ctx context.Context, connectorID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_task_runs r
 SET delivery_status='failed',delivery_error='Recipient or group is no longer approved',delivery_next_attempt_at=NULL,delivery_claimed_until=NULL
 FROM im_connectors c WHERE c.id=$1 AND r.delivery_connector_id=c.id
 AND r.delivery_status IN ('pending','sending')
 AND NOT (c.kind IN ('wecom_webhook','custom_webhook') AND r.delivery_chat_type='webhook' AND r.delivery_chat_id=''
 OR c.kind='wecom' AND (r.delivery_chat_type='single' AND c.allowed_users ? r.delivery_chat_id
 OR r.delivery_chat_type='group' AND c.allowed_chats ? r.delivery_chat_id))`, connectorID)
	return err
}

type IMDelivery struct {
	RunID          string
	TaskName       string
	ChatType       string
	ChatID         string
	Content        string
	ConversationID string
	Attempt        int
}

// ClaimDelivery is called only by the lease holder of this connector. The
// lease timestamp lets another process recover a send interrupted by a crash.
func (s *Store) ClaimDelivery(ctx context.Context, connectorID string) (*IMDelivery, error) {
	var d IMDelivery
	err := s.db.QueryRowContext(ctx, `WITH candidate AS (
 SELECT r.id FROM scheduled_task_runs r JOIN scheduled_tasks t ON t.id=r.task_id
 JOIN im_connectors c ON c.id=r.delivery_connector_id AND c.owner_id=t.owner_id
 WHERE c.id=$1 AND c.enabled
 AND (r.delivery_status='pending' AND (r.delivery_next_attempt_at IS NULL OR r.delivery_next_attempt_at<=now())
   OR r.delivery_status='sending' AND r.delivery_claimed_until<now())
 AND (c.kind IN ('wecom_webhook','custom_webhook') AND r.delivery_chat_type='webhook' AND r.delivery_chat_id=''
   OR c.kind='wecom' AND r.delivery_chat_id<>''
   AND EXISTS(SELECT 1 FROM im_destinations dest WHERE dest.connector_id=c.id AND dest.chat_type=r.delivery_chat_type AND dest.chat_id=r.delivery_chat_id)
   AND (r.delivery_chat_type='single' AND c.allowed_users ? r.delivery_chat_id
     OR r.delivery_chat_type='group' AND c.allowed_chats ? r.delivery_chat_id))
 ORDER BY r.delivery_next_attempt_at LIMIT 1 FOR UPDATE OF r SKIP LOCKED
 )
 UPDATE scheduled_task_runs r SET delivery_status='sending',delivery_attempts=r.delivery_attempts+1,
 delivery_claimed_until=now()+interval '60 seconds'
 FROM candidate,scheduled_tasks t WHERE r.id=candidate.id AND t.id=r.task_id
 RETURNING r.id::text,t.name,r.delivery_chat_type,r.delivery_chat_id,r.result,COALESCE(r.conversation_id::text,''),r.delivery_attempts`, connectorID).
		Scan(&d.RunID, &d.TaskName, &d.ChatType, &d.ChatID, &d.Content, &d.ConversationID, &d.Attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Store) FinishDelivery(ctx context.Context, id string, attempt int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_task_runs SET delivery_status='sent',delivered_at=now(),
 delivery_error='',delivery_claimed_until=NULL,delivery_next_attempt_at=NULL
 WHERE id=$1 AND delivery_status='sending' AND delivery_attempts=$2`, id, attempt)
	return err
}

func (s *Store) FailDelivery(ctx context.Context, id string, attempt int, reason string) error {
	if len(reason) > 300 {
		reason = reason[:300]
	}
	if attempt < 1 {
		attempt = 1
	}
	delay := time.Duration(1<<min(attempt, 6)) * 10 * time.Second
	status := "pending"
	if attempt >= 8 {
		status = "failed"
	}
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_task_runs SET delivery_status=$3,
 delivery_error=$4,delivery_claimed_until=NULL,delivery_next_attempt_at=CASE WHEN $3='pending' THEN now()+($5 * interval '1 second') ELSE NULL END
 WHERE id=$1 AND delivery_status='sending' AND delivery_attempts=$2`, id, attempt, status, reason, int(delay.Seconds()))
	return err
}
