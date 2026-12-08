package connectors

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Recheck the established conversation route before queueing and writing to the socket.
// Callers supply a conversation_channel_routes row as p.
const wecomConversationReplyAllowed = `EXISTS (
 SELECT 1 FROM integration_bindings b
 JOIN users u ON u.id=p.actor_id AND u.status='active' AND u.deleted_at IS NULL
 JOIN agents a ON a.id=p.agent_id AND a.group_id IS NOT DISTINCT FROM p.group_id
 JOIN conversations thread ON thread.id=p.conversation_id AND thread.created_by=u.id AND thread.agent_id=a.id
  AND thread.group_id IS NOT DISTINCT FROM p.group_id AND thread.channel_private
 JOIN connectors c ON c.id=p.connector_id AND c.group_id IS NOT DISTINCT FROM p.group_id
 JOIN im_connectors im ON im.connector_id=c.id AND im.bot_id=p.account_key
 JOIN im_destinations dest ON dest.connector_id=c.id AND dest.chat_type=p.peer_type AND dest.chat_id=p.peer_id
 WHERE b.id=p.binding_id AND b.created_by=u.id AND b.kind='wecom' AND b.enabled
 AND b.group_id IS NOT DISTINCT FROM p.group_id AND b.connection_id=c.id AND b.owner_type='agent' AND b.owner_id=a.id
 AND ` + wecomBindingCanReply + `
 AND (p.group_id IS NULL AND c.owner_id=u.id AND a.owner_id=u.id OR
      p.group_id IS NOT NULL AND EXISTS (SELECT 1 FROM groups g WHERE g.id=p.group_id AND
        (g.everyone OR EXISTS (SELECT 1 FROM group_members m WHERE m.group_id=g.id AND m.user_id=u.id))))
 AND c.enabled AND c.kind='wecom' AND c.status NOT IN ('invalid_credentials','replaced')
 AND p.peer_type IN ('single','group') AND btrim(p.peer_id)<>''
)`

const wecomPendingConversationReply = `t.publish_reply AND t.reply_queued_at IS NULL AND t.status='completed'
 AND t.updated_at>statement_timestamp()-interval '24 hours' AND t.actor_id=p.actor_id`

// AuthorizeConversationReply validates current access to the conversation's WeCom route.
func (s *ConnectorService) AuthorizeConversationReply(ctx context.Context, conversationID string) error {
	if !validWeComID(conversationID) {
		return httpx.ErrForbidden
	}
	var allowed bool
	err := s.store.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM conversation_channel_routes p
 WHERE p.conversation_id=$1 AND `+wecomConversationReplyAllowed+`)`, conversationID).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return httpx.ErrForbidden
	}
	return nil
}

// StartConversationReplies delivers completed turns marked for channel publication.
func (s *ConnectorService) StartConversationReplies(ctx context.Context, finalReply func(context.Context, string, int) (string, error)) {
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		cleanup := time.NewTicker(5 * time.Second)
		defer cleanup.Stop()
		for ctx.Err() == nil {
			batch, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := s.queueConversationReplies(batch, finalReply)
			cancel()
			if err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "queue WeCom conversation replies", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-cleanup.C:
				settle, cancel := context.WithTimeout(ctx, 5*time.Second)
				if err := s.store.expireConversationDeliveries(settle); err != nil && ctx.Err() == nil {
					slog.WarnContext(ctx, "expire WeCom conversation deliveries", "error", err)
				}
				cancel()
			}
		}
	}()
}

func (s *ConnectorService) queueConversationReplies(ctx context.Context, finalReply func(context.Context, string, int) (string, error)) error {
	rows, err := s.store.db.QueryContext(ctx, `SELECT t.id::text,t.step_index FROM conversation_turns t
 JOIN conversation_channel_routes p ON p.conversation_id=t.conversation_id WHERE `+wecomPendingConversationReply+`
 AND `+wecomConversationReplyAllowed+`
 ORDER BY t.updated_at,t.id LIMIT 32`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type replyTurn struct {
		id   string
		step int
	}
	var turns []replyTurn
	for rows.Next() {
		var turn replyTurn
		if err := rows.Scan(&turn.id, &turn.step); err != nil {
			return err
		}
		turns = append(turns, turn)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, turn := range turns {
		answer, err := finalReply(ctx, turn.id, turn.step)
		if err != nil {
			return err
		}
		if strings.TrimSpace(answer) == "" {
			// A completed turn with an empty final step has nothing to publish.
			if _, err := s.store.db.ExecContext(ctx, `UPDATE conversation_turns SET publish_reply=false
 WHERE id=$1 AND status='completed' AND step_index=$2 AND reply_queued_at IS NULL`, turn.id, turn.step); err != nil {
				return err
			}
			continue
		}
		if err := s.queueConversationReply(ctx, turn.id, turn.step, answer); err != nil {
			return err
		}
	}
	return nil
}

func (s *ConnectorService) queueConversationReply(ctx context.Context, turnID string, step int, answer string) error {
	sealed, err := s.cipher.Seal([]byte(limitWecomReply(answer)))
	if err != nil {
		return err
	}
	// Stamp the turn and persist its encrypted outbox entry in one transaction.
	// Competing workers may read the same answer, but only one can queue it.
	_, err = s.store.db.ExecContext(ctx, `WITH queued AS (
 UPDATE conversation_turns t SET reply_queued_at=statement_timestamp() FROM conversation_channel_routes p
 WHERE p.conversation_id=t.conversation_id AND t.id=$1 AND t.step_index=$2 AND `+wecomPendingConversationReply+`
 AND `+wecomConversationReplyAllowed+`
 RETURNING t.id,p.connector_id,p.actor_id,p.binding_id,p.peer_type AS chat_type,p.peer_id AS chat_id,t.updated_at
 ) INSERT INTO connector_socket_deliveries(id,turn_id,connector_id,actor_id,binding_id,chat_type,chat_id,status,sealed_content,expires_at)
 SELECT id,id,connector_id,actor_id,binding_id,chat_type,chat_id,'pending',$3,updated_at+interval '24 hours' FROM queued`,
		turnID, step, sealed)
	return err
}
