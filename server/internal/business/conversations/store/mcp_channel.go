package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (r *Repo) ReserveMCPChannelDelivery(ctx context.Context, conversationID, actorID, requestID string, hash []byte) (string, bool, error) {
	var status string
	err := r.db.QueryRowContext(ctx, `INSERT INTO mcp_channel_deliveries(conversation_id,actor_id,request_id,payload_hash)
		VALUES($1,$2,$3,$4) ON CONFLICT(conversation_id,actor_id,request_id) DO NOTHING RETURNING status`,
		conversationID, actorID, requestID, hash).Scan(&status)
	if !errors.Is(err, sql.ErrNoRows) {
		return status, err == nil, err
	}
	var samePayload bool
	err = r.db.QueryRowContext(ctx, `SELECT status,payload_hash=$4 FROM mcp_channel_deliveries
		WHERE conversation_id=$1 AND actor_id=$2 AND request_id=$3`, conversationID, actorID, requestID, hash).Scan(&status, &samePayload)
	if err != nil {
		return "", false, err
	}
	if !samePayload {
		return "", false, httpx.ErrConflict
	}
	return status, false, nil
}

func (r *Repo) FinishMCPChannelDelivery(ctx context.Context, conversationID, actorID, requestID, status string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE mcp_channel_deliveries SET status=$4
		WHERE conversation_id=$1 AND actor_id=$2 AND request_id=$3`, conversationID, actorID, requestID, status)
	return err
}
