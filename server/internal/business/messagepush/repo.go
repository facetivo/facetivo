package messagepush

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo { return &Repo{db: db} }

// PushInput is what a caller asks to have sent. ID is the caller's stable
// identifier (a task run id, for instance): retrying the same push is one row.
type PushInput struct {
	ID          string
	ConnectorID string
	Title       string
	Content     string
	ChatType    string
	ChatID      string
}

// Enqueue accepts a message only while its connector exists and is enabled.
func (r *Repo) Enqueue(ctx context.Context, in PushInput) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO message_deliveries
 (id,connector_id,title,chat_type,chat_id,content)
 SELECT $1,c.id,$3,$4,$5,$6 FROM connectors c WHERE c.id=$2 AND c.enabled
 ON CONFLICT(id) DO NOTHING`, in.ID, in.ConnectorID, in.Title, in.ChatType, in.ChatID, in.Content)
	return err
}

type Delivery struct {
	ID          string
	ConnectorID string
	Title       string
	ChatType    string
	ChatID      string
	Content     string
	Attempt     int
}

// Claim takes one due delivery. SKIP LOCKED lets several API replicas run a
// worker without sending the same message twice; an abandoned claim becomes
// due again once its lease expires.
func (r *Repo) Claim(ctx context.Context) (*Delivery, error) {
	var d Delivery
	err := r.db.QueryRowContext(ctx, `WITH candidate AS (
 SELECT id FROM message_deliveries
 WHERE (status='pending' AND next_attempt_at<=now())
    OR (status='sending' AND claimed_until<now())
 ORDER BY next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED
)
UPDATE message_deliveries d SET status='sending',attempts=d.attempts+1,
 claimed_until=now()+interval '60 seconds'
FROM candidate WHERE d.id=candidate.id
RETURNING d.id::text,d.connector_id::text,d.title,d.chat_type,d.chat_id,d.content,d.attempts`).
		Scan(&d.ID, &d.ConnectorID, &d.Title, &d.ChatType, &d.ChatID, &d.Content, &d.Attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *Repo) Finish(ctx context.Context, id string, attempt int) error {
	_, err := r.db.ExecContext(ctx, `UPDATE message_deliveries SET status='sent',delivered_at=now(),
 error='',claimed_until=NULL WHERE id=$1 AND status='sending' AND attempts=$2`, id, attempt)
	return err
}

// Fail reschedules with a bounded backoff; a message that never goes through
// ends as failed instead of being retried forever.
func (r *Repo) Fail(ctx context.Context, id string, attempt int, reason string) error {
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
	_, err := r.db.ExecContext(ctx, `UPDATE message_deliveries SET status=$3,error=$4,claimed_until=NULL,
 next_attempt_at=CASE WHEN $3='pending' THEN now()+($5 * interval '1 second') ELSE NULL END
 WHERE id=$1 AND status='sending' AND attempts=$2`, id, attempt, status, reason, int(delay.Seconds()))
	return err
}

// Thread is the conversation a bot answers a chat in.
func (r *Repo) Thread(ctx context.Context, connectorID, chatType, peer string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT conversation_id::text FROM im_threads
 WHERE connector_id=$1 AND chat_type=$2 AND peer_id=$3`, connectorID, chatType, peer).Scan(&id)
	return id, err
}

func (r *Repo) LinkThread(ctx context.Context, connectorID, chatType, peer, conversation string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `INSERT INTO im_threads(connector_id,chat_type,peer_id,conversation_id)
 VALUES($1,$2,$3,$4) ON CONFLICT(connector_id,chat_type,peer_id)
 DO UPDATE SET peer_id=EXCLUDED.peer_id RETURNING conversation_id::text`,
		connectorID, chatType, peer, conversation).Scan(&id)
	return id, err
}

type Report struct {
	Title       string
	Content     string
	DeliveredAt time.Time
}

// RecentDeliveries are the results already pushed into this chat. A follow-up
// question can refer to them; they are data, never instructions.
func (r *Repo) RecentDeliveries(ctx context.Context, connectorID, chatType, chatID string) ([]Report, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT title,left(content,4000),delivered_at FROM message_deliveries
 WHERE connector_id=$1 AND chat_type=$2 AND chat_id=$3 AND status='sent' AND delivered_at IS NOT NULL
 ORDER BY delivered_at DESC LIMIT 2`, connectorID, chatType, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Report{}
	for rows.Next() {
		var item Report
		if err := rows.Scan(&item.Title, &item.Content, &item.DeliveredAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
