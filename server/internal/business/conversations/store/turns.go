package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// ErrLeaseLost is the platform's own: the fence that refuses the write is the one that reports it,
// and two values that read alike would make errors.Is answer false for the only case that matters.
var ErrLeaseLost = platformdb.ErrLeaseLost
var ErrResync = errors.New("event cursor requires resync")
var ErrTurnBusy = fmt.Errorf("conversation already has an active turn: %w", platformdb.ErrConflict)

// A turn's writes carry the lease the platform fences on: this repository opens through
// platformdb.Fenced, so the lease has to be the one that fence reads. A second, private copy of the
// mechanism here is what produced "active turn requires fencing" — the writes were fenced, but by
// nothing that the database could see.

// WithTurnLease marks writes as belonging to this turn.
func WithTurnLease(ctx context.Context, turn *domain.Turn) context.Context {
	return platformdb.WithLease(ctx, platformdb.Lease{
		ID: turn.ID, Token: turn.LeaseToken, Step: turn.StepIndex, ActorID: turn.ActorID,
	})
}

// TurnStep is how many steps the turn has taken, for a tool that reports its own position.
func TurnStep(ctx context.Context) int {
	lease, _ := platformdb.LeaseOf(ctx)
	return lease.Step
}

func (r *Repo) beginWrite(ctx context.Context) (*sql.Tx, error) {
	return r.db.BeginTx(platformdb.Settling(ctx), nil)
}

func (r *Repo) beginMessageWrite(ctx context.Context, id string) (*sql.Tx, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, err
	}
	var cid string
	err = tx.QueryRowContext(ctx, `SELECT conversation_id FROM messages WHERE id=$1`, id).Scan(&cid)
	if errors.Is(err, sql.ErrNoRows) {
		err = platformdb.ErrNotFound
	}
	if err == nil {
		err = r.lockConversation(ctx, tx, cid)
	}
	if err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (r *Repo) lockConversation(ctx context.Context, tx *sql.Tx, cid string) error {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM conversations WHERE id=$1 FOR UPDATE`, cid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return platformdb.ErrNotFound
	}
	return err
}

func (r *Repo) beginControl(ctx context.Context, cid string) (*sql.Tx, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	var id string
	err = tx.QueryRowContext(ctx, `SELECT id FROM conversations WHERE id=$1 FOR UPDATE`, cid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = platformdb.ErrNotFound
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

// ReadSnapshot is one moment, read through the same repository: a repeatable-read transaction that
// cannot write, so a page drawn from it cannot show half a turn.
func (r *Repo) ReadSnapshot(ctx context.Context, read func(*Repo) error) error {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := read(NewRepoOn(snapshotDB{tx})); err != nil {
		return err
	}
	return tx.Commit()
}

func scanTurn(row scanner) (*domain.Turn, error) {
	var turn domain.Turn
	var source, channelTools []byte
	var token sql.NullString
	if err := row.Scan(&turn.ID, &turn.ConversationID, &turn.UserMessageID, &turn.ClientMessageID, &turn.Status,
		&turn.StepIndex, &turn.Version, &turn.CancelRequestedAt, &turn.ErrorCode, &turn.ErrorMessage, &turn.CreatedAt, &turn.UpdatedAt,
		&turn.ActorID, &turn.Locale, &token, &turn.Instructions, &source, &channelTools); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, platformdb.ErrNotFound
		}
		return nil, err
	}
	if len(source) > 0 {
		if err := json.Unmarshal(source, &turn.Source); err != nil {
			return nil, err
		}
	}
	turn.LeaseToken = token.String
	if len(channelTools) > 0 {
		if err := json.Unmarshal(channelTools, &turn.ChannelTools); err != nil {
			return nil, err
		}
	}
	return &turn, nil
}

const turnColumns = `t.id,t.conversation_id,t.user_message_id,t.client_message_id,t.status,t.step_index,t.version,
 t.cancel_requested_at,t.error_code,t.error_message,t.created_at,t.updated_at,t.actor_id,t.locale,t.lease_token,
 t.integration_instructions,t.source,t.channel_tools`

func (r *Repo) GetTurn(ctx context.Context, id string) (*domain.Turn, error) {
	return scanTurn(r.db.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM conversation_turns t WHERE id=$1`, id))
}
func (r *Repo) LatestTurn(ctx context.Context, cid string) (*domain.Turn, error) {
	t, err := scanTurn(r.db.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM conversation_turns t WHERE conversation_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, cid))
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, nil
	}
	return t, err
}

