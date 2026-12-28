-- One provider usage report per request. Keep no conversation link, prompt
-- or reply. Deleting a thread must not change the account's usage history.
CREATE TABLE model_token_usage (
    id uuid PRIMARY KEY,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    model_id text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('reply','summary','title')),
    prompt_tokens integer NOT NULL,
    completion_tokens integer NOT NULL,
    cached_tokens integer NOT NULL,
    cache_write_tokens integer NOT NULL
);
CREATE INDEX model_token_usage_time ON model_token_usage(occurred_at);
CREATE INDEX model_token_usage_actor_time ON model_token_usage(actor_id, occurred_at);

-- A step's last segment carries its usage, even for a tool-only reply.
-- Compaction writes a synthetic user message. Ordinary user messages,
-- imported checkpoint text and the event log never represent new calls.
CREATE VIEW message_token_usage AS
SELECT m.id, coalesce(t.actor_id,c.created_by) AS actor_id, m.created_at AS occurred_at,
       m.model_id, CASE WHEN m.replaces_through>0 THEN 'summary' ELSE 'reply' END AS kind,
       greatest(m.prompt_tokens,0) AS prompt_tokens, greatest(m.completion_tokens,0) AS completion_tokens,
       greatest(m.cached_tokens,0) AS cached_tokens, greatest(m.cache_write_tokens,0) AS cache_write_tokens
FROM messages m
JOIN conversations c ON c.id=m.conversation_id
LEFT JOIN conversation_turns t ON t.id=m.turn_id
WHERE (m.role IN ('assistant','reasoning') OR m.replaces_through>0)
  AND m.status<>'streaming' AND (m.prompt_tokens>0 OR m.completion_tokens>0)
  AND coalesce(t.actor_id,c.created_by) IS NOT NULL;

CREATE FUNCTION record_message_token_usage() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO model_token_usage SELECT * FROM message_token_usage WHERE id=NEW.id
    ON CONFLICT (id) DO NOTHING;
    RETURN NULL;
END $$;
CREATE TRIGGER messages_usage AFTER INSERT OR UPDATE OF status,prompt_tokens,completion_tokens ON messages
FOR EACH ROW WHEN (NEW.status<>'streaming' AND (NEW.prompt_tokens>0 OR NEW.completion_tokens>0))
EXECUTE FUNCTION record_message_token_usage();
