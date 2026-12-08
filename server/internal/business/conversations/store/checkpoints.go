package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

type Checkpoint struct {
	domain.ConversationCheckpoint
	Settings   ConversationWrite
	Transcript json.RawMessage
}

const checkpointColumns = `id::text,conversation_id::text,COALESCE(agent_id::text,''),name,created_at`

func conversationSettings(conversation *domain.Conversation, assembly *domain.Assembly) ConversationWrite {
	return ConversationWrite{
		GroupID: conversation.GroupID, Title: conversation.Title, ProviderID: conversation.Provider,
		ModelID: conversation.ModelID, ContextWindow: conversation.ContextWindow,
		ReasoningEffort: conversation.ReasoningEffort, SystemPrompt: conversation.SystemPrompt,
		AgentID: conversation.AgentID, AgentName: conversation.AgentName, AgentVersion: conversation.AgentVersion,
		AgentDefaultLocale: conversation.AgentDefaultLocale, Tools: conversation.Tools, ExternalTools: conversation.ExternalTools, Asks: conversation.Asks,
		Starters: conversation.Starters, HandbookDefaults: conversation.HandbookDefaults, Assembly: assembly,
	}
}

// SaveCheckpoint captures a completed transcript and the settings used by its source
// conversation. The lock keeps the snapshot on a turn boundary.
func (r *Repo) SaveCheckpoint(ctx context.Context, actor, cid, name string) (*domain.ConversationCheckpoint, error) {
	tx, err := r.beginControl(ctx, cid)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	conversation, err := scanConversation(tx.QueryRowContext(ctx,
		`SELECT `+conversationColumns+` FROM conversations c WHERE c.id=$1 AND c.created_by=$2`, cid, actor))
	if err != nil {
		return nil, err
	}
	var lastRole, lastStatus, turnStatus string
	var through int64
	err = tx.QueryRowContext(ctx, `
 SELECT m.seq,m.role,m.status,COALESCE(t.status,'completed')
 FROM messages m LEFT JOIN conversation_turns t ON t.id=m.turn_id
 WHERE m.conversation_id=$1 AND m.replaces_through=0 AND m.role IN ('user','assistant')
 ORDER BY m.seq DESC LIMIT 1`, cid).Scan(&through, &lastRole, &lastStatus, &turnStatus)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (lastRole != "assistant" || lastStatus != "complete" || turnStatus != "completed") {
		return nil, platformdb.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `
 SELECT EXISTS(SELECT 1 FROM conversation_turns WHERE conversation_id=$1 AND status IN ('queued','running','waiting'))`,
		cid).Scan(&active); err != nil {
		return nil, err
	}
	if active {
		return nil, platformdb.ErrConflict
	}
	snapshot, err := captureCheckpoint(ctx, tx, conversation, through)
	if err != nil {
		return nil, err
	}
	settings, err := json.Marshal(snapshot.Settings)
	if err != nil {
		return nil, err
	}
	var point domain.ConversationCheckpoint
	err = tx.QueryRowContext(ctx, `
 INSERT INTO conversation_checkpoints(id,conversation_id,owner_id,agent_id,name,settings,transcript)
 VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7)
 RETURNING `+checkpointColumns, platformdb.NewID(), cid, actor, conversation.AgentID, name, settings, snapshot.Transcript).
		Scan(&point.ID, &point.ConversationID, &point.AgentID, &point.Name, &point.CreatedAt)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &point, nil
}

// DryRunCheckpoint reads the latest settled prefix without changing the original thread.
func (r *Repo) DryRunCheckpoint(ctx context.Context, conversation *domain.Conversation) (*Checkpoint, error) {
	var checkpoint *Checkpoint
	err := r.ReadSnapshot(ctx, func(read *Repo) error {
		current, err := read.GetConversation(ctx, conversation.ID)
		if err != nil {
			return err
		}
		var through int64
		err = read.db.QueryRowContext(ctx, `
 SELECT COALESCE(max(m.seq),0)
 FROM messages m LEFT JOIN conversation_turns t ON t.id=m.turn_id
 WHERE m.conversation_id=$1 AND m.role='assistant' AND m.status='complete'
   AND COALESCE(t.status,'completed')='completed'`, current.ID).Scan(&through)
		if err != nil {
			return err
		}
		checkpoint, err = captureCheckpoint(ctx, read.db, current, through)
		return err
	})
	return checkpoint, err
}