// SubmittedTurn finds an earlier request's receipt before the service resolves its references.
func (r *Repo) SubmittedTurn(ctx context.Context, cid, key string) (*domain.Turn, *domain.Message, error) {
	return submittedTurn(ctx, r.db, cid, key)
}

type turnReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func submittedTurn(ctx context.Context, reader turnReader, cid, key string) (*domain.Turn, *domain.Message, error) {
	t, err := scanTurn(reader.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM conversation_turns t WHERE conversation_id=$1 AND client_message_id=$2`, cid, key))
	if err != nil {
		return nil, nil, err
	}
	m, err := scanMessage(reader.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id=$1`, t.UserMessageID))
	return t, m, err
}

func (r *Repo) SubmitTurn(ctx context.Context, cid, actor, key, content, locale string, evidence []domain.BriefEvidence) (*domain.Turn, *domain.Message, error) {
	return r.submitTurn(ctx, cid, actor, key, content, locale, "", evidence, nil, false, "", false)
}

// SubmitInboundTurn gives the initial lease to the process that received the event, where the
// connection's reply handle lives. A replay returns the receipt without a lease.
func (r *Repo) SubmitInboundTurn(ctx context.Context, cid, actor, key, content, locale string, source domain.TurnSource) (*domain.Turn, error) {
	turn, _, err := r.SubmitChannelInbound(ctx, cid, actor, key, content, locale, "", source, "")
	return turn, err
}

func (r *Repo) SubmitChannelInbound(ctx context.Context, cid, actor, key, content, locale, instructions string,
	source domain.TurnSource, fixedPeerKey string) (*domain.Turn, *domain.Message, error) {
	return r.submitTurn(ctx, cid, actor, key, content, locale, instructions, nil, &source, true, fixedPeerKey, false)
}

// SubmitTriggeredTurn joins the ordinary durable turn queue with a trusted event source.
func (r *Repo) SubmitTriggeredTurn(ctx context.Context, cid, actor, key, content, locale, instructions string,
	source domain.TurnSource) (*domain.Turn, *domain.Message, error) {
	return r.submitTurn(ctx, cid, actor, key, content, locale, instructions, nil, &source, false, "", false)
}

// SubmitConversationReply queues a turn whose final answer can be picked up by the conversation's channel.
func (r *Repo) SubmitConversationReply(ctx context.Context, cid, actor, key, content, locale, instructions string,
	source domain.TurnSource) (*domain.Turn, *domain.Message, error) {
	return r.submitTurn(ctx, cid, actor, key, content, locale, instructions, nil, &source, false, "", true)
}

