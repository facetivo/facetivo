ALTER TABLE messages ADD COLUMN briefs jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(briefs) = 'array');
ALTER TABLE messages ADD COLUMN brief_evidence jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(brief_evidence) = 'array');

-- The transcript and durable event stream share this projection. Full evidence is internal.
CREATE OR REPLACE FUNCTION conversation_message_json(m messages) RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT jsonb_strip_nulls(jsonb_build_object(
    'id',m.id,'conversationId',m.conversation_id,'turnId',m.turn_id,'stepIndex',m.step_index,
    'role',m.role,'seq',m.seq,'toolCallId',NULLIF(m.tool_call_id,''),
    'content',CASE WHEN m.status = 'streaming' THEN m.content || COALESCE(
       (SELECT string_agg(content,'' ORDER BY seq) FROM message_chunks WHERE message_id=m.id),'') ELSE m.content END,
    'briefs',NULLIF(m.briefs,'[]'::jsonb),
    'status',m.status,'errorCode',NULLIF(m.error_code,''),'provider',m.provider,
    'modelId',m.model_id,'reasoningEffort',m.reasoning_effort,'contextWindow',m.context_window,
    'usage',jsonb_build_object('promptTokens',m.prompt_tokens,'completionTokens',m.completion_tokens,
        'cachedTokens',m.cached_tokens,'cacheWriteTokens',m.cache_write_tokens),
    'version',m.version,'createdAt',m.created_at,'replacesThrough',NULLIF(m.replaces_through,0),
    'feedback',COALESCE((SELECT rating FROM message_feedback f JOIN conversations c ON c.id=m.conversation_id
       WHERE f.message_id=m.id AND f.user_id=c.created_by),0)))
$$;