func captureCheckpoint(ctx context.Context, reader turnReader, conversation *domain.Conversation, through int64) (*Checkpoint, error) {
	var assemblyRaw []byte
	if err := reader.QueryRowContext(ctx, `SELECT assembly FROM conversations WHERE id=$1`, conversation.ID).Scan(&assemblyRaw); err != nil {
		return nil, err
	}
	assembly := decodeAssembly(assemblyRaw)
	checkpoint := &Checkpoint{Settings: conversationSettings(conversation, &assembly)}
	err := reader.QueryRowContext(ctx, `
 WITH prefix AS MATERIALIZED (
  SELECT * FROM messages WHERE conversation_id=$1 AND seq<=$2 AND replaces_through=0 AND status='complete'
 ), calls AS (
  SELECT t.* FROM tool_calls t JOIN prefix m ON m.id=t.id AND m.role='tool_call'
  WHERE t.status NOT IN ('pending','awaiting_input')
    AND EXISTS(SELECT 1 FROM prefix result WHERE result.role='tool_result' AND result.tool_call_id=t.id::text)
 )
 SELECT COALESCE(jsonb_agg(jsonb_build_object(
  'id',m.id,'role',m.role,'content',m.content,'provider',m.provider,'model_id',m.model_id,'reasoning_effort',m.reasoning_effort,
  'context_window',m.context_window,'created_at',m.created_at,'briefs',m.briefs,'tool_call_id',m.tool_call_id,
  'tool_name',t.name,'tool_arguments',t.arguments,'tool_status',t.status,
  'tool_error_code',t.error_code,'tool_finished_at',t.finished_at) ORDER BY m.seq),'[]'::jsonb)
 FROM prefix m LEFT JOIN calls t ON t.id::text=m.tool_call_id
 WHERE m.role='user' OR (m.role='assistant' AND m.content<>'')
   OR (m.role IN ('tool_call','tool_result') AND t.id IS NOT NULL)`,
		conversation.ID, through).Scan(&checkpoint.Transcript)
	return checkpoint, err
}

func (r *Repo) FindCheckpoint(ctx context.Context, actor, id string) (*Checkpoint, error) {
	var point Checkpoint
	var settings []byte
	err := r.db.QueryRowContext(ctx, `
 SELECT `+checkpointColumns+`,settings,transcript FROM conversation_checkpoints WHERE owner_id=$1 AND id=$2`, actor, id).
		Scan(&point.ID, &point.ConversationID, &point.AgentID, &point.Name, &point.CreatedAt, &settings, &point.Transcript)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(settings, &point.Settings); err != nil {
		return nil, err
	}
	return &point, nil
}

func (r *Repo) ListCheckpoints(ctx context.Context, actor, cid, groupID string) ([]domain.ConversationCheckpoint, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+checkpointColumns+`
 FROM conversation_checkpoints WHERE owner_id=$1 AND ($2='' OR conversation_id=NULLIF($2,'')::uuid)
 AND EXISTS (SELECT 1 FROM conversations c WHERE c.id=conversation_id AND NOT c.channel_private AND c.group_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid)
 ORDER BY created_at DESC,id DESC`, actor, cid, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.ConversationCheckpoint{}
	for rows.Next() {
		var point domain.ConversationCheckpoint
		if err := rows.Scan(&point.ID, &point.ConversationID, &point.AgentID, &point.Name, &point.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, point)
	}
	return items, rows.Err()
}

// CreateTriggeredConversation gives one event one branch. Import and creation use the same
// transaction, so concurrent submissions can never see a branch before its prefix exists.
func (r *Repo) CreateTriggeredConversation(ctx context.Context, actor string, in ConversationWrite,
	transcript json.RawMessage) (*domain.Conversation, error) {
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	cid, created, err := createConversationRow(ctx, tx, actor, in)
	if err != nil {
		return nil, err
	}
	if !created {
		err := tx.QueryRowContext(ctx, `SELECT id::text FROM conversations WHERE created_by=$1 AND integration_run_key=$2`,
			actor, in.IntegrationRunKey).Scan(&cid)
		if err != nil {
			return nil, err
		}
	}
	if created && len(transcript) > 0 {
		_, err := tx.ExecContext(ctx, `
 WITH snapshot AS MATERIALIZED (
  SELECT item,ordinality,gen_random_uuid() AS new_id
  FROM jsonb_array_elements($2::jsonb) WITH ORDINALITY AS raw(item,ordinality)
 ), copied AS (
  INSERT INTO messages (id,conversation_id,role,seq,content,status,provider,model_id,
                         reasoning_effort,context_window,version,created_at,briefs,tool_call_id)
  SELECT m.new_id,$1,m.item->>'role',m.ordinality,m.item->>'content','complete',
         m.item->>'provider',m.item->>'model_id',m.item->>'reasoning_effort',(m.item->>'context_window')::integer,
         1,(m.item->>'created_at')::timestamptz,COALESCE(m.item->'briefs','[]'::jsonb),COALESCE(call.new_id::text,'')
  FROM snapshot m LEFT JOIN snapshot call ON call.item->>'role'='tool_call'
   AND call.item->>'id'=m.item->>'tool_call_id'
  ORDER BY m.ordinality
  RETURNING seq
 ), copied_calls AS (
  INSERT INTO tool_calls(id,conversation_id,name,arguments,status,error_code,created_at,finished_at)
  SELECT new_id,$1,item->>'tool_name',item->>'tool_arguments',item->>'tool_status',item->>'tool_error_code',
         (item->>'created_at')::timestamptz,(item->>'tool_finished_at')::timestamptz
  FROM snapshot WHERE item->>'role'='tool_call'
 )
 UPDATE conversations SET next_message_seq=(SELECT COALESCE(max(seq),0) FROM copied) WHERE id=$1`, cid, transcript)
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetConversation(ctx, cid)
}
