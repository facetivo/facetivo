package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

var ErrLeaseLost = errors.New("turn lease lost")
var ErrResync = errors.New("event cursor requires resync")

type leaseKey struct{}
type settlementKey struct{}
type lease struct {
	ID, Token string
	Step      int
}

func WithTurnLease(ctx context.Context, turn *domain.Turn) context.Context {
	return context.WithValue(ctx, leaseKey{}, lease{turn.ID, turn.LeaseToken, turn.StepIndex})
}
func TurnStep(ctx context.Context) int {
	value, _ := ctx.Value(leaseKey{}).(lease)
	return value.Step
}

type fencedDatabase struct{ *sql.DB }

func (d fencedDatabase) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if _, ok := ctx.Value(leaseKey{}).(lease); !ok {
		return d.DB.ExecContext(ctx, query, args...)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

func (d fencedDatabase) BeginTx(ctx context.Context, options *sql.TxOptions) (*sql.Tx, error) {
	tx, err := d.DB.BeginTx(ctx, options)
	if err != nil {
		return nil, err
	}
	if value, ok := ctx.Value(leaseKey{}).(lease); ok && (options == nil || !options.ReadOnly) {
		_, err = tx.ExecContext(ctx, `SELECT set_config('app.turn_id',$1,true), set_config('app.lease_token',$2,true)`, value.ID, value.Token)
		if err == nil {
			var cid string
			err = tx.QueryRowContext(ctx, `SELECT conversation_id FROM conversation_turns WHERE id=$1`, value.ID).Scan(&cid)
			if err == nil {
				_, err = tx.ExecContext(ctx, `SELECT conversation_assert_lease($1,$2)`, cid, value.ID)
			}
			if err == nil && ctx.Value(settlementKey{}) != true {
				var cancelled bool
				err = tx.QueryRowContext(ctx, `SELECT cancel_requested_at IS NOT NULL FROM conversation_turns WHERE id=$1`, value.ID).Scan(&cancelled)
				if err == nil && cancelled {
					err = ErrConflict
				}
			}
		}
		if err != nil {
			tx.Rollback()
			if isSerializationFailure(err) || errors.Is(err, sql.ErrNoRows) {
				return nil, ErrLeaseLost
			}
			return nil, err
		}
	}
	return tx, nil
}
func (s *Store) beginWrite(ctx context.Context) (*sql.Tx, error) {
	return s.db.BeginTx(context.WithValue(ctx, settlementKey{}, true), nil)
}

func (s *Store) beginMessageWrite(ctx context.Context, id string) (*sql.Tx, error) {
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return nil, err
	}
	var cid string
	err = tx.QueryRowContext(ctx, `SELECT conversation_id FROM messages WHERE id=$1`, id).Scan(&cid)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	if err == nil {
		err = s.lockConversation(ctx, tx, cid)
	}
	if err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (s *Store) lockConversation(ctx context.Context, tx *sql.Tx, cid string) error {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM conversations WHERE id=$1 FOR UPDATE`, cid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (s *Store) beginControl(ctx context.Context, cid string) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	var id string
	err = tx.QueryRowContext(ctx, `SELECT id FROM conversations WHERE id=$1 FOR UPDATE`, cid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `SELECT set_config('app.turn_control','1',true)`)
	}
	if err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

type snapshotDB struct{ *sql.Tx }

func (s snapshotDB) Conn(context.Context) (*sql.Conn, error) {
	return nil, errors.New("snapshot is read only")
}

func (s snapshotDB) BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error) {
	return nil, errors.New("snapshot is read only")
}
func (s *Store) ReadSnapshot(ctx context.Context, read func(*Store) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := read(&Store{db: snapshotDB{tx}}); err != nil {
		return err
	}
	return tx.Commit()
}

func scanTurn(row scanner) (*domain.Turn, error) {
	var raw []byte
	var actor, locale string
	var token sql.NullString
	if err := row.Scan(&raw, &actor, &locale, &token); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var turn domain.Turn
	if err := json.Unmarshal(raw, &turn); err != nil {
		return nil, err
	}
	turn.ActorID, turn.Locale, turn.LeaseToken = actor, locale, token.String
	return &turn, nil
}

const turnColumns = `conversation_turn_json(t),t.actor_id,t.locale,t.lease_token`

func (s *Store) GetTurn(ctx context.Context, id string) (*domain.Turn, error) {
	return scanTurn(s.db.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM conversation_turns t WHERE id=$1`, id))
}
func (s *Store) LatestTurn(ctx context.Context, cid string) (*domain.Turn, error) {
	t, err := scanTurn(s.db.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM conversation_turns t WHERE conversation_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, cid))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return t, err
}
func (s *Store) SubmitTurn(ctx context.Context, cid, actor, key, content, locale string) (*domain.Turn, *domain.Message, error) {
	tx, err := s.beginControl(ctx, cid)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	t, err := scanTurn(tx.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM conversation_turns t WHERE conversation_id=$1 AND client_message_id=$2`, cid, key))
	if err == nil {
		m, e := scanMessage(tx.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id=$1`, t.UserMessageID))
		if e != nil {
			return nil, nil, e
		}
		if m.Content != content {
			return nil, nil, ErrConflict
		}
		return t, m, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, nil, err
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM conversation_turns WHERE conversation_id=$1 AND status IN ('queued','running','waiting'))`, cid).Scan(&active); err != nil {
		return nil, nil, err
	}
	if active {
		return nil, nil, ErrConflict
	}
	tid, mid := newID(), newID()
	_, err = tx.ExecContext(ctx, `INSERT INTO conversation_turns(id,conversation_id,user_message_id,client_message_id,actor_id,locale,status) VALUES($1,$2,$3,$4,$5,$6,'queued')`, tid, cid, mid, key, actor, locale)
	if err != nil {
		return nil, nil, err
	}
	_, err = tx.ExecContext(ctx, `WITH c AS (UPDATE conversations SET next_message_seq=next_message_seq+1,updated_at=now() WHERE id=$2 RETURNING *)
 INSERT INTO messages(id,conversation_id,turn_id,step_index,role,seq,content,status,provider,model_id,reasoning_effort,context_window,version,created_at)
 SELECT $1,c.id,$3,0,'user',c.next_message_seq,$4,'complete',COALESCE((SELECT name FROM providers WHERE id=c.provider_id),''),c.model_id,c.reasoning_effort,c.context_window,1,now() FROM c`, mid, cid, tid, content)
	if err != nil {
		return nil, nil, err
	}
	t, err = scanTurn(tx.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM conversation_turns t WHERE id=$1`, tid))
	if err != nil {
		return nil, nil, err
	}
	m, err := scanMessage(tx.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id=$1`, mid))
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return t, m, nil
}

func (s *Store) ClaimTurn(ctx context.Context) (*domain.Turn, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var cid, tid string
	err = tx.QueryRowContext(ctx, `SELECT c.id,t.id FROM conversation_turns t JOIN conversations c ON c.id=t.conversation_id
 WHERE t.status='queued' ORDER BY t.created_at,t.id FOR UPDATE OF c SKIP LOCKED LIMIT 1`).Scan(&cid, &tid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t, err := scanTurn(tx.QueryRowContext(ctx, `UPDATE conversation_turns t SET status='running',lease_token=$2,
 heartbeat_at=now(),lease_expires_at=now()+interval '30 seconds',version=version+1,updated_at=now()
 WHERE id=$1 AND status='queued' RETURNING `+turnColumns, tid, newID()))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return t, nil
}
func (s *Store) HeartbeatTurn(ctx context.Context, turn *domain.Turn) (bool, error) {
	tx, err := s.beginControl(ctx, turn.ConversationID)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var cancelled bool
	err = tx.QueryRowContext(ctx, `UPDATE conversation_turns SET heartbeat_at=now(),lease_expires_at=now()+interval '30 seconds'
 WHERE id=$1 AND lease_token=$2 AND status='running' AND lease_expires_at>clock_timestamp()
 RETURNING cancel_requested_at IS NOT NULL`, turn.ID, turn.LeaseToken).Scan(&cancelled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrLeaseLost
	}
	if err != nil {
		return false, err
	}
	return cancelled, tx.Commit()
}
func (s *Store) AdvanceTurn(ctx context.Context, step int) error {
	value, ok := ctx.Value(leaseKey{}).(lease)
	if !ok {
		return nil
	}
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `UPDATE conversation_turns SET step_index=$2,version=version+1,updated_at=now() WHERE id=$1`, value.ID, step)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) FinishTurn(ctx context.Context, turn *domain.Turn, status domain.TurnStatus, code, message string) error {
	tx, err := s.beginWrite(WithTurnLease(ctx, turn))
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cancelled bool
	if err := tx.QueryRowContext(ctx, `SELECT cancel_requested_at IS NOT NULL FROM conversation_turns WHERE id=$1`, turn.ID).Scan(&cancelled); err != nil {
		return err
	}
	if cancelled {
		status, code, message = domain.TurnCancelled, "user_cancelled", ""
	}
	if status != domain.TurnWaiting {
		if err := settleOpen(ctx, tx, turn.ID, string(status), code); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE conversation_turns SET status=$2,error_code=$3,error_message=$4,lease_token=NULL,
 lease_expires_at=NULL,heartbeat_at=NULL,version=version+1,updated_at=now() WHERE id=$1`, turn.ID, string(status), code, message)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func settleOpen(ctx context.Context, tx *sql.Tx, tid, status, code string) error {
	toolStatus := "interrupted"
	if status == "cancelled" {
		toolStatus = "cancelled"
	}
	_, err := tx.ExecContext(ctx, `UPDATE messages m SET content=m.content || COALESCE((SELECT string_agg(content,'' ORDER BY seq) FROM message_chunks WHERE message_id=m.id),''),
 status='partial',error_code=$2,version=version+1 WHERE turn_id=$1 AND status='streaming'`, tid, code)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM message_chunks WHERE message_id IN(SELECT id FROM messages WHERE turn_id=$1 AND status<>'streaming')`, tid)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `WITH pending AS (
 SELECT t.id,t.conversation_id,row_number() OVER(ORDER BY m.seq,t.id) AS offset
 FROM tool_calls t JOIN messages m ON m.id=t.id
 WHERE t.turn_id=$1 AND t.status IN ('pending','awaiting_input')
 AND NOT EXISTS(SELECT 1 FROM messages r WHERE r.role='tool_result' AND r.tool_call_id=t.id::text)),
 c AS (UPDATE conversations SET next_message_seq=next_message_seq+(SELECT count(*) FROM pending)
 WHERE id=(SELECT conversation_id FROM conversation_turns WHERE id=$1) RETURNING id,next_message_seq)
 INSERT INTO messages(id,conversation_id,turn_id,step_index,role,seq,content,status,tool_call_id)
 SELECT gen_random_uuid(),c.id,$1,(SELECT step_index FROM conversation_turns WHERE id=$1),'tool_result',
 c.next_message_seq-(SELECT count(*) FROM pending)+p.offset,jsonb_build_object('error',$2::text)::text,'complete',p.id::text FROM pending p JOIN c ON c.id=p.conversation_id`, tid, code)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE tool_calls SET status=$2,result='',error_code=$3,finished_at=now(),version=version+1 WHERE turn_id=$1 AND status IN ('pending','awaiting_input')`, tid, toolStatus, code)
	return err
}
func (s *Store) CancelTurn(ctx context.Context, turn *domain.Turn) (*domain.Turn, error) {
	tx, err := s.beginControl(ctx, turn.ConversationID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t, err := scanTurn(tx.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM conversation_turns t WHERE id=$1 FOR UPDATE`, turn.ID))
	if err != nil {
		return nil, err
	}
	switch t.Status {
	case domain.TurnQueued, domain.TurnWaiting:
		if err := settleOpen(ctx, tx, t.ID, "cancelled", "user_cancelled"); err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `UPDATE conversation_turns SET status='cancelled',cancel_requested_at=COALESCE(cancel_requested_at,now()),
 error_code='user_cancelled',version=version+1,updated_at=now(),lease_token=NULL,lease_expires_at=NULL WHERE id=$1`, t.ID)
	case domain.TurnRunning:
		_, err = tx.ExecContext(ctx, `UPDATE conversation_turns SET cancel_requested_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND cancel_requested_at IS NULL`, t.ID)
	}
	if err != nil {
		return nil, err
	}
	t, err = scanTurn(tx.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM conversation_turns t WHERE id=$1`, t.ID))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return t, nil
}
func (s *Store) InterruptExpiredTurns(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM conversation_turns WHERE status='running' AND lease_expires_at<=clock_timestamp() ORDER BY created_at LIMIT 100`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		t, err := s.GetTurn(ctx, id)
		if err != nil {
			return err
		}
		tx, err := s.beginControl(ctx, t.ConversationID)
		if err != nil {
			return err
		}
		var expired bool
		err = tx.QueryRowContext(ctx, `SELECT status='running' AND lease_expires_at<=clock_timestamp() FROM conversation_turns WHERE id=$1 FOR UPDATE`, id).Scan(&expired)
		if err != nil {
			tx.Rollback()
			return err
		}
		if !expired {
			tx.Rollback()
			continue
		}
		if err := settleOpen(ctx, tx, id, "interrupted", "lease_expired"); err != nil {
			tx.Rollback()
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE conversation_turns SET status='interrupted',error_code='lease_expired',lease_token=NULL,
 lease_expires_at=NULL,heartbeat_at=NULL,version=version+1,updated_at=now() WHERE id=$1`, id)
		if err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

