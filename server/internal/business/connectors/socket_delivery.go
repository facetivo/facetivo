package connectors

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
)

// ErrSocketDeliveryUnconfirmed means an attempt may have crossed the wire.
var ErrSocketDeliveryUnconfirmed = errors.New("WeCom did not confirm delivery. The message may already have been sent.")

var errSocketDeliveryRejected = errors.New("The WeCom message was not sent. Check that the channel and recipient are available.")

const socketDeliveryTimeout = 15 * time.Second

// Keep permission checks with the durable handoff, including the binding's current
// recipient and the revision of the connector that authenticated the live socket.
const socketDeliveryAllowed = `EXISTS (
 SELECT 1 FROM integration_bindings b
 JOIN users u ON u.id=$2 AND u.status='active' AND u.deleted_at IS NULL
 JOIN connectors c ON c.id=b.connection_id AND c.group_id IS NOT DISTINCT FROM b.group_id
 JOIN im_connectors im ON im.connector_id=c.id
 JOIN im_destinations dest ON dest.connector_id=c.id AND dest.chat_type=$4 AND dest.chat_id=$5
 WHERE b.id=$1 AND b.connection_id=$3 AND b.kind='send' AND b.enabled
 AND b.group_id IS NOT DISTINCT FROM NULLIF($7,'')::uuid
 AND (b.group_id IS NULL AND b.created_by=u.id AND c.owner_id=u.id OR
      b.group_id IS NOT NULL AND EXISTS (SELECT 1 FROM groups g WHERE g.id=b.group_id AND
       (g.everyone OR EXISTS (SELECT 1 FROM group_members m WHERE m.group_id=g.id AND m.user_id=u.id)))
      AND (b.owner_type='agent' AND EXISTS (SELECT 1 FROM agents a WHERE a.id=b.owner_id AND a.group_id=b.group_id)
       OR b.owner_type='conversation' AND b.created_by=u.id AND EXISTS (SELECT 1 FROM conversations t
        WHERE t.id=b.owner_id AND t.created_by=u.id AND t.group_id=b.group_id)))
 AND b.config #>> '{recipient,chatType}'=$4 AND b.config #>> '{recipient,chatId}'=$5
 AND c.enabled AND c.kind='wecom' AND c.status NOT IN ('invalid_credentials','replaced')
 AND ($6::timestamptz IS NULL OR c.updated_at=$6)
)`

// deliverSocket submits an authorized send even when this process does not own the socket.
// A send already claimed by the socket worker is never requeued after a lost acknowledgement.
func (s *ConnectorService) deliverSocket(ctx context.Context, actorID string, binding OutboundBinding, content string) error {
	if err := validateChannelText(content, maxWecomSocketMessageBytes); err != nil {
		return err
	}
	wait, cancel := context.WithTimeout(ctx, socketDeliveryTimeout)
	defer cancel()
	if err := wait.Err(); err != nil {
		return errSocketDeliveryRejected
	}
	deadline, _ := wait.Deadline()
	sealed, err := s.cipher.Seal([]byte(content))
	if err != nil {
		return err
	}
	id := db.NewID()
	result, err := s.store.db.ExecContext(wait, `
 INSERT INTO connector_socket_deliveries(id, connector_id, actor_id, binding_id, chat_type, chat_id, status, sealed_content, expires_at)
 SELECT $8,$3,$2,$1,$4,$5,'pending',$9,clock_timestamp()+$10::bigint*interval '1 millisecond'
 WHERE `+socketDeliveryAllowed, binding.ID, actorID, binding.ConnectorID, binding.ChatType, binding.ChatID,
		nil, binding.GroupID, id, sealed, time.Until(deadline).Milliseconds())
	if err != nil {
		return s.abortSocketDelivery(ctx, id)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return errSocketDeliveryRejected
	}

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-wait.Done():
			return s.abortSocketDelivery(ctx, id)
		case <-ticker.C:
			var status string
			err := s.store.db.QueryRowContext(wait, `SELECT CASE WHEN d.status='pending' AND
 (NOT c.enabled OR c.status IN ('invalid_credentials','replaced')) THEN 'cancel' ELSE d.status END
 FROM connector_socket_deliveries d JOIN connectors c ON c.id=d.connector_id WHERE d.id=$1`, id).Scan(&status)
			if err != nil || status == "cancel" {
				return s.abortSocketDelivery(ctx, id)
			}
			if status != "pending" && status != "sending" {
				return socketDeliveryResult(status)
			}
		}
	}
}