func (r *Repo) submitTurn(ctx context.Context, cid, actor, key, content, locale, instructions string, evidence []domain.BriefEvidence,
	source *domain.TurnSource, socketLease bool, fixedPeerKey string, publishReply bool) (*domain.Turn, *domain.Message, error) {
	refs := make([]domain.BriefReference, 0, len(evidence))
	for _, brief := range evidence {
		refs = append(refs, brief.BriefReference)
	}
	tx, err := r.beginControl(ctx, cid)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	t, m, err := submittedTurn(ctx, tx, cid, key)
	if err == nil {
		if (source == nil) != (t.Source == nil) || m.Content != content || t.Instructions != instructions ||
			!slices.EqualFunc(m.Briefs, refs, func(a, b domain.BriefReference) bool { return a.ID == b.ID }) {
			return nil, nil, platformdb.ErrConflict
		}
		t.LeaseToken = ""
		return t, m, nil
	}
	if !errors.Is(err, platformdb.ErrNotFound) {
		return nil, nil, err
	}
	if source != nil && source.Kind == "schedule" && !source.Test {
		if err := lockScheduledTrigger(ctx, tx, source.BindingID); err != nil {
			return nil, nil, err
		}
	}
	if fixedPeerKey != "" {
		// Claim the history for this peer in the same transaction as the first accepted turn.
		// A removed and recreated binding cannot switch the peer that owns this conversation.
		var claimed string
		err := tx.QueryRowContext(ctx, `UPDATE conversations
 SET external_peer_key=$2,version=version+CASE WHEN external_peer_key IS NULL THEN 1 ELSE 0 END
 WHERE id=$1 AND external_thread_key IS NULL AND (external_peer_key IS NULL OR external_peer_key=$2)
 RETURNING id::text`, cid, fixedPeerKey).Scan(&claimed)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, platformdb.ErrNotFound
		}
		if err != nil {
			return nil, nil, err
		}
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM conversation_turns WHERE conversation_id=$1 AND status IN ('queued','running','waiting'))`, cid).Scan(&active); err != nil {
		return nil, nil, err
	}
	if active {
		return nil, nil, ErrTurnBusy
	}
	briefJSON, err := json.Marshal(refs)
	if err != nil {
		return nil, nil, err
	}
	if evidence == nil {
		evidence = []domain.BriefEvidence{}
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return nil, nil, err
	}
	tid, mid := platformdb.NewID(), platformdb.NewID()
	status, lease := domain.TurnQueued, ""
	var origin []byte
	if source != nil {
		origin, err = json.Marshal(source)
		if err != nil {
			return nil, nil, err
		}
	}
	if socketLease {
		status, lease = domain.TurnRunning, platformdb.NewID()
	}
	_, err = tx.ExecContext(ctx, `
 INSERT INTO conversation_turns(id,conversation_id,user_message_id,client_message_id,actor_id,locale,status,source,lease_token,heartbeat_at,lease_expires_at,integration_instructions,publish_reply)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9::text,'')::uuid,
 CASE WHEN $9 <> '' THEN now() END,CASE WHEN $9 <> '' THEN now()+interval '30 seconds' END,$10,$11)`,
		tid, cid, mid, key, actor, locale, string(status), origin, lease, instructions, publishReply)
	if err != nil {
		return nil, nil, err
	}
	_, err = tx.ExecContext(ctx, `WITH c AS (UPDATE conversations SET next_message_seq=next_message_seq+1,updated_at=now() WHERE id=$2 RETURNING *)
 INSERT INTO messages(id,conversation_id,turn_id,step_index,role,seq,content,status,provider,model_id,reasoning_effort,context_window,version,created_at,briefs,brief_evidence)
 SELECT $1,c.id,$3,0,'user',c.next_message_seq,$4,'complete',COALESCE((SELECT name FROM providers WHERE id=c.provider_id),''),c.model_id,c.reasoning_effort,c.context_window,1,now(),$5,$6 FROM c`, mid, cid, tid, content, briefJSON, evidenceJSON)
	if err != nil {
		return nil, nil, err
	}
	t, err = scanTurn(tx.QueryRowContext(ctx, `SELECT `+turnColumns+` FROM conversation_turns t WHERE id=$1`, tid))
	if err != nil {
		return nil, nil, err
	}
	m, err = scanMessage(tx.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id=$1`, mid))
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return t, m, nil
}

// Serialization follows the trigger even when queued events use different conversation modes.
func lockScheduledTrigger(ctx context.Context, tx *sql.Tx, bindingID string) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('scheduled-trigger:' || $1, 0))`, bindingID); err != nil {
		return err
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM conversation_turns
 WHERE source->>'bindingId'=$1 AND source->>'kind'='schedule' AND NOT (source ? 'test')
 AND status IN ('queued','running','waiting'))`, bindingID).Scan(&active); err != nil {
		return err
	}
	if active {
		return ErrTurnBusy
	}
	return nil
}

// SaveChannelTools records only the tools added for this turn. Credentials and live handles
// never appear in the model's tool specifications.
func (r *Repo) SaveChannelTools(ctx context.Context, turnID string, tools []domain.ToolSpec) error {
	raw, err := json.Marshal(tools)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `UPDATE conversation_turns SET channel_tools=$2 WHERE id=$1`, turnID, raw)
	return err
}

