-- Tools become callable, and a run can pause on one.
--
-- A call is recorded per attempt: what the model asked, what came back, how it ended.
-- `awaiting_input` is a call that is not finished — it is waiting on a person, and the
-- turn is suspended with it until the next message arrives as the answer.
--
-- Nothing here knows which tools exist. A tool is code; this is only the record of one
-- having been called.

ALTER TABLE messages ADD COLUMN IF NOT EXISTS tool_call_id text NOT NULL DEFAULT '';

ALTER TABLE messages DROP CONSTRAINT IF EXISTS messages_role_chk;
ALTER TABLE messages ADD CONSTRAINT messages_role_chk
    CHECK (role IN ('user', 'assistant', 'reasoning', 'tool_call', 'tool_result'));

ALTER TABLE messages DROP CONSTRAINT IF EXISTS messages_status_known;
ALTER TABLE messages ADD CONSTRAINT messages_status_known
    CHECK (status IN ('streaming', 'complete', 'partial', 'awaiting_input'));

CREATE TABLE IF NOT EXISTS tool_calls (
    id              uuid PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    message_id      uuid NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    step            integer NOT NULL,
    name            text NOT NULL,
    arguments       text NOT NULL DEFAULT '',
    result          text NOT NULL DEFAULT '',
    status          text NOT NULL
                    CONSTRAINT tool_calls_status_chk
                    CHECK (status IN ('pending', 'ok', 'failed', 'awaiting_input')),
    error_code      text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    finished_at     timestamptz
);

CREATE INDEX IF NOT EXISTS tool_calls_conversation_idx
    ON tool_calls (conversation_id, created_at);

-- The turn waiting on an answer is found by conversation, and there is at most one.
CREATE INDEX IF NOT EXISTS tool_calls_awaiting_idx
    ON tool_calls (conversation_id, created_at) WHERE status = 'awaiting_input';
