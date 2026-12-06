package store

import (
	"context"
	"errors"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

func (r *Repo) QueueOAuth(ctx context.Context, call *domain.ToolCall, actorID string, version int64) error {
	tx, err := r.beginControl(ctx, call.ConversationID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE tool_calls SET status='pending', resume_oauth=result, result='', version=version+1
		WHERE id=$1 AND turn_id=$2 AND status='awaiting_input' AND version=$3`, call.ID, call.TurnID, version)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return platformdb.ErrConflict
	}
	result, err = tx.ExecContext(ctx, `UPDATE conversation_turns SET status='queued', version=version+1, updated_at=now()
		WHERE id=$1 AND actor_id=$2 AND status='waiting' AND cancel_requested_at IS NULL`, call.TurnID, actorID)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return platformdb.ErrConflict
	}
	return tx.Commit()
}

// TakeOAuth consumes the resume signal before I/O. A lost executor interrupts the original
// call and does not automatically replay a potentially mutating external operation.
func (r *Repo) TakeOAuth(ctx context.Context, turn *domain.Turn) (*domain.ToolCall, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := r.lockConversation(ctx, tx, turn.ConversationID); err != nil {
		return nil, err
	}
	call, err := scanTool(tx.QueryRowContext(ctx, `SELECT conversation_tool_json(t) || jsonb_build_object('result', t.resume_oauth)
		FROM tool_calls t WHERE turn_id=$1 AND status='pending' AND resume_oauth<>'' FOR UPDATE`, turn.ID))
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tool_calls SET resume_oauth='' WHERE id=$1`, call.ID); err != nil {
		return nil, err
	}
	return call, tx.Commit()
}