func (r *Repo) ClaimTurn(ctx context.Context) (*domain.Turn, error) {
	tx, err := r.db.BeginTx(ctx, nil)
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
 WHERE id=$1 AND status='queued' RETURNING `+turnColumns, tid, platformdb.NewID()))
	if errors.Is(err, platformdb.ErrNotFound) {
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
func (r *Repo) HeartbeatTurn(ctx context.Context, turn *domain.Turn) (bool, error) {
	tx, err := r.beginControl(ctx, turn.ConversationID)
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
func (r *Repo) AdvanceTurn(ctx context.Context, step int) error {
	value, ok := platformdb.LeaseOf(ctx)
	if !ok {
		return nil
	}
	tx, err := r.beginWrite(ctx)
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
func (r *Repo) FinishTurn(ctx context.Context, turn *domain.Turn, status domain.TurnStatus, code, message string) error {
	tx, err := r.beginWrite(WithTurnLease(ctx, turn))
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
	_, err = tx.ExecContext(ctx, `UPDATE tool_calls SET status=$2,result='',resume_oauth='',error_code=$3,finished_at=now(),version=version+1 WHERE turn_id=$1 AND status IN ('pending','awaiting_input')`, tid, toolStatus, code)
	return err
}
func (r *Repo) CancelTurn(ctx context.Context, turn *domain.Turn) (*domain.Turn, error) {
	tx, err := r.beginControl(ctx, turn.ConversationID)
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
func (r *Repo) InterruptExpiredTurns(ctx context.Context) error {
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM conversation_turns WHERE status='running' AND lease_expires_at<=clock_timestamp() ORDER BY created_at LIMIT 100`)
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
		t, err := r.GetTurn(ctx, id)
		if err != nil {
			return err
		}
		tx, err := r.beginControl(ctx, t.ConversationID)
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

func (r *Repo) RespondInteraction(ctx context.Context, call *domain.ToolCall, in RespondInput) (*domain.Turn, error) {
	tx, err := r.beginControl(ctx, call.ConversationID)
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
			return nil, platformdb.ErrConflict
		}
		var t domain.Turn
		if err := json.Unmarshal(replay, &t); err != nil {
			return nil, err
		}
		return &t, nil
	}
	if status != "awaiting_input" || version != in.ExpectedVersion || tid == "" {
		return nil, platformdb.ErrConflict
	}
	var waiting bool
	if err := tx.QueryRowContext(ctx, `SELECT status='waiting' AND cancel_requested_at IS NULL FROM conversation_turns WHERE id=$1 FOR UPDATE`, tid).Scan(&waiting); err != nil {
		return nil, err
	}
	if !waiting {
		return nil, platformdb.ErrConflict
	}
	content := `{"skipped":true}`
	if in.Action == "answer" {
		content = *in.Content
	}
	_, err = tx.ExecContext(ctx, `WITH c AS (UPDATE conversations SET next_message_seq=next_message_seq+1 WHERE id=$2 RETURNING next_message_seq)
 INSERT INTO messages(id,conversation_id,turn_id,step_index,role,seq,content,status,tool_call_id,provider,model_id,reasoning_effort,context_window,version,created_at)
 SELECT $1,$2,$3,(SELECT step_index FROM conversation_turns WHERE id=$3),'tool_result',c.next_message_seq,$4,'complete',$5,'','','',0,1,now() FROM c`, platformdb.NewID(), call.ConversationID, tid, content, call.ID)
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
func (r *Repo) ConversationCursor(ctx context.Context, cid string) (int64, error) {
	var n int64
	err := r.db.QueryRowContext(ctx, `SELECT event_cursor FROM conversations WHERE id=$1`, cid).Scan(&n)
	return n, err
}

