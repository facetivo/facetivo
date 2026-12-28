-- Native history can replay a successful write without fetching its full
-- arguments. The original tool call and tool result remain the transcript.
ALTER TABLE tool_calls ADD COLUMN context_arguments text;
ALTER TABLE messages ADD COLUMN artifact_ref text;

CREATE INDEX messages_recent_artifacts ON messages(conversation_id, seq DESC)
    WHERE artifact_ref IS NOT NULL;
