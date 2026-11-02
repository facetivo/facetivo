package connectors

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

const connectorColumns = `id::text,owner_id::text,kind,name,COALESCE(bot_id,''),secret_hint,COALESCE(agent_id::text,''),allowed_users,allowed_chats,mention_name,enabled,status,last_error,connected_at,created_at,updated_at`

func scanConnector(row interface{ Scan(...any) error }) (*domain.IMConnector, error) {
	var c domain.IMConnector
	var users, chats []byte
	var connected sql.NullTime
	err := row.Scan(&c.ID, &c.OwnerID, &c.Kind, &c.Name, &c.BotID, &c.SecretHint, &c.AgentID, &users, &chats, &c.MentionName,
		&c.Enabled, &c.Status, &c.LastError, &connected, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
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
func (s *Repo) Connector(ctx context.Context, id, owner string) (*domain.IMConnector, error) {
	return scanConnector(s.db.QueryRowContext(ctx, `SELECT `+connectorColumns+` FROM im_connectors WHERE id=$1 AND owner_id=$2`, id, owner))
}
func (s *Repo) Connectors(ctx context.Context, owner string) ([]domain.IMConnector, error) {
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
func (s *Repo) EnabledConnectors(ctx context.Context) ([]domain.IMConnector, error) {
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
func (s *Repo) ConnectorSecret(ctx context.Context, id string) ([]byte, error) {
	var b []byte
	err := s.db.QueryRowContext(ctx, `SELECT secret_ciphertext FROM im_connectors WHERE id=$1`, id).Scan(&b)
	return b, err
}

// ConnectorLease holds a session-level advisory lock until its release function is called.
// Only the lease holder may connect a given bot: a second WebSocket disconnects the first.
func (s *Repo) ConnectorLease(ctx context.Context, id string) (func(), bool, error) {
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
func (s *Repo) SaveConnector(ctx context.Context, c domain.IMConnector, sealed []byte) error {
	users, _ := json.Marshal(c.AllowedUsers)
	chats, _ := json.Marshal(c.AllowedChats)
	if c.ID == "" {
		c.ID = platformdb.NewID()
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
			return platformdb.ErrNotFound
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
func (s *Repo) DeleteConnector(ctx context.Context, id, owner string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM im_connectors WHERE id=$1 AND owner_id=$2`, id, owner)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}
func (s *Repo) ConnectorStatus(ctx context.Context, id string, updatedAt time.Time, status, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE im_connectors SET status=$2,last_error=$3,connected_at=CASE WHEN $2='connected' THEN now() ELSE connected_at END
 WHERE id=$1 AND updated_at=$4 AND enabled`, id, status, reason, updatedAt)
	return err
}
func (s *Repo) RememberIMMessage(ctx context.Context, id, msgID string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO im_messages(connector_id,msg_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, id, msgID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
func (s *Repo) ForgetIMMessage(ctx context.Context, id, msgID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM im_messages WHERE connector_id=$1 AND msg_id=$2`, id, msgID)
	return err
}
func (s *Repo) PruneIMMessages(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM im_messages WHERE received_at < now() - interval '30 days'`)
	return err
}
func (s *Repo) IMThread(ctx context.Context, id, chatType, peerID string) (string, error) {
	var conv string
	err := s.db.QueryRowContext(ctx, `SELECT conversation_id::text FROM im_threads WHERE connector_id=$1 AND chat_type=$2 AND peer_id=$3`, id, chatType, peerID).Scan(&conv)
	return conv, err
}
func (s *Repo) LinkIMThread(ctx context.Context, id, chatType, peerID, conversation string) (string, error) {
	var conv string
	err := s.db.QueryRowContext(ctx, `INSERT INTO im_threads(connector_id,chat_type,peer_id,conversation_id) VALUES($1,$2,$3,$4)
 ON CONFLICT(connector_id,chat_type,peer_id) DO UPDATE SET peer_id=EXCLUDED.peer_id RETURNING conversation_id::text`,
		id, chatType, peerID, conversation).Scan(&conv)
	return conv, err
}
