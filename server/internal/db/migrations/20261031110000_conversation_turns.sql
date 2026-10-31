CREATE TABLE conversation_turns (
    id uuid PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    user_message_id uuid NOT NULL,
    client_message_id text NOT NULL CHECK (length(client_message_id) BETWEEN 1 AND 200),
    actor_id uuid NOT NULL REFERENCES users(id),
    locale text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('queued','running','waiting','completed','failed','cancelled','interrupted')),
    step_index integer NOT NULL DEFAULT 0 CHECK (step_index >= 0),
    version bigint NOT NULL DEFAULT 1,
    cancel_requested_at timestamptz,
    error_code text NOT NULL DEFAULT '',
    error_message text NOT NULL DEFAULT '',
    lease_token uuid,
    heartbeat_at timestamptz,
    lease_expires_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (conversation_id, client_message_id)
);
CREATE UNIQUE INDEX conversation_turns_active ON conversation_turns(conversation_id)
    WHERE status IN ('queued','running','waiting');
CREATE INDEX conversation_turns_queue ON conversation_turns(created_at) WHERE status = 'queued';
ALTER TABLE conversations ADD COLUMN event_cursor bigint NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN turn_id uuid REFERENCES conversation_turns(id);
ALTER TABLE messages ADD COLUMN step_index integer;
ALTER TABLE conversation_turns ADD CONSTRAINT turn_user_message_fk
    FOREIGN KEY(user_message_id) REFERENCES messages(id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE tool_calls ADD COLUMN turn_id uuid REFERENCES conversation_turns(id);
ALTER TABLE tool_calls ADD COLUMN version bigint NOT NULL DEFAULT 1;
ALTER TABLE tool_calls ADD COLUMN response_request_id text;
ALTER TABLE tool_calls ADD COLUMN response_body jsonb;
ALTER TABLE tool_calls ADD COLUMN response_turn jsonb;
ALTER TABLE tool_calls DROP CONSTRAINT tool_calls_status_chk;
ALTER TABLE tool_calls ADD CONSTRAINT tool_calls_status_chk
    CHECK (status IN ('pending','ok','failed','awaiting_input','cancelled','interrupted'));
CREATE UNIQUE INDEX messages_turn_result ON messages(tool_call_id)
    WHERE role = 'tool_result' AND turn_id IS NOT NULL;
CREATE TABLE conversation_events (
    conversation_id uuid NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    cursor bigint NOT NULL,
    data jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(conversation_id,cursor)
);

UPDATE messages m SET content=m.content || COALESCE(
    (SELECT string_agg(content,'' ORDER BY seq) FROM message_chunks WHERE message_id=m.id),''),
    status='partial',version=version+1
    WHERE status IN ('streaming','awaiting_input');
DELETE FROM message_chunks WHERE message_id IN(SELECT id FROM messages WHERE status<>'streaming');
UPDATE messages SET tool_call_id=id::text WHERE role='tool_call';
WITH pending AS (
    SELECT t.id,t.conversation_id,row_number() OVER(PARTITION BY t.conversation_id ORDER BY t.created_at,t.id) AS offset
    FROM tool_calls t WHERE t.status IN ('pending','awaiting_input')
    AND NOT EXISTS(SELECT 1 FROM messages r WHERE r.role='tool_result' AND r.tool_call_id=t.id::text)
), counts AS (SELECT conversation_id,count(*) AS n FROM pending GROUP BY conversation_id),
c AS (UPDATE conversations SET next_message_seq=next_message_seq+counts.n FROM counts
    WHERE conversations.id=counts.conversation_id RETURNING conversations.id,conversations.next_message_seq,counts.n)
INSERT INTO messages(id,conversation_id,role,seq,content,status,tool_call_id)
SELECT gen_random_uuid(),c.id,'tool_result',c.next_message_seq-c.n+p.offset,'{"error":"interrupted"}','complete',p.id::text
FROM pending p JOIN c ON c.id=p.conversation_id;
UPDATE tool_calls SET status='interrupted',result='',finished_at=now(),version=version+1
    WHERE status IN ('pending','awaiting_input');

CREATE FUNCTION conversation_message_json(m messages) RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT jsonb_strip_nulls(jsonb_build_object(
    'id',m.id,'conversationId',m.conversation_id,'turnId',m.turn_id,'stepIndex',m.step_index,
    'role',m.role,'seq',m.seq,'toolCallId',NULLIF(m.tool_call_id,''),
    'content',CASE WHEN m.status = 'streaming' THEN m.content || COALESCE(
       (SELECT string_agg(content,'' ORDER BY seq) FROM message_chunks WHERE message_id=m.id),'') ELSE m.content END,
    'status',m.status,'errorCode',NULLIF(m.error_code,''),'provider',m.provider,
    'modelId',m.model_id,'reasoningEffort',m.reasoning_effort,'contextWindow',m.context_window,
    'usage',jsonb_build_object('promptTokens',m.prompt_tokens,'completionTokens',m.completion_tokens,
        'cachedTokens',m.cached_tokens,'cacheWriteTokens',m.cache_write_tokens),
    'version',m.version,'createdAt',m.created_at,'replacesThrough',NULLIF(m.replaces_through,0),
    'feedback',COALESCE((SELECT rating FROM message_feedback f JOIN conversations c ON c.id=m.conversation_id
       WHERE f.message_id=m.id AND f.user_id=c.created_by),0)))
$$;
CREATE FUNCTION conversation_tool_json(t tool_calls) RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT jsonb_strip_nulls(jsonb_build_object('id',t.id,'conversationId',t.conversation_id,
    'turnId',t.turn_id,'name',t.name,'arguments',t.arguments,'result',NULLIF(COALESCE(
        (SELECT content FROM messages WHERE role='tool_result' AND tool_call_id=t.id::text
            AND conversation_id=t.conversation_id AND turn_id IS NOT DISTINCT FROM t.turn_id ORDER BY seq DESC LIMIT 1),
        CASE WHEN t.turn_id IS NULL OR t.status='awaiting_input' THEN t.result ELSE '' END),''),
    'resultMessageId',(SELECT id FROM messages WHERE role='tool_result' AND tool_call_id=t.id::text
        AND conversation_id=t.conversation_id AND turn_id IS NOT DISTINCT FROM t.turn_id ORDER BY seq DESC LIMIT 1),
    'status',t.status,'errorCode',NULLIF(t.error_code,''),'version',t.version,
    'createdAt',t.created_at,'finishedAt',t.finished_at))
$$;
CREATE FUNCTION conversation_turn_json(t conversation_turns) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
 SELECT jsonb_strip_nulls(jsonb_build_object('id',t.id,'conversationId',t.conversation_id,
    'userMessageId',t.user_message_id,'clientMessageId',t.client_message_id,'status',t.status,
    'stepIndex',t.step_index,'version',t.version,'cancelRequestedAt',t.cancel_requested_at,
    'errorCode',NULLIF(t.error_code,''),'errorMessage',NULLIF(t.error_message,''),
    'createdAt',t.created_at,'updatedAt',t.updated_at))
$$;
CREATE FUNCTION conversation_json(c conversations) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
 SELECT jsonb_strip_nulls(jsonb_build_object('id',c.id,'title',c.title,'groupId',c.group_id,
    'providerId',COALESCE(c.provider_id::text,''),'modelId',c.model_id,'contextWindow',c.context_window,
    'reasoningEffort',c.reasoning_effort,'systemPrompt',c.system_prompt,'agentId',c.agent_id,
    'agentName',NULLIF(c.agent_name,''),'agentVersion',NULLIF(c.agent_version,0),'asks',c.asks,
    'starters',NULLIF(c.starters,'{}'::jsonb),'agentDefaultLocale',NULLIF(c.agent_default_locale,''),'createdBy',COALESCE(c.created_by::text,''),
    'version',c.version,'createdAt',c.created_at,'updatedAt',c.updated_at)) || jsonb_build_object('tools',c.tools)
$$;

CREATE FUNCTION conversation_emit(cid uuid, kind text, payload jsonb) RETURNS void LANGUAGE plpgsql AS $$
DECLARE n bigint;
BEGIN
 UPDATE conversations SET event_cursor=event_cursor+1 WHERE id=cid RETURNING event_cursor INTO n;
 IF n IS NULL THEN RETURN; END IF;
 INSERT INTO conversation_events(conversation_id,cursor,data)
 VALUES(cid,n,payload || jsonb_build_object('cursor',n,'conversationId',cid,'type',kind));
END $$;

CREATE FUNCTION conversation_assert_lease(cid uuid, tid uuid) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
 PERFORM 1 FROM conversations WHERE id=cid FOR UPDATE;
 IF current_setting('app.turn_control',true) = '1' THEN RETURN; END IF;
 PERFORM 1 FROM conversation_turns WHERE id=tid AND conversation_id=cid
    AND status='running' AND lease_token::text=current_setting('app.lease_token',true)
    AND lease_expires_at>clock_timestamp() FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION 'turn lease lost' USING ERRCODE='40001'; END IF;
END $$;
CREATE FUNCTION conversation_fence() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE cid uuid; tid uuid; step integer;
BEGIN
 IF TG_OP='DELETE' THEN
    NEW := OLD;
 END IF;
 IF TG_TABLE_NAME='message_chunks' THEN
    IF TG_OP='UPDATE' THEN RAISE EXCEPTION 'message chunks are append only' USING ERRCODE='40001'; END IF;
    SELECT conversation_id,turn_id INTO cid,tid FROM messages WHERE id=NEW.message_id;
    IF tid IS NOT NULL THEN PERFORM conversation_assert_lease(cid,tid); END IF;
    IF TG_OP='INSERT' AND NOT EXISTS(SELECT 1 FROM messages WHERE id=NEW.message_id AND status='streaming') THEN
       RAISE EXCEPTION 'message is not streaming' USING ERRCODE='40001';
    END IF;
    RETURN NEW;
 END IF;
 cid := NEW.conversation_id;
 IF TG_OP='DELETE' AND NOT EXISTS(SELECT 1 FROM conversations WHERE id=cid) THEN RETURN OLD; END IF;
 IF TG_OP='UPDATE' AND (NEW.conversation_id,NEW.turn_id) IS DISTINCT FROM (OLD.conversation_id,OLD.turn_id) THEN
    RAISE EXCEPTION 'turn association is immutable' USING ERRCODE='40001';
 END IF;
 IF TG_OP='INSERT' AND NEW.turn_id IS NULL AND NULLIF(current_setting('app.turn_id',true),'') IS NOT NULL THEN
    NEW.turn_id := current_setting('app.turn_id')::uuid;
 END IF;
 tid := NEW.turn_id;
 IF tid IS NOT NULL THEN
    PERFORM conversation_assert_lease(cid,tid);
    IF TG_TABLE_NAME='messages' THEN
       IF TG_OP='INSERT' AND NEW.role='tool_call' THEN NEW.tool_call_id := NEW.id::text; END IF;
       IF TG_OP<>'DELETE' AND NEW.role='tool_result' AND NOT EXISTS(
          SELECT 1 FROM tool_calls WHERE id::text=NEW.tool_call_id AND conversation_id=cid AND turn_id=tid) THEN
          RAISE EXCEPTION 'tool result association mismatch' USING ERRCODE='40001';
       END IF;
       IF TG_OP='INSERT' AND NEW.step_index IS NULL THEN
          SELECT step_index INTO step FROM conversation_turns WHERE id=tid;
          NEW.step_index := step;
       END IF;
    ELSIF TG_OP<>'DELETE' THEN
       IF NOT EXISTS(SELECT 1 FROM messages WHERE id=NEW.id AND conversation_id=cid AND turn_id=tid AND role='tool_call')
          OR (NEW.status<>'awaiting_input' AND NEW.result<>'') THEN
          RAISE EXCEPTION 'tool authority mismatch' USING ERRCODE='40001';
       END IF;
    END IF;
 ELSE
    PERFORM 1 FROM conversations WHERE id=cid FOR UPDATE;
    IF EXISTS(SELECT 1 FROM conversation_turns WHERE conversation_id=cid AND status IN ('queued','running','waiting')) THEN
       RAISE EXCEPTION 'active turn requires fencing' USING ERRCODE='40001';
    END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER messages_fence BEFORE INSERT OR UPDATE OR DELETE ON messages FOR EACH ROW EXECUTE FUNCTION conversation_fence();
CREATE TRIGGER tool_calls_fence BEFORE INSERT OR UPDATE OR DELETE ON tool_calls FOR EACH ROW EXECUTE FUNCTION conversation_fence();
CREATE TRIGGER chunks_fence BEFORE INSERT OR UPDATE OR DELETE ON message_chunks FOR EACH ROW EXECUTE FUNCTION conversation_fence();

CREATE FUNCTION conversation_event_trigger() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 CASE TG_TABLE_NAME
 WHEN 'messages' THEN
    IF TG_OP='INSERT' OR conversation_message_json(NEW) IS DISTINCT FROM conversation_message_json(OLD) THEN
       PERFORM conversation_emit(NEW.conversation_id,'message.upsert',jsonb_build_object('message',conversation_message_json(NEW)));
    END IF;
 WHEN 'message_chunks' THEN
    PERFORM conversation_emit((SELECT conversation_id FROM messages WHERE id=NEW.message_id),
       'message.delta',jsonb_build_object('messageId',NEW.message_id,'text',NEW.content));
 WHEN 'tool_calls' THEN
    IF TG_OP='INSERT' OR (to_jsonb(NEW)-'response_turn') IS DISTINCT FROM (to_jsonb(OLD)-'response_turn') THEN
       PERFORM conversation_emit(NEW.conversation_id,'tool.upsert',jsonb_build_object('tool',
           CASE WHEN NEW.status='awaiting_input' THEN conversation_tool_json(NEW)
                ELSE conversation_tool_json(NEW)-'result' END));
    END IF;
 WHEN 'conversation_turns' THEN
    IF TG_OP='INSERT' OR conversation_turn_json(NEW) IS DISTINCT FROM conversation_turn_json(OLD) THEN
       PERFORM conversation_emit(NEW.conversation_id,'turn.upsert',jsonb_build_object('turn',conversation_turn_json(NEW)));
    END IF;
 WHEN 'conversations' THEN
    IF TG_OP='INSERT' OR conversation_json(NEW) IS DISTINCT FROM conversation_json(OLD) THEN
       PERFORM conversation_emit(NEW.id,'conversation.upsert',jsonb_build_object('conversation',conversation_json(NEW)));
    END IF;
 END CASE;
 RETURN NEW;
END $$;
CREATE TRIGGER messages_events AFTER INSERT OR UPDATE ON messages FOR EACH ROW EXECUTE FUNCTION conversation_event_trigger();
CREATE TRIGGER chunks_events AFTER INSERT ON message_chunks FOR EACH ROW EXECUTE FUNCTION conversation_event_trigger();
CREATE TRIGGER tools_events AFTER INSERT OR UPDATE ON tool_calls FOR EACH ROW EXECUTE FUNCTION conversation_event_trigger();
CREATE TRIGGER turns_events AFTER INSERT OR UPDATE ON conversation_turns FOR EACH ROW EXECUTE FUNCTION conversation_event_trigger();
CREATE TRIGGER conversations_events AFTER INSERT OR UPDATE ON conversations FOR EACH ROW EXECUTE FUNCTION conversation_event_trigger();

CREATE FUNCTION conversation_config_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (NEW.provider_id,NEW.model_id,NEW.context_window,NEW.reasoning_effort,NEW.system_prompt,NEW.tools,NEW.asks,NEW.group_id)
 IS DISTINCT FROM (OLD.provider_id,OLD.model_id,OLD.context_window,OLD.reasoning_effort,OLD.system_prompt,OLD.tools,OLD.asks,OLD.group_id)
 AND EXISTS(SELECT 1 FROM conversation_turns WHERE conversation_id=OLD.id AND status IN ('queued','running','waiting')) THEN
    RAISE EXCEPTION 'conversation configuration locked by active turn' USING ERRCODE='40001';
 END IF;
 IF NEW.assembly IS DISTINCT FROM OLD.assembly
 AND EXISTS(SELECT 1 FROM conversation_turns WHERE conversation_id=OLD.id AND status IN ('queued','running','waiting')) THEN
    PERFORM conversation_assert_lease(OLD.id,NULLIF(current_setting('app.turn_id',true),'')::uuid);
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER conversations_config_guard BEFORE UPDATE ON conversations FOR EACH ROW EXECUTE FUNCTION conversation_config_guard();
