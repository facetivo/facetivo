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

// SnapshotTools only needs the result message ID. The transcript carries
// the full payload once. An awaiting call has no result message yet.
func (r *Repo) SnapshotTools(ctx context.Context, cid string) ([]domain.ToolCall, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT jsonb_build_object(
   'id',t.id,'conversationId',t.conversation_id,'turnId',t.turn_id,'name',t.name,
   'arguments',t.arguments,'result',CASE WHEN t.status='awaiting_input' THEN t.result END,
   'resultMessageId',r.id,'status',t.status,'errorCode',t.error_code,'version',t.version,
   'createdAt',t.created_at,'finishedAt',t.finished_at)
 FROM tool_calls t LEFT JOIN messages m ON m.id=t.id
 LEFT JOIN (
   SELECT DISTINCT ON (tool_call_id,turn_id) id,tool_call_id,turn_id FROM messages
   WHERE conversation_id=$1 AND role='tool_result'
   ORDER BY tool_call_id,turn_id,seq DESC
 ) r ON r.tool_call_id=t.id::text AND r.turn_id IS NOT DISTINCT FROM t.turn_id
 WHERE t.conversation_id=$1 ORDER BY m.seq NULLS LAST,t.created_at,t.id`, cid)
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

// A preview and its binding commit with the result. Checkpoints and the
// transcript still use the original payload.
type ResultContext struct {
	Preview, Binding    string
	Arguments, Artifact string
	messageID           string
}

// Allocate once so the model preview refers to the same tool_result message
// that the transcript and the tool's resultMessageId expose.
func (v *ResultContext) MessageID() string {
	if v.messageID == "" {
		v.messageID = platformdb.NewID()
	}
	return v.messageID
}

func (r *Repo) FinishToolCall(ctx context.Context, id, result string, status domain.ToolStatus, code string) error {
	return r.FinishToolResult(ctx, id, result, status, code, ResultContext{})
}

func (r *Repo) FinishToolResult(ctx context.Context, id, result string, status domain.ToolStatus, code string, view ResultContext) error {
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
 INSERT INTO messages(id,conversation_id,role,seq,content,status,tool_call_id,provider,model_id,reasoning_effort,context_window,version,created_at,context_content,result_binding,artifact_ref)
 SELECT $1,$2,'tool_result',c.next_message_seq,$3,'complete',$4,'','','',0,1,now(),NULLIF($5,''),NULLIF($6,''),NULLIF($7,'') FROM c`, view.MessageID(), cid, result, id, view.Preview, view.Binding, view.Artifact)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE tool_calls SET result=$2,status=$3,error_code=$4,context_arguments=NULLIF($5,''),
 finished_at=CASE WHEN $3='awaiting_input' THEN NULL ELSE now() END,version=version+1 WHERE id=$1`, id, payload, string(status), code, view.Arguments)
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

// QueryResultMessage reads only a bound dataset_ask response in the actor's
// current conversation. A call ID identifies a different message.
func (r *Repo) QueryResultMessage(ctx context.Context, actor, cid, messageID string) (arguments, binding, content string, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT t.arguments, m.result_binding, m.content
 FROM messages m JOIN conversations c ON c.id=m.conversation_id
 JOIN tool_calls t ON t.id::text=m.tool_call_id AND t.conversation_id=c.id AND t.turn_id=m.turn_id
 WHERE c.id=$1 AND c.created_by=$2 AND m.id=$3 AND m.role='tool_result'
 AND m.result_binding IS NOT NULL AND t.name='dataset_ask' AND t.status='ok'`, cid, actor, messageID).Scan(&arguments, &binding, &content)
	if errors.Is(err, sql.ErrNoRows) {
		err = platformdb.ErrNotFound
	}
	return
}
