package connectors

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type WeComDebugEvent struct {
	At         time.Time `json:"at"`
	Stage      string    `json:"stage"`
	Outcome    string    `json:"outcome,omitempty"`
	ElapsedMS  int64     `json:"elapsedMs,omitempty"`
	Bytes      int       `json:"bytes,omitempty"`
	VendorCode int       `json:"vendorCode,omitempty"`
}

type WeComDebugMessage struct {
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"createdAt"`
}

type WeComDebugItem struct {
	ID         string              `json:"id"`
	ReceivedAt time.Time           `json:"receivedAt"`
	MessageID  string              `json:"messageId,omitempty"`
	SenderID   string              `json:"senderId,omitempty"`
	Input      string              `json:"input,omitempty"`
	RequestID  string              `json:"requestId,omitempty"`
	StreamID   string              `json:"streamId,omitempty"`
	TurnID     string              `json:"turnId,omitempty"`
	TurnStatus string              `json:"turnStatus,omitempty"`
	ErrorCode  string              `json:"errorCode,omitempty"`
	Events     []WeComDebugEvent   `json:"events,omitempty"`
	Messages   []WeComDebugMessage `json:"messages,omitempty"`
}

func (r *Repo) authorizeDebug(ctx context.Context, in Inbound, peer string, cmd debugCommand) (bool, int, error) {
	var actor, agent, binding string
	// Older continuing conversations already have a stable thread key. Earlier
	// fresh conversations have no stored link to a WeCom peer.
	err := r.db.QueryRowContext(ctx, `SELECT created_by,owner_id,id FROM integration_bindings
 WHERE connection_id=$1 AND kind='wecom' AND owner_type='agent' AND enabled AND config->>'context'='external'
   AND group_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid`, in.ConnectorID, in.GroupID).Scan(&actor, &agent, &binding)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, 0, err
	}
	var legacy string
	if err == nil {
		legacy = domain.WeComThreadKey(actor, agent, in.GroupID, in.ConnectorID, binding, in.ChatType, in.ChatID)
	}
	hash := sha256.Sum256([]byte(cmd.token))
	var history bool
	var minutes int
	err = r.db.QueryRowContext(ctx, `UPDATE wecom_debug_sessions s SET token_hash=NULL,
 include_history=COALESCE($4,s.include_history),duration_minutes=COALESCE($5,s.duration_minutes),
 chat_type=$6,peer_key=$7,legacy_thread_key=NULLIF($8,''),chat_id=$9,authorized_at=now(),
 expires_at=now()+COALESCE($5,s.duration_minutes)*interval '1 minute'
 FROM connectors c WHERE s.token_hash=$1 AND s.connector_id=$2 AND s.connector_revision=$3
 AND s.revoked_at IS NULL AND s.challenge_expires_at>now()
 AND c.id=s.connector_id AND c.enabled AND c.updated_at=s.connector_revision
 RETURNING s.include_history,s.duration_minutes`,
		hash[:], in.ConnectorID, in.revision, cmd.history, cmd.minutes, in.ChatType, peer, legacy, in.ChatID).Scan(&history, &minutes)
	return history, minutes, err
}

func (r *Repo) readWeComDebug(ctx context.Context, c *domain.Connector, actor, sessionID string, beforeAt *time.Time, beforeID string) (*WeComDebugSession, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	item := &WeComDebugSession{Status: "waiting"}
	var now time.Time
	var chatID string
	var enabled bool
	var revokedAt *time.Time
	err = tx.QueryRowContext(ctx, `SELECT s.id,s.include_history,s.duration_minutes,s.challenge_expires_at,
 s.authorized_at,s.expires_at,COALESCE(s.chat_type,''),COALESCE(s.peer_key,''),COALESCE(s.legacy_thread_key,''),
 s.revoked_at,COALESCE(s.chat_id,''),c.enabled AND c.updated_at=s.connector_revision,now()
 FROM wecom_debug_sessions s JOIN connectors c ON c.id=s.connector_id
 WHERE s.connector_id=$1 AND s.actor_id=$2 AND ($3='' OR s.id=NULLIF($3,'')::uuid)
 ORDER BY s.created_at DESC,s.id DESC LIMIT 1`, c.ID, actor, sessionID).Scan(
		&item.ID, &item.IncludeHistory, &item.Duration, &item.ChallengeExpiresAt, &item.AuthorizedAt, &item.ExpiresAt,
		&item.ChatType, &item.peerKey, &item.legacyThreadKey, &revokedAt, &chatID, &enabled, &now)
	if errors.Is(err, sql.ErrNoRows) {
		if sessionID == "" {
			return nil, nil
		}
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	switch {
	case revokedAt != nil || !enabled:
		item.Status = "revoked"
	case item.ExpiresAt != nil && now.Before(*item.ExpiresAt):
		item.Status = "active"
		item.ChatID = chatID
		item.Items, item.Next, err = readWeComDebugItems(ctx, tx, c.ID, item, beforeAt, beforeID)
		if err != nil {
			return nil, err
		}
	case item.ExpiresAt != nil || !now.Before(item.ChallengeExpiresAt):
		item.Status = "expired"
	}
	return item, tx.Commit()
}

const debugPageSize = 20

func readWeComDebugItems(ctx context.Context, tx *sql.Tx, connectorID string, session *WeComDebugSession, beforeAt *time.Time, beforeID string) ([]WeComDebugItem, string, error) {
	rows, err := tx.QueryContext(ctx, `WITH captured AS (
 SELECT * FROM wecom_debug_callbacks WHERE connector_id=$1 AND peer_key=$2 AND received_at >= $3
), visible_turns AS (
 SELECT t.id,t.created_at,t.status,t.error_code,t.source->>'eventId' AS message_id
 FROM conversation_turns t JOIN conversations c ON c.id=t.conversation_id
 WHERE c.channel_private AND t.source->>'kind'='wecom' AND t.source->>'connectorId'=$1::text
   AND (t.source->>'peerKey'=$2 OR ($5<>'' AND c.external_thread_key=$5))
   AND ($4 OR t.created_at >= $3)
), page AS (
 SELECT COALESCE(d.id,t.id) AS id,COALESCE(d.received_at,t.created_at) AS received_at,
  COALESCE(d.msg_id,t.message_id,'') AS message_id,COALESCE(d.sender_id,'') AS sender_id,COALESCE(d.input,'') AS input,
  COALESCE(d.req_id,'') AS req_id,COALESCE(d.stream_id,'') AS stream_id,
  COALESCE(t.id::text,'') AS turn_id,COALESCE(t.status,'') AS status,COALESCE(t.error_code,'') AS error_code,d.events
 FROM captured d FULL JOIN visible_turns t ON t.id=d.turn_id
 WHERE $6::timestamptz IS NULL OR (COALESCE(d.received_at,t.created_at),COALESCE(d.id,t.id)) < ($6,NULLIF($7,'')::uuid)
 ORDER BY received_at DESC,id DESC LIMIT $8
)
SELECT p.*,COALESCE(text.items,'[]') FROM page p LEFT JOIN LATERAL (
 SELECT jsonb_agg(jsonb_build_object('role',m.role,'content',m.content,'createdAt',m.created_at) ORDER BY m.seq) AS items
 FROM (
   SELECT m.seq,m.role,m.content,m.created_at FROM messages m WHERE m.turn_id=NULLIF(p.turn_id,'')::uuid AND m.role IN ('user','assistant')
   UNION ALL
   SELECT m.seq,'reply',tc.arguments,m.created_at FROM tool_calls tc JOIN messages m ON m.id=tc.id
   WHERE tc.turn_id=NULLIF(p.turn_id,'')::uuid AND tc.name='channel_reply'
 ) m WHERE NULLIF(m.content,'') IS NOT NULL
) text ON true ORDER BY p.received_at DESC,p.id DESC`,
		connectorID, session.peerKey, session.AuthorizedAt, session.IncludeHistory, session.legacyThreadKey, beforeAt, beforeID, debugPageSize+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var items []WeComDebugItem
	for rows.Next() {
		var item WeComDebugItem
		var events, messages []byte
		if err := rows.Scan(&item.ID, &item.ReceivedAt, &item.MessageID, &item.SenderID, &item.Input, &item.RequestID, &item.StreamID, &item.TurnID,
			&item.TurnStatus, &item.ErrorCode, &events, &messages); err != nil {
			return nil, "", err
		}
		if len(events) != 0 {
			if err := json.Unmarshal(events, &item.Events); err != nil {
				return nil, "", err
			}
		}
		if err := json.Unmarshal(messages, &item.Messages); err != nil {
			return nil, "", err
		}
		text := item.Messages[:0]
		for _, message := range item.Messages {
			if message.Role == "reply" {
				var args channelReplyInput
				if json.Unmarshal([]byte(message.Content), &args) != nil || args.Content == "" {
					continue
				}
				message.Content = args.Content
			}
			text = append(text, message)
		}
		item.Messages = text
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	var next string
	if len(items) > debugPageSize {
		last := items[debugPageSize-1]
		next = last.ReceivedAt.Format(time.RFC3339Nano) + "/" + last.ID
		items = items[:debugPageSize]
	}
	return items, next, nil
}

type debugTraceKey struct{}

type debugTrace struct {
	id, connectorID string
	store           *Repo
}

func (s *ConnectorService) beginWeComTrace(ctx context.Context, in Inbound, streamID string) context.Context {
	if s.store == nil {
		return ctx
	}
	id := platformdb.NewID()
	peer := domain.WeComPeerKey(in.ChatType, in.ChatID)
	result, err := s.store.db.ExecContext(ctx, `INSERT INTO wecom_debug_callbacks(id,connector_id,peer_key,msg_id,req_id,stream_id,sender_id,input)
 SELECT $1,$2,$3,$4,$5,$6,$8,$9 WHERE EXISTS (
 SELECT 1 FROM wecom_debug_sessions WHERE connector_id=$2 AND peer_key=$3 AND connector_revision=$7
 AND revoked_at IS NULL AND authorized_at IS NOT NULL AND expires_at>now())`,
		id, in.ConnectorID, peer, in.MsgID, in.ReqID, streamID, in.revision, in.UserID, in.Content)
	if err != nil {
		debugLog(ctx, in.ConnectorID, err)
		return ctx
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return ctx
	}
	return context.WithValue(ctx, debugTraceKey{}, debugTrace{id, in.ConnectorID, s.store})
}

func DebugWeComEvent(ctx context.Context, event WeComDebugEvent) {
	trace, ok := ctx.Value(debugTraceKey{}).(debugTrace)
	if !ok {
		return
	}
	event.At = time.Now()
	raw, err := json.Marshal(event)
	if err != nil {
		return
	}
	write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_, err = trace.store.db.ExecContext(write, `UPDATE wecom_debug_callbacks
 SET events=events || jsonb_build_array($2::jsonb) WHERE id=$1 AND jsonb_array_length(events)<512`, trace.id, raw)
	if err != nil {
		debugLog(ctx, trace.connectorID, err)
	}
}

func DebugWeComTurn(ctx context.Context, turnID string) {
	trace, ok := ctx.Value(debugTraceKey{}).(debugTrace)
	if !ok {
		return
	}
	_, err := trace.store.db.ExecContext(ctx, `UPDATE wecom_debug_callbacks SET turn_id=$2 WHERE id=$1`, trace.id, turnID)
	if err != nil {
		debugLog(ctx, trace.connectorID, err)
	}
}

func debugLog(ctx context.Context, connectorID string, err error) {
	slog.WarnContext(ctx, "WeCom debug operation failed", "connector_id", connectorID, "error", err)
}

func (r *Repo) pruneWeComDebug(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM wecom_debug_callbacks WHERE received_at < now()-interval '1 day'`)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `DELETE FROM wecom_debug_sessions WHERE COALESCE(expires_at,challenge_expires_at) < now()-interval '7 days'`)
	return err
}
