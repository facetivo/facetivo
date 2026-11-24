package conversations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

const channelColumns = `id::text, conversation_id::text, connector_id::text, chat_type, chat_id,
 condition, created_at, updated_at`

func scanChannel(row interface{ Scan(...any) error }) (*domain.ConversationChannel, error) {
	var item domain.ConversationChannel
	err := row.Scan(&item.ID, &item.ConversationID, &item.ChannelID, &item.ChatType,
		&item.ChatID, &item.Condition, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan conversation channel: %w", err)
	}
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return &item, nil
}

func (r *Repo) Channels(ctx context.Context, conversationID string) ([]domain.ConversationChannel, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+channelColumns+` FROM conversation_channels
 WHERE conversation_id=$1 ORDER BY created_at, id`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("list conversation channels: %w", err)
	}
	defer rows.Close()
	items := []domain.ConversationChannel{}
	for rows.Next() {
		item, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

func (r *Repo) BindChannel(ctx context.Context, conversationID string,
	in domain.ConversationChannelInput) (*domain.ConversationChannel, error) {
	now := time.Now().UTC().Truncate(time.Second)
	row := r.db.QueryRowContext(ctx, `INSERT INTO conversation_channels
 (id, conversation_id, connector_id, chat_type, chat_id, condition, created_at, updated_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$7)
 ON CONFLICT (conversation_id, connector_id, chat_type, chat_id)
 DO UPDATE SET condition=EXCLUDED.condition, updated_at=EXCLUDED.updated_at
 RETURNING `+channelColumns,
		platformdb.NewID(), conversationID, in.ChannelID, in.ChatType, in.ChatID, in.Condition, now)
	return scanChannel(row)
}

func (r *Repo) UpdateChannel(ctx context.Context, conversationID, id string,
	in domain.ConversationChannelInput) (*domain.ConversationChannel, error) {
	row := r.db.QueryRowContext(ctx, `UPDATE conversation_channels
 SET connector_id=$3, chat_type=$4, chat_id=$5, condition=$6, updated_at=now()
 WHERE id=$1 AND conversation_id=$2 RETURNING `+channelColumns,
		id, conversationID, in.ChannelID, in.ChatType, in.ChatID, in.Condition)
	return scanChannel(row)
}

func (r *Repo) DeleteChannel(ctx context.Context, conversationID, id string) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM conversation_channels WHERE id=$1 AND conversation_id=$2`,
		id, conversationID)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return platformdb.ErrNotFound
	}
	return nil
}
