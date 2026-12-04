package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func (r *Repo) RecordToolCall(ctx context.Context, cid, name, arguments string) (*domain.ToolCall, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	id := platformdb.NewID()
	_, err = tx.ExecContext(ctx, `WITH c AS (UPDATE conversations SET next_message_seq=next_message_seq+1 WHERE id=$2 RETURNING next_message_seq)
 INSERT INTO messages(id,conversation_id,role,seq,content,status,tool_call_id,provider,model_id,reasoning_effort,context_window,version,created_at)
 SELECT $1::uuid,$2,'tool_call',c.next_message_seq,'','complete',$1::uuid::text,'','','',0,1,now() FROM c`, id, cid)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO tool_calls(id,conversation_id,name,arguments,status) VALUES($1,$2,$3,$4,'pending')`, id, cid, name, arguments)
	if err != nil {
		return nil, err
	}
	call, err := scanTool(tx.QueryRowContext(ctx, `SELECT conversation_tool_json(t) FROM tool_calls t WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return call, nil
}
func scanTool(row scanner) (*domain.ToolCall, error) {
	var raw []byte
	if err := row.Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
		}
		return nil, err
	}
	var call domain.ToolCall
	if err := json.Unmarshal(raw, &call); err != nil {
		return nil, err
	}
	return &call, nil
}
func (r *Repo) GetToolCall(ctx context.Context, id string) (*domain.ToolCall, error) {
	return scanTool(r.db.QueryRowContext(ctx, `SELECT conversation_tool_json(t) FROM tool_calls t WHERE id=$1`, id))
}
func (r *Repo) ConversationTools(ctx context.Context, cid string) ([]domain.ToolCall, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT conversation_tool_json(t) FROM tool_calls t LEFT JOIN messages m ON m.id=t.id WHERE t.conversation_id=$1 ORDER BY m.seq NULLS LAST,t.created_at,t.id`, cid)
	return scanToolList(rows, err)
}

func (r *Repo) TurnTools(ctx context.Context, turnID string) ([]domain.ToolCall, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT conversation_tool_json(t) FROM tool_calls t LEFT JOIN messages m ON m.id=t.id WHERE t.turn_id=$1 ORDER BY m.seq NULLS LAST,t.created_at,t.id`, turnID)
	return scanToolList(rows, err)
}

func scanToolList(rows *sql.Rows, err error) ([]domain.ToolCall, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.ToolCall, 0)
	for rows.Next() {
		call, err := scanTool(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *call)
	}
	return items, rows.Err()
}
func (r *Repo) ToolCallsByMessage(ctx context.Context, cid string) (map[string][]domain.ToolCall, error) {
	items, err := r.ConversationTools(ctx, cid)
	if err != nil {
		return nil, err
	}
	out := map[string][]domain.ToolCall{}
	for _, call := range items {
		out[call.ID] = append(out[call.ID], call)
	}
	return out, nil
}

func (r *Repo) FinishToolCall(ctx context.Context, id, result string, status domain.ToolStatus, code string) error {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cid, old string
	err = tx.QueryRowContext(ctx, `SELECT conversation_id FROM tool_calls WHERE id=$1`, id).Scan(&cid)
	if errors.Is(err, sql.ErrNoRows) {
		return platformdb.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := r.lockConversation(ctx, tx, cid); err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `SELECT status FROM tool_calls WHERE id=$1 FOR UPDATE`, id).Scan(&old)
	if errors.Is(err, sql.ErrNoRows) {
		return platformdb.ErrNotFound
	}
	if err != nil {
		return err
	}
	if old != "pending" && old != "awaiting_input" {
		return platformdb.ErrConflict
	}
	payload := result
	if status != domain.ToolAwaiting {
		payload = ""
		_, err = tx.ExecContext(ctx, `WITH c AS (UPDATE conversations SET next_message_seq=next_message_seq+1 WHERE id=$2 RETURNING next_message_seq)
 INSERT INTO messages(id,conversation_id,role,seq,content,status,tool_call_id,provider,model_id,reasoning_effort,context_window,version,created_at)
 SELECT $1,$2,'tool_result',c.next_message_seq,$3,'complete',$4,'','','',0,1,now() FROM c`, platformdb.NewID(), cid, result, id)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE tool_calls SET result=$2,status=$3,error_code=$4,
 finished_at=CASE WHEN $3='awaiting_input' THEN NULL ELSE now() END,version=version+1 WHERE id=$1`, id, payload, string(status), code)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (r *Repo) PendingQuestion(ctx context.Context, cid string) (*domain.ToolCall, error) {
	call, err := scanTool(r.db.QueryRowContext(ctx, `SELECT conversation_tool_json(t) FROM tool_calls t WHERE conversation_id=$1 AND status='awaiting_input' ORDER BY created_at DESC LIMIT 1`, cid))
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, nil
	}
	return call, err
}

func (r *Repo) AppendToolMessage(ctx context.Context, in domain.Message) (*domain.Message, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if in.ID == "" {
		in.ID = platformdb.NewID()
	}
	_, err = tx.ExecContext(ctx, `WITH c AS (UPDATE conversations SET next_message_seq=next_message_seq+1 WHERE id=$2 RETURNING next_message_seq)
 INSERT INTO messages(id,conversation_id,role,seq,content,status,tool_call_id,provider,model_id,reasoning_effort,context_window,version,created_at)
 SELECT $1,$2,$3,c.next_message_seq,$4,'complete',$5,'','','',0,1,now() FROM c`, in.ID, in.ConversationID, string(in.Role), in.Content, in.ToolCallID)
	if err != nil {
		return nil, err
	}
	m, err := scanMessage(tx.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id=$1`, in.ID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return m, nil
}