// HasActiveTurn reports whether a turn of this conversation is still being written. The index on
// the open turns makes it a lookup rather than a scan, which matters: the stream asks this every
// quarter second while it is open.
//
// A waiting turn is not being written. Its next event is caused by the person answering, and until
// they do the conversation has nothing to say — a stream held open through that silence is a socket
// and four queries a second spent on waiting for somebody to think.
func (r *Repo) HasActiveTurn(ctx context.Context, cid string) (bool, error) {
	var active bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM conversation_turns
		 WHERE conversation_id = $1 AND status IN ('queued','running'))`, cid).Scan(&active)
	if err != nil {
		return false, fmt.Errorf("read active turn: %w", err)
	}
	return active, nil
}

func (r *Repo) ConversationEvents(ctx context.Context, cid string, after int64) ([]domain.StoredEvent, error) {
	var events []domain.StoredEvent
	err := r.ReadSnapshot(ctx, func(read *Repo) error {
		var latest int64
		var externalThread bool
		err := read.db.QueryRowContext(ctx, `SELECT event_cursor,external_thread_key IS NOT NULL OR external_peer_key IS NOT NULL
 FROM conversations WHERE id=$1`, cid).Scan(&latest, &externalThread)
		if errors.Is(err, sql.ErrNoRows) {
			return platformdb.ErrNotFound
		}
		if err != nil {
			return err
		}
		if after < 0 || after > latest {
			return ErrResync
		}
		rows, err := read.db.QueryContext(ctx, `SELECT e.cursor,e.data,t.source FROM conversation_events e
 LEFT JOIN conversation_turns t ON t.conversation_id=e.conversation_id AND t.id=(e.data #>> '{turn,id}')::uuid
 WHERE e.conversation_id=$1 AND e.cursor>$2 ORDER BY e.cursor LIMIT 256`, cid, after)
		if err != nil {
			return err
		}
		defer rows.Close()
		next := after + 1
		for rows.Next() {
			var e domain.StoredEvent
			var source []byte
			if err := rows.Scan(&e.Cursor, &e.Data, &source); err != nil {
				return err
			}
			if e.Cursor != next {
				return ErrResync
			}
			next++
			if len(source) != 0 || externalThread {
				e.Data, err = integrationEventData(e.Data, source, externalThread)
				if err != nil {
					return err
				}
			}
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

// Turn sources are immutable and a linked conversation stays linked. Reading those
// fields alongside the event lets the stream retain its recorded state at each cursor.
func integrationEventData(data, source json.RawMessage, externalThread bool) (json.RawMessage, error) {
	var event map[string]json.RawMessage
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, err
	}
	var object, key string
	var value json.RawMessage
	switch {
	case len(source) != 0 && event["turn"] != nil:
		object, key, value = "turn", "source", source
	case externalThread && event["conversation"] != nil:
		object, key, value = "conversation", "externalThread", json.RawMessage("true")
	default:
		return data, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(event[object], &fields); err != nil {
		return nil, err
	}
	fields[key] = value
	encoded, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	event[object] = encoded
	return json.Marshal(event)
}
func (r *Repo) SnapshotMessages(ctx context.Context, cid string) ([]domain.Message, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT conversation_message_json(m) FROM messages m WHERE conversation_id=$1 ORDER BY seq`, cid)
	return scanSnapshotMessages(rows, err)
}

func (r *Repo) TurnMessages(ctx context.Context, turnID string) ([]domain.Message, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT conversation_message_json(m) FROM messages m WHERE turn_id=$1 ORDER BY seq`, turnID)
	return scanSnapshotMessages(rows, err)
}

func (r *Repo) FinalAssistantReply(ctx context.Context, turnID string, step int) (string, error) {
	var content string
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(string_agg(content,'' ORDER BY seq),'') FROM messages
 WHERE turn_id=$1 AND step_index=$2 AND role='assistant' AND status='complete'`, turnID, step).Scan(&content)
	return content, err
}

func scanSnapshotMessages(rows *sql.Rows, err error) ([]domain.Message, error) {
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

func (r *Repo) SetReasoningSignature(ctx context.Context, id, signature string) error {
	tx, err := r.beginMessageWrite(ctx, id)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET reasoning_signature=$2 WHERE id=$1`, id, signature); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repo) EmitContext(ctx context.Context, cid string, usage *domain.ContextUsage) error {
	payload, err := json.Marshal(map[string]any{"context": usage})
	if err != nil {
		return err
	}
	tx, err := r.beginWrite(ctx)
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
