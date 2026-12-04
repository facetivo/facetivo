package connectors

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

const connectorColumns = `c.id::text,COALESCE(c.owner_id::text,''),COALESCE(c.group_id::text,''),c.category,c.kind,c.name,c.enabled,c.status,c.last_error,c.created_at,c.updated_at,
 COALESCE(im.bot_id,''),COALESCE(im.secret_hint,''),COALESCE(im.allowed_chats,'[]'),COALESCE(im.mention_name,'')`
const connectorTable = ` FROM connectors c LEFT JOIN im_connectors im ON im.connector_id=c.id`

// The creator owns a personal connector. A team connector belongs to its workspace.
const connectorScope = `c.group_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid AND (c.group_id IS NOT NULL OR c.owner_id=NULLIF($1,'')::uuid)`

func scanConnector(row interface{ Scan(...any) error }) (*domain.Connector, error) {
	var c domain.Connector
	var im domain.IMConnector
	var chats []byte
	err := row.Scan(&c.ID, &c.OwnerID, &c.GroupID, &c.Category, &c.Kind, &c.Name, &c.Enabled, &c.Status, &c.LastError, &c.CreatedAt, &c.UpdatedAt,
		&im.BotID, &im.SecretHint, &chats, &im.MentionName)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
		}
		return nil, err
	}
	if err = json.Unmarshal(chats, &im.AllowedChats); err != nil {
		return nil, err
	}
	c.IM = &im
	return &c, nil
}
func (s *Repo) Connector(ctx context.Context, id, actor string) (*domain.Connector, error) {
	return scanConnector(s.db.QueryRowContext(ctx, `SELECT `+connectorColumns+connectorTable+` WHERE `+connectorScope+` AND c.id=$3`, actor, workspace.Group(ctx), id))
}
func (s *Repo) Connectors(ctx context.Context, actor string) ([]domain.Connector, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+connectorColumns+connectorTable+` WHERE `+connectorScope+` ORDER BY c.created_at DESC`, actor, workspace.Group(ctx))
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
func (s *Repo) activeWeComConnectors(ctx context.Context) ([]domain.Connector, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+connectorColumns+connectorTable+`
 WHERE c.enabled AND c.kind='wecom' AND c.status NOT IN ('invalid_credentials','replaced') ORDER BY c.id`)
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

