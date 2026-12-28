-- Full messages remain the source of the user-visible transcript. Only native
-- model requests use the smaller projection. Null keeps old messages readable.
ALTER TABLE messages
    ADD COLUMN context_content text,
    ADD COLUMN result_binding text,
    ADD COLUMN prompt_estimate integer,
    ADD COLUMN prompt_provider_id uuid;

CREATE INDEX messages_latest_summary ON messages(conversation_id, seq DESC)
    WHERE replaces_through > 0;

CREATE INDEX messages_latest_prompt ON messages(conversation_id, seq DESC)
    WHERE role IN ('assistant','reasoning') AND prompt_tokens > 0;