type RespondInput struct {
	RequestID       string  `json:"requestId"`
	ExpectedVersion int64   `json:"expectedVersion"`
	Action          string  `json:"action"`
	Content         *string `json:"content,omitempty"`
}

func (s *Store) RespondInteraction(ctx context.Context, call *domain.ToolCall, in RespondInput) (*domain.Turn, error) {
	tx, err := s.beginControl(ctx, call.ConversationID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var version int64
	var status, tid string
	var request sql.NullString
	var body, replay []byte
	err = tx.QueryRowContext(ctx, `SELECT version,status,COALESCE(turn_id::text,''),response_request_id,response_body,response_turn FROM tool_calls WHERE id=$1 FOR UPDATE`, call.ID).Scan(&version, &status, &tid, &request, &body, &replay)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	if request.Valid {
		var a, b any
		if err := json.Unmarshal(body, &a); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(encoded, &b); err != nil {
			return nil, err
		}
		aa, _ := json.Marshal(a)
		bb, _ := json.Marshal(b)
		if request.String != in.RequestID || string(aa) != string(bb) {
			return nil, ErrConflict
		}
		var t domain.Turn
		if err := json.Unmarshal(replay, &t); err != nil {
			return nil, err
		}
		return &t, nil
	}
	if status != "awaiting_input" || version != in.ExpectedVersion || tid == "" {
		return nil, ErrConflict
	}
	var waiting bool
	if err := tx.QueryRowContext(ctx, `SELECT status='waiting' AND cancel_requested_at IS NULL FROM conversation_turns WHERE id=$1 FOR UPDATE`, tid).Scan(&waiting); err != nil {
		return nil, err
	}
	if !waiting {
		return nil, ErrConflict
	}
	content := `{"skipped":true}`
	if in.Action == "answer" {
		content = *in.Content
	}
	_, err = tx.ExecContext(ctx, `WITH c AS (UPDATE conversations SET next_message_seq=next_message_seq+1 WHERE id=$2 RETURNING next_message_seq)
 INSERT INTO messages(id,conversation_id,turn_id,step_index,role,seq,content,status,tool_call_id,provider,model_id,reasoning_effort,context_window,version,created_at)
 SELECT $1,$2,$3,(SELECT step_index FROM conversation_turns WHERE id=$3),'tool_result',c.next_message_seq,$4,'complete',$5,'','','',0,1,now() FROM c`, newID(), call.ConversationID, tid, content, call.ID)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE tool_calls SET status='ok',result='',version=version+1,finished_at=now(),response_request_id=$2,response_body=$3 WHERE id=$1`, call.ID, in.RequestID, encoded)
	if err != nil {
		return nil, err
	}
	t, err := scanTurn(tx.QueryRowContext(ctx, `UPDATE conversation_turns t SET status='queued',version=version+1,updated_at=now() WHERE id=$1 RETURNING `+turnColumns, tid))
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(t)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tool_calls SET response_turn=$2 WHERE id=$1`, call.ID, payload); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return t, nil
}
func (s *Store) ConversationCursor(ctx context.Context, cid string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT event_cursor FROM conversations WHERE id=$1`, cid).Scan(&n)
	return n, err
}
func (s *Store) ConversationEvents(ctx context.Context, cid string, after int64) ([]domain.StoredEvent, error) {
	var events []domain.StoredEvent
	err := s.ReadSnapshot(ctx, func(read *Store) error {
		latest, err := read.ConversationCursor(ctx, cid)
		if err != nil {
			return err
		}
		if after < 0 || after > latest {
			return ErrResync
		}
		rows, err := read.db.QueryContext(ctx, `SELECT cursor,data FROM conversation_events WHERE conversation_id=$1 AND cursor>$2 ORDER BY cursor LIMIT 256`, cid, after)
		if err != nil {
			return err
		}
		defer rows.Close()
		next := after + 1
		for rows.Next() {
			var e domain.StoredEvent
			if err := rows.Scan(&e.Cursor, &e.Data); err != nil {
				return err
			}
			if e.Cursor != next {
				return ErrResync
			}
			next++
			events = append(events, e)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(events) == 0 && latest > after {
			return ErrResync
		}
		return nil
	})
	return events, err
}
func (s *Store) SnapshotMessages(ctx context.Context, cid string) ([]domain.Message, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT conversation_message_json(m) FROM messages m WHERE conversation_id=$1 ORDER BY seq`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.Message, 0)
	for rows.Next() {
		var raw []byte
		var m domain.Message
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

func (s *Store) SetReasoningSignature(ctx context.Context, id, signature string) error {
	tx, err := s.beginMessageWrite(ctx, id)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET reasoning_signature=$2 WHERE id=$1`, id, signature); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) EmitContext(ctx context.Context, cid string, usage *domain.ContextUsage) error {
	payload, err := json.Marshal(map[string]any{"context": usage})
	if err != nil {
		return err
	}
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT conversation_emit($1,'context.upsert',$2::jsonb)`, cid, payload); err != nil {
		return err
	}
	return tx.Commit()
}

const TurnLeaseDuration = 30 * time.Second