func socketDeliveryResult(status string) error {
	switch status {
	case "sent":
		return nil
	case "rejected":
		return errSocketDeliveryRejected
	default:
		return ErrSocketDeliveryUnconfirmed
	}
}

// Cancel a pending request atomically against the socket claim. If the worker
// claimed it first, only the worker can record a definitive receipt.
func (s *ConnectorService) abortSocketDelivery(ctx context.Context, id string) error {
	settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	var status string
	err := s.store.db.QueryRowContext(settle, `
 UPDATE connector_socket_deliveries
 SET status=CASE WHEN status='pending' THEN 'rejected' ELSE status END, sealed_content=NULL
 WHERE id=$1 RETURNING status`, id).Scan(&status)
	if err != nil {
		slog.Debug("read WeCom delivery receipt", "delivery_id", id, "error", err)
		return ErrSocketDeliveryUnconfirmed
	}
	return socketDeliveryResult(status)
}

type socketDelivery struct {
	id, actorID, bindingID, chatType, chatID string
	turnID                                   string
	sealed                                   []byte
	expiresAt                                time.Time
}

func (r *Repo) claimSocketDelivery(ctx context.Context, connector domain.Connector) (socketDelivery, error) {
	var result socketDelivery
	err := r.db.QueryRowContext(ctx, `
 WITH next AS (
  SELECT d.id,d.actor_id,d.binding_id,d.chat_type,d.chat_id,d.sealed_content,d.expires_at,d.turn_id
  FROM connector_socket_deliveries d
  JOIN connectors c ON c.id=d.connector_id
  WHERE d.connector_id=$1 AND c.enabled AND c.status NOT IN ('invalid_credentials','replaced') AND c.updated_at=$2
   AND d.status='pending' AND d.expires_at>clock_timestamp()
  ORDER BY d.created_at,d.id LIMIT 1 FOR UPDATE OF d SKIP LOCKED
 )
 UPDATE connector_socket_deliveries d SET status='sending', sealed_content=NULL
 FROM next WHERE d.id=next.id
 RETURNING next.id::text,next.actor_id::text,next.binding_id::text,next.chat_type,next.chat_id,next.sealed_content,next.expires_at,
 COALESCE(next.turn_id::text,'')`,
		connector.ID, connector.UpdatedAt).Scan(
		&result.id, &result.actorID, &result.bindingID, &result.chatType, &result.chatID, &result.sealed, &result.expiresAt, &result.turnID)
	return result, err
}

