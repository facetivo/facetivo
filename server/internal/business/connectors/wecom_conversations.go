package connectors

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

// WeComConversationPeer comes from an authenticated callback and its resolved binding.
type WeComConversationPeer struct {
	BindingID, ActorID, AgentID, ConnectorID, GroupID, BotID, ChatType, ChatID, SenderID string
}

func validWeComID(raw string) bool {
	id, err := uuid.Parse(raw)
	return err == nil && id.String() == raw
}

func (p WeComConversationPeer) valid() bool {
	return validWeComID(p.BindingID) && validWeComID(p.ActorID) && validWeComID(p.AgentID) &&
		validWeComID(p.ConnectorID) && (p.GroupID == "" || validWeComID(p.GroupID)) &&
		p.BotID != "" && strings.TrimSpace(p.ChatID) != "" && len(p.ChatID) <= 512 && strings.TrimSpace(p.SenderID) != "" && len(p.SenderID) <= 512 &&
		!strings.ContainsRune(p.ChatID, 0) && !strings.ContainsRune(p.SenderID, 0) &&
		(p.ChatType == "group" || p.ChatType == "single" && p.ChatID == p.SenderID)
}

func (p WeComConversationPeer) routeArgs() []any {
	return []any{p.BindingID, p.ActorID, p.AgentID, p.ConnectorID, p.GroupID, p.BotID, p.ChatType, p.ChatID}
}

func (p WeComConversationPeer) senderArgs() []any {
	return append(p.routeArgs(), p.SenderID)
}

const wecomConversationRouteMatch = `p.binding_id=$1 AND p.actor_id=$2 AND p.agent_id=$3 AND p.connector_id=$4
 AND p.group_id IS NOT DISTINCT FROM NULLIF($5,'')::uuid AND p.account_key=$6 AND p.peer_type=$7 AND p.peer_id=$8`

const wecomBindingCanReply = `(b.config->>'replyMode' IN ('tool','assistant') OR
 COALESCE(b.config->>'replyMode','')='' AND b.config->'outboundEnabled'='true'::jsonb)`

// An ingress write validates the socket revision. Reminder operations instead
// require current permission to reply, even when the thread is already bound.
func authorizeWeComConversationPeer(ctx context.Context, tx *sql.Tx, peer WeComConversationPeer,
	callbackRevision *time.Time, recurring bool) error {
	if !peer.valid() || (recurring && peer.ChatType != "group") {
		return httpx.ErrForbidden
	}
	var bindingID string
	// Lock the connector before the binding, as connector deletion and binding edits do.
	err := tx.QueryRowContext(ctx, `WITH current_connector AS MATERIALIZED (
 SELECT id,group_id,owner_id FROM connectors WHERE id=$4 AND enabled AND kind='wecom'
 AND status NOT IN ('replaced','invalid_credentials') AND ($9::timestamptz IS NULL OR updated_at=$9)
 FOR SHARE
 ) SELECT b.id FROM integration_bindings b
 JOIN users u ON u.id=b.created_by AND u.status='active' AND u.deleted_at IS NULL
 JOIN agents a ON b.owner_type='agent' AND a.id=b.owner_id AND a.group_id IS NOT DISTINCT FROM b.group_id
 JOIN current_connector c ON c.id=b.connection_id AND c.group_id IS NOT DISTINCT FROM b.group_id
 JOIN im_connectors im ON im.connector_id=c.id AND im.bot_id=$6
 JOIN im_destinations dest ON dest.connector_id=c.id AND dest.chat_type=$7 AND dest.chat_id=$8
 WHERE b.id=$1 AND u.id=$2 AND a.id=$3 AND b.group_id IS NOT DISTINCT FROM NULLIF($5,'')::uuid
 AND b.kind='wecom' AND b.enabled AND (NOT $10 OR b.config->'allowRecurringReminders'='true'::jsonb)
 AND ($9 IS NOT NULL OR `+wecomBindingCanReply+`)
 AND (b.group_id IS NULL AND c.owner_id=u.id AND a.owner_id=u.id OR b.group_id IS NOT NULL AND EXISTS (
      SELECT 1 FROM groups g WHERE g.id=b.group_id AND
        (g.everyone OR EXISTS (SELECT 1 FROM group_members m WHERE m.group_id=g.id AND m.user_id=u.id))))
 FOR SHARE OF b`, append(peer.routeArgs(), callbackRevision, recurring)...).Scan(&bindingID)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrForbidden
	}
	return err
}

// BindWeComConversation records the verified destination and this inbound turn's sender.
// Continuing conversations may have multiple senders, but their destination is immutable.
func (s *ConnectorService) BindWeComConversation(ctx context.Context, in Inbound, peer WeComConversationPeer, turn *domain.Turn) error {
	if turn == nil || !validWeComID(turn.ID) || !validWeComID(turn.LeaseToken) || !validWeComID(turn.ConversationID) ||
		in.MsgID == "" || in.revision.IsZero() || in.ConnectorID != peer.ConnectorID || in.GroupID != peer.GroupID ||
		in.BotID != peer.BotID || in.ChatType != peer.ChatType || in.ChatID != peer.ChatID || in.UserID != peer.SenderID {
		return httpx.ErrForbidden
	}
	ctx = platformdb.WithLease(ctx, platformdb.Lease{ID: turn.ID, Token: turn.LeaseToken, Step: turn.StepIndex})
	tx, err := platformdb.Fenced(s.store.db).BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := authorizeWeComConversationPeer(ctx, tx, peer, &in.revision, false); err != nil {
		return err
	}

	var conversationID string
	err = tx.QueryRowContext(ctx, `SELECT c.id FROM conversation_turns t
 JOIN conversations c ON c.id=t.conversation_id AND c.created_by=t.actor_id AND c.channel_private
 WHERE t.id=$1 AND c.id=$2 AND t.actor_id=$3 AND c.agent_id=$4 AND c.group_id IS NOT DISTINCT FROM NULLIF($5,'')::uuid
 AND t.source->>'kind'='wecom' AND COALESCE(t.source->>'test','false')='false'
 AND t.source->>'bindingId'=$6 AND t.source->>'connectorId'=$7 AND t.source->>'chatType'=$8
 AND t.source->>'peerKey'=$9 AND t.source->>'eventId'=$10`, turn.ID, turn.ConversationID, peer.ActorID,
		peer.AgentID, peer.GroupID, peer.BindingID, peer.ConnectorID, peer.ChatType,
		domain.WeComPeerKey(peer.ChatType, peer.ChatID), in.MsgID).Scan(&conversationID)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrForbidden
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO conversation_channel_routes
 (binding_id,actor_id,agent_id,connector_id,group_id,account_key,peer_type,peer_id,conversation_id)
 VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid,$6,$7,$8,$9) ON CONFLICT (conversation_id) DO NOTHING`,
		append(peer.routeArgs(), conversationID)...); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO conversation_channel_participants AS sender (turn_id,sender_id)
 SELECT $10,$9 FROM conversation_channel_routes p WHERE p.conversation_id=$11 AND `+wecomConversationRouteMatch+`
 ON CONFLICT (turn_id) DO UPDATE SET sender_id=sender.sender_id WHERE sender.sender_id=EXCLUDED.sender_id`,
		append(peer.senderArgs(), turn.ID, conversationID)...)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return httpx.ErrForbidden
	}
	return tx.Commit()
}
