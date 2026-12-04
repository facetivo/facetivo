package integrationruns

// History combines triggered runs and manually initiated outbound turns for querying and archival.
const History = `SELECT r.id,r.created_by,r.group_id,r.binding_id,r.binding,r.event_id,
       COALESCE(t.status,r.final_status,r.status) AS status,r.turn_id,r.conversation_id,
       COALESCE(NULLIF(t.error_message,''),r.error) AS error,r.created_at,r.retryable,r.test,
       r.final_delivery_status,r.final_status IS NOT NULL AS source_removed,r.payload,r.input
FROM integration_runs r LEFT JOIN conversation_turns t ON t.id=r.turn_id
UNION ALL
SELECT t.id,t.actor_id,c.group_id,NULL::uuid,
       jsonb_build_object('kind','workbench','ownerType','conversation','ownerId',c.id,'name',c.title),
       t.client_message_id,t.status,t.id,c.id,t.error_message,t.created_at,false,false,
       NULL::text,false,NULL::jsonb,''::text
FROM conversation_turns t JOIN conversations c ON c.id=t.conversation_id
WHERE t.actor_id=c.created_by AND t.source IS NULL
  AND EXISTS (SELECT 1 FROM tool_calls tc WHERE tc.turn_id=t.id AND tc.name='channel_send'
              AND tc.error_code NOT IN ('unknown_tool','tool_not_disclosed'))`