// drainSocketDeliveries runs on the lease holder after WeCom has accepted this socket.
func (s *ConnectorService) drainSocketDeliveries(ctx context.Context, connector domain.Connector, socket *wecomSocket) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		claimCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		delivery, err := s.store.claimSocketDelivery(claimCtx, connector)
		cancel()
		if err == nil {
			status := s.sendClaimedSocketDelivery(ctx, connector, socket, delivery)
			settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			err = s.store.settleSocketDelivery(settle, delivery, status)
			cancel()
			if err != nil {
				slog.Warn("save WeCom delivery receipt", "delivery_id", delivery.id, "error", err)
			}
			continue
		}
		if ctx.Err() == nil && !errors.Is(err, sql.ErrNoRows) {
			slog.Warn("claim WeCom delivery", "connector_id", connector.ID, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *Repo) settleSocketDelivery(ctx context.Context, delivery socketDelivery, status string) error {
	if status == "pending" {
		// The socket disappeared or changed before any write. Restore the claim's
		// encrypted payload for the current connection if it still has time to send.
		_, err := r.db.ExecContext(ctx, `UPDATE connector_socket_deliveries
 SET status=CASE WHEN expires_at>statement_timestamp() THEN 'pending' ELSE 'rejected' END,
 sealed_content=CASE WHEN expires_at>statement_timestamp() THEN $2::bytea END
 WHERE id=$1 AND turn_id=$3 AND status='sending'`, delivery.id, delivery.sealed, delivery.turnID)
		return err
	}
	_, err := r.db.ExecContext(ctx, `UPDATE connector_socket_deliveries SET status=$2 WHERE id=$1 AND status='sending'`, delivery.id, status)
	return err
}

func (s *ConnectorService) sendClaimedSocketDelivery(ctx context.Context, connector domain.Connector, socket *wecomSocket, delivery socketDelivery) string {
	send, cancel := context.WithDeadline(ctx, delivery.expiresAt)
	defer cancel()
	var allowed bool
	var err error
	if delivery.turnID == "" {
		err = s.store.db.QueryRowContext(send, `SELECT `+socketDeliveryAllowed, delivery.bindingID, delivery.actorID,
			connector.ID, delivery.chatType, delivery.chatID, connector.UpdatedAt, connector.GroupID).Scan(&allowed)
	} else {
		var revision time.Time
		err = s.store.db.QueryRowContext(send, `SELECT c.updated_at FROM conversation_turns t
 JOIN conversation_channel_routes p ON p.conversation_id=t.conversation_id JOIN connectors c ON c.id=p.connector_id
 WHERE t.id=$1 AND t.status='completed' AND t.publish_reply AND t.reply_queued_at IS NOT NULL AND t.actor_id=p.actor_id
 AND p.connector_id=$2 AND p.actor_id=$3 AND p.binding_id=$4 AND p.peer_type=$5 AND p.peer_id=$6 AND `+wecomConversationReplyAllowed,
			delivery.turnID, connector.ID, delivery.actorID, delivery.bindingID, delivery.chatType, delivery.chatID).Scan(&revision)
		if ctx.Err() != nil || (err == nil && !revision.Equal(connector.UpdatedAt)) {
			return "pending"
		}
		allowed = err == nil
	}
	if err != nil || !allowed {
		return "rejected"
	}
	content, err := s.cipher.Open(delivery.sealed)
	if err != nil {
		slog.Warn("open queued WeCom delivery", "delivery_id", delivery.id, "error", err)
		return "rejected"
	}
	defer clear(content)
	if delivery.turnID != "" && ctx.Err() != nil {
		return "pending"
	}
	if send.Err() != nil {
		return "rejected"
	}
	chatType := 1
	if delivery.chatType == "group" {
		chatType = 2
	}
	body := map[string]any{"chatid": delivery.chatID, "chat_type": chatType, "msgtype": "markdown",
		"markdown": map[string]string{"content": string(content)}}
	if err := socket.send(send, "aibot_send_msg", delivery.id, body, true); err != nil {
		var rejected wecomCommandRejected
		if errors.As(err, &rejected) {
			slog.Warn("WeCom rejected delivery", "delivery_id", delivery.id, "error", err)
			return "rejected"
		}
		slog.Warn("WeCom delivery unconfirmed", "delivery_id", delivery.id, "error", err)
		return "unknown"
	}
	return "sent"
}

func (r *Repo) pruneSocketDeliveries(ctx context.Context) error {
	if err := r.expireConversationDeliveries(ctx); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM connector_socket_deliveries WHERE expires_at<now()-interval '5 minutes'
 AND (turn_id IS NULL OR status IN ('sent','rejected','unknown'))`)
	return err
}

func (r *Repo) expireConversationDeliveries(ctx context.Context) error {
	// Leave a short grace period for a worker already settling a wire receipt.
	_, err := r.db.ExecContext(ctx, `UPDATE connector_socket_deliveries
 SET status=CASE WHEN status='pending' THEN 'rejected' ELSE 'unknown' END,sealed_content=NULL
 WHERE turn_id IS NOT NULL AND (status='pending' AND expires_at<=now()
 OR status='sending' AND expires_at<=now()-interval '5 seconds')`)
	return err
}
