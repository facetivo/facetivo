package connectors

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// RememberDestination only runs for callbacks sent by WeCom from an allowed user.
func (s *Repo) RememberDestination(ctx context.Context, connectorID, chatType, chatID string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO im_destinations(connector_id,chat_type,chat_id) VALUES($1,$2,$3)
 ON CONFLICT(connector_id,chat_type,chat_id) DO UPDATE SET last_seen_at=now()`, connectorID, chatType, chatID)
	return err
}

func (s *Repo) Destinations(ctx context.Context, connectorID, ownerID string) ([]domain.IMDestination, error) {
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

func (s *Repo) KnownDestination(ctx context.Context, connectorID, chatType, chatID string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM im_destinations WHERE connector_id=$1 AND chat_type=$2 AND chat_id=$3)`, connectorID, chatType, chatID).Scan(&exists)
	return exists, err
}

type IMReport struct {
	Name        string
	Result      string
	DeliveredAt time.Time
}

// Follow-up questions only see reports already sent into this exact conversation.
func (s *Repo) RecentIMReports(ctx context.Context, connectorID, chatType, chatID string) ([]IMReport, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name,left(content,4000),delivered_at FROM im_deliveries
 WHERE connector_id=$1 AND chat_type=$2 AND chat_id=$3 AND status='sent' AND delivered_at IS NOT NULL
 ORDER BY delivered_at DESC LIMIT 2`, connectorID, chatType, chatID)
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

// Changes to approved recipients invalidate deliveries that can no longer be sent.
func (s *Repo) RevokeIMDeliveries(ctx context.Context, connectorID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE im_deliveries d
 SET status='failed',error='Recipient or group is no longer approved',next_attempt_at=NULL,claimed_until=NULL
 FROM im_connectors c WHERE c.id=$1 AND d.connector_id=c.id
 AND d.status IN ('pending','sending')
 AND NOT (c.kind IN ('wecom_webhook','custom_webhook') AND d.chat_type='webhook' AND d.chat_id=''
 OR c.kind='wecom' AND (d.chat_type='single' AND c.allowed_users ? d.chat_id
 OR d.chat_type='group' AND c.allowed_chats ? d.chat_id))`, connectorID)
	return err
}

// QueueIMDelivery checks ownership and the current recipient approvals before accepting a message.
// id is the caller's stable delivery identifier, so retries cannot enqueue duplicates.
func (s *Repo) QueueIMDelivery(ctx context.Context, id, connectorID, ownerID, chatType, chatID, name, content, conversationID string) error {
	result, err := s.db.ExecContext(ctx, `INSERT INTO im_deliveries(id,connector_id,name,chat_type,chat_id,content,conversation_id)
 SELECT $1,c.id,$6,$4,$5,$7,NULLIF($8,'')::uuid FROM im_connectors c
 WHERE c.id=$2 AND c.owner_id=$3 AND c.enabled AND (
   c.kind IN ('wecom_webhook','custom_webhook') AND $4='webhook' AND $5=''
   OR c.kind='wecom' AND $5<>'' AND EXISTS(
     SELECT 1 FROM im_destinations dest WHERE dest.connector_id=c.id AND dest.chat_type=$4 AND dest.chat_id=$5)
     AND ($4='single' AND c.allowed_users ? $5 OR $4='group' AND c.allowed_chats ? $5)
 ) ON CONFLICT(id) DO NOTHING`, id, connectorID, ownerID, chatType, chatID, name, content, conversationID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return platformdb.ErrNotFound
	}
	return nil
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

// Claims survive process restarts and are exclusive across API replicas.
func (s *Repo) ClaimDelivery(ctx context.Context, connectorID string) (*IMDelivery, error) {
	var d IMDelivery
	err := s.db.QueryRowContext(ctx, `WITH candidate AS (
 SELECT d.id FROM im_deliveries d JOIN im_connectors c ON c.id=d.connector_id
 WHERE c.id=$1 AND c.enabled
 AND (d.status='pending' AND (d.next_attempt_at IS NULL OR d.next_attempt_at<=now())
   OR d.status='sending' AND d.claimed_until<now())
 AND (c.kind IN ('wecom_webhook','custom_webhook') AND d.chat_type='webhook' AND d.chat_id=''
   OR c.kind='wecom' AND d.chat_id<>''
   AND EXISTS(SELECT 1 FROM im_destinations dest WHERE dest.connector_id=c.id AND dest.chat_type=d.chat_type AND dest.chat_id=d.chat_id)
   AND (d.chat_type='single' AND c.allowed_users ? d.chat_id
     OR d.chat_type='group' AND c.allowed_chats ? d.chat_id))
 ORDER BY d.next_attempt_at LIMIT 1 FOR UPDATE OF d SKIP LOCKED
 )
 UPDATE im_deliveries d SET status='sending',attempts=d.attempts+1,
 claimed_until=now()+interval '60 seconds'
 FROM candidate WHERE d.id=candidate.id
 RETURNING d.id::text,d.name,d.chat_type,d.chat_id,d.content,COALESCE(d.conversation_id::text,''),d.attempts`, connectorID).
		Scan(&d.RunID, &d.TaskName, &d.ChatType, &d.ChatID, &d.Content, &d.ConversationID, &d.Attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Repo) FinishDelivery(ctx context.Context, id string, attempt int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE im_deliveries SET status='sent',delivered_at=now(),
 error='',claimed_until=NULL,next_attempt_at=NULL
 WHERE id=$1 AND status='sending' AND attempts=$2`, id, attempt)
	return err
}

func (s *Repo) FailDelivery(ctx context.Context, id string, attempt int, reason string) error {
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
	_, err := s.db.ExecContext(ctx, `UPDATE im_deliveries SET status=$3,
 error=$4,claimed_until=NULL,next_attempt_at=CASE WHEN $3='pending' THEN now()+($5 * interval '1 second') ELSE NULL END
 WHERE id=$1 AND status='sending' AND attempts=$2`, id, attempt, status, reason, int(delay.Seconds()))
	return err
}