func (s *Repo) outboundCredential(ctx context.Context, id, actorID, fingerprint string) (kind string, sealed []byte, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT c.kind,im.secret_ciphertext`+
		connectorTable+` WHERE `+connectorScope+` AND c.id=$3 AND c.enabled AND c.kind IN ('wecom_webhook','custom_webhook')
 AND sha256(im.secret_ciphertext)=decode($4,'hex')
 AND EXISTS (SELECT 1 FROM users u WHERE u.id=NULLIF($1,'')::uuid AND u.status='active' AND u.deleted_at IS NULL
  AND (c.group_id IS NULL OR EXISTS (SELECT 1 FROM groups g WHERE g.id=c.group_id
   AND (g.everyone OR EXISTS (SELECT 1 FROM group_members m WHERE m.group_id=g.id AND m.user_id=u.id)))))`,
		actorID, workspace.Group(ctx), id, fingerprint).Scan(&kind, &sealed)
	return kind, sealed, err
}
func (s *Repo) ConnectorSecret(ctx context.Context, id string) ([]byte, error) {
	var b []byte
	err := s.db.QueryRowContext(ctx, `SELECT secret_ciphertext FROM im_connectors WHERE connector_id=$1`, id).Scan(&b)
	return b, err
}

// Each live bot needs a session-level lock. Keep that long-lived session outside
// the shared request pool so other requests can still run with every bot online.
func (s *Repo) ConnectorLease(ctx context.Context, keys ...string) (func(), bool, error) {
	pooled, err := s.db.Conn(ctx)
	if err != nil {
		return nil, false, err
	}
	var config *pgx.ConnConfig
	err = pooled.Raw(func(raw any) error {
		conn, ok := raw.(*stdlib.Conn)
		if !ok {
			return errors.New("connector leases require PostgreSQL")
		}
		config = conn.Conn().Config()
		return nil
	})
	_ = pooled.Close()
	if err != nil {
		return nil, false, err
	}
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return nil, false, err
	}
	release := func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = conn.Close(releaseCtx)
	}
	for _, key := range keys {
		var ok bool
		if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,0))`, key).Scan(&ok); err != nil || !ok {
			release()
			return nil, false, err
		}
	}
	return release, true, nil
}
func (s *Repo) SaveConnector(ctx context.Context, c domain.Connector, sealed []byte, create bool) error {
	im := c.IM
	if im == nil {
		return errors.New("connector settings required")
	}
	chats, _ := json.Marshal(im.AllowedChats)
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
	if create && len(sealed) == 0 {
		return errors.New("connector credential required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !create {
		result, err := tx.ExecContext(ctx, `UPDATE connectors c SET name=$3,enabled=$4,status=$5,last_error='',updated_at=now()
 WHERE c.id=$1 AND c.owner_id IS NOT DISTINCT FROM NULLIF($2,'')::uuid AND c.kind=$6 AND c.group_id IS NOT DISTINCT FROM NULLIF($7,'')::uuid`,
			c.ID, c.OwnerID, c.Name, c.Enabled, status, c.Kind, c.GroupID)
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
		if c.Kind == "wecom" {
			var changed, hasRecipients bool
			err := tx.QueryRowContext(ctx, `SELECT bot_id IS DISTINCT FROM $2,
 EXISTS (SELECT 1 FROM im_destinations WHERE connector_id=$1)
 FROM im_connectors WHERE connector_id=$1`, c.ID, im.BotID).Scan(&changed, &hasRecipients)
			if err != nil {
				return err
			}
			if changed && hasRecipients {
				return httpx.ValidationError(map[string]string{"botId": "This bot has known recipients. Create a connection for the new bot."})
			}
			if changed && len(sealed) == 0 {
				return httpx.ValidationError(map[string]string{"secret": "Enter the secret for the new Bot ID."})
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE im_connectors SET bot_id=NULLIF($2,''),secret_ciphertext=COALESCE($3::bytea,secret_ciphertext),secret_hint=$4,
 allowed_chats=$5,mention_name=$6 WHERE connector_id=$1`,
			c.ID, im.BotID, sealed, im.SecretHint, chats, im.MentionName)
		if err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `INSERT INTO connectors(id,owner_id,category,kind,name,enabled,status,group_id)
 VALUES($1,NULLIF($2,'')::uuid,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid)`, c.ID, c.OwnerID, c.Category, c.Kind, c.Name, c.Enabled, status, c.GroupID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO im_connectors(connector_id,bot_id,secret_ciphertext,secret_hint,allowed_chats,mention_name)
 VALUES($1,NULLIF($2,''),$3,$4,$5,$6)`,
			c.ID, im.BotID, sealed, im.SecretHint, chats, im.MentionName); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Repo) DeleteConnector(ctx context.Context, id, actor string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM connectors c WHERE `+connectorScope+` AND c.id=$3`, actor, workspace.Group(ctx), id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return platformdb.ErrNotFound
	}
	if err := DetachInboundTriggers(ctx, tx, id, "wecom"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM integration_bindings WHERE connection_id=$1 AND kind='send'`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DetachInboundTriggers preserves the editable trigger and completed run snapshots after its connection is deleted.
func DetachInboundTriggers(ctx context.Context, tx *sql.Tx, connectionID, kind string) error {
	_, err := tx.ExecContext(ctx, `WITH detached AS (
 UPDATE integration_bindings SET connection_id=NULL, enabled=false, updated_at=now(),
 config=jsonb_set(config-'connectionId', '{enabled}', 'false') WHERE connection_id=$1 AND kind=$2 RETURNING id
 )
 UPDATE integration_runs r SET status='skipped',retryable=false,lease_token=NULL,
 error='The connection was removed. Select a connection for this trigger.'
 FROM detached WHERE r.binding_id=detached.id AND r.status='pending' AND r.lease_token IS NULL`, connectionID, kind)
	return err
}
func (s *Repo) ConnectorStatus(ctx context.Context, id string, updatedAt time.Time, status, reason string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE connectors SET status=$2,last_error=$3,connected_at=CASE WHEN $2='connected' THEN now() ELSE connected_at END
 WHERE id=$1 AND updated_at=$4 AND enabled AND status NOT IN ('invalid_credentials','replaced')`, id, status, reason, updatedAt)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed == 0 {
		return platformdb.ErrNotFound
	}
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

// RememberDestination records a chat observed by this authenticated bot revision.
func (s *Repo) RememberDestination(ctx context.Context, connectorID string, revision time.Time, chatType, chatID string) error {
	result, err := s.db.ExecContext(ctx, `INSERT INTO im_destinations(connector_id,chat_type,chat_id)
 SELECT id,$2,$3 FROM connectors WHERE id=$1 AND updated_at=$4 AND enabled FOR SHARE
 ON CONFLICT(connector_id,chat_type,chat_id) DO UPDATE SET last_seen_at=now()`, connectorID, chatType, chatID, revision)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return platformdb.ErrNotFound
	}
	return err
}
func (s *Repo) Destinations(ctx context.Context, connectorID, actorID string, availableOnly bool) ([]domain.IMDestination, error) {
	rows, err := s.db.QueryContext(ctx, `WITH observed AS (
 SELECT d.chat_type,d.chat_id,d.last_seen_at,
   (d.chat_type='single' OR (d.chat_type='group' AND im.allowed_chats ? d.chat_id)) AS approved
 FROM im_destinations d JOIN connectors c ON c.id=d.connector_id JOIN im_connectors im ON im.connector_id=c.id
 WHERE c.id=$3 AND `+connectorScope+`
 ), discovered AS (
 SELECT * FROM observed WHERE NOT approved AND NOT $4 ORDER BY last_seen_at DESC,chat_type,chat_id LIMIT 200
 )
 SELECT * FROM observed WHERE approved UNION ALL SELECT * FROM discovered
 ORDER BY approved DESC,last_seen_at DESC,chat_type,chat_id`, actorID, workspace.Group(ctx), connectorID, availableOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.IMDestination{}
	for rows.Next() {
		var item domain.IMDestination
		if err := rows.Scan(&item.ChatType, &item.ChatID, &item.LastSeenAt, &item.Approved); err != nil {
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
