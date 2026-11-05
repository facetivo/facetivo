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

const connectorColumns = `c.id::text,c.owner_id::text,c.category,c.kind,c.name,c.enabled,c.status,c.last_error,c.created_at,c.updated_at,
 COALESCE(im.bot_id,''),COALESCE(im.secret_hint,''),COALESCE(im.agent_id::text,''),COALESCE(im.allowed_users,'[]'),COALESCE(im.allowed_chats,'[]'),COALESCE(im.mention_name,''),
 COALESCE(im.webhook_url,''),COALESCE(im.webhook_headers,'{}')`
const connectorTable = ` FROM connectors c LEFT JOIN im_connectors im ON im.connector_id=c.id AND im.owner_id=c.owner_id`

func scanConnector(row interface{ Scan(...any) error }) (*domain.Connector, error) {
	var c domain.Connector
	var im domain.IMConnector
	var users, chats, headers []byte
	err := row.Scan(&c.ID, &c.OwnerID, &c.Category, &c.Kind, &c.Name, &c.Enabled, &c.Status, &c.LastError, &c.CreatedAt, &c.UpdatedAt,
		&im.BotID, &im.SecretHint, &im.AgentID, &users, &chats, &im.MentionName,
		&im.WebhookURL, &headers)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
		}
		return nil, err
	}
	if err = json.Unmarshal(users, &im.AllowedUsers); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(chats, &im.AllowedChats); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(headers, &im.WebhookHeaders); err != nil {
		return nil, err
	}
	c.IM = &im
	return &c, nil
}
func (s *Repo) Connector(ctx context.Context, id, owner string) (*domain.Connector, error) {
	return scanConnector(s.db.QueryRowContext(ctx, `SELECT `+connectorColumns+connectorTable+` WHERE c.id=$1 AND c.owner_id=$2`, id, owner))
}
func (s *Repo) Connectors(ctx context.Context, owner string) ([]domain.Connector, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+connectorColumns+connectorTable+` WHERE c.owner_id=$1 ORDER BY c.created_at DESC`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Connector{}
	for rows.Next() {
		c, e := scanConnector(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}
func (s *Repo) EnabledConnectors(ctx context.Context) ([]domain.Connector, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+connectorColumns+connectorTable+` WHERE c.enabled ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Connector{}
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
	err := s.db.QueryRowContext(ctx, `SELECT secret_ciphertext FROM im_connectors WHERE connector_id=$1`, id).Scan(&b)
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
func (s *Repo) SaveConnector(ctx context.Context, c domain.Connector, sealed []byte, create bool) error {
	im := c.IM
	if im == nil {
		return errors.New("connector settings required")
	}
	users, _ := json.Marshal(im.AllowedUsers)
	chats, _ := json.Marshal(im.AllowedChats)
	if im.WebhookHeaders == nil {
		im.WebhookHeaders = map[string]string{}
	}
	headers, _ := json.Marshal(im.WebhookHeaders)
	if c.ID == "" {
		c.ID = platformdb.NewID()
	}
	if c.Category != "im" {
		return errors.New("unsupported connector category")
	}
	status := c.Status
	if status == "" {
		status = "disconnected"
		if c.Enabled && (c.Kind == "wecom_webhook" || c.Kind == "custom_webhook") {
			status = "ready"
		}
	}
	if !create {
		result, err := s.db.ExecContext(ctx, `UPDATE connectors c SET name=$3,enabled=$4,status=$5,last_error='',updated_at=now()
 WHERE c.id=$1 AND c.owner_id=$2 AND c.kind=$6`, c.ID, c.OwnerID, c.Name, c.Enabled, status, c.Kind)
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
		_, err = s.db.ExecContext(ctx, `UPDATE im_connectors SET bot_id=NULLIF($2,''),secret_ciphertext=COALESCE($3::bytea,secret_ciphertext),secret_hint=$4,
 agent_id=NULLIF($5,'')::uuid,allowed_users=$6,allowed_chats=$7,mention_name=$8,webhook_url=$10,webhook_headers=$11
 WHERE connector_id=$1 AND owner_id=$9`,
			c.ID, im.BotID, sealed, im.SecretHint, im.AgentID, users, chats, im.MentionName, c.OwnerID,
			im.WebhookURL, headers)
		return err
	}
	if c.Kind == "wecom" && len(sealed) == 0 {
		return errors.New("connector credential required")
	}
	if sealed == nil {
		sealed = []byte{}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO connectors(id,owner_id,category,kind,name,enabled,status)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, c.ID, c.OwnerID, c.Category, c.Kind, c.Name, c.Enabled, status); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO im_connectors(connector_id,owner_id,bot_id,secret_ciphertext,secret_hint,agent_id,allowed_users,allowed_chats,mention_name,webhook_url,webhook_headers)
 VALUES($1,$2,NULLIF($3,''),$4,$5,NULLIF($6,'')::uuid,$7,$8,$9,$10,$11)`,
		c.ID, c.OwnerID, im.BotID, sealed, im.SecretHint, im.AgentID, users, chats, im.MentionName,
		im.WebhookURL, headers); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Repo) DeleteConnector(ctx context.Context, id, owner string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM connectors WHERE id=$1 AND owner_id=$2`, id, owner)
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
	_, err := s.db.ExecContext(ctx, `UPDATE connectors SET status=$2,last_error=$3,connected_at=CASE WHEN $2='connected' THEN now() ELSE connected_at END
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

// EnabledConnector is for internal callers that already hold a connector ID
// rather than an acting user, such as a message pushed through a channel.
func (s *Repo) EnabledConnector(ctx context.Context, id string) (*domain.Connector, error) {
	return scanConnector(s.db.QueryRowContext(ctx, `SELECT `+connectorColumns+connectorTable+` WHERE c.id=$1 AND c.enabled`, id))
}

// RememberDestination records a chat the channel has heard from. Only callbacks
// from an allowed user reach here.
func (s *Repo) RememberDestination(ctx context.Context, connectorID, chatType, chatID string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO im_destinations(connector_id,chat_type,chat_id) VALUES($1,$2,$3)
 ON CONFLICT(connector_id,chat_type,chat_id) DO UPDATE SET last_seen_at=now()`, connectorID, chatType, chatID)
	return err
}
func (s *Repo) Destinations(ctx context.Context, connectorID, ownerID string) ([]domain.IMDestination, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT chat_type,chat_id,last_seen_at FROM im_destinations
 WHERE connector_id=$1 AND EXISTS(SELECT 1 FROM connectors WHERE id=$1 AND owner_id=$2)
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
