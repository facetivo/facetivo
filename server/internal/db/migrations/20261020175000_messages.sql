-- Messages become an ordered log whose replies are written while they stream.
--
-- `seq` is the conversation's offset: a thread's turns are numbered 1, 2, 3 and read
-- in that order, so two rows created within the same second no longer sort by uuid.
--
-- A reply is reserved before the model answers (`status = 'streaming'`) and its text arrives as
-- `message_chunks`; when the turn ends the chunks are compacted into the row and deleted. That is
-- all a chunk is: a fragment of one message, kept apart while it is being written so the writer
-- appends instead of rewriting a growing row on every flush.
--
-- `version` is the optimistic lock — whoever holds it owns the row, so a reconnecting writer cannot
-- append to a reply another writer has taken over.
--
-- `cancel_requested_at` is how a reader stops a reply. A closed socket is not the
-- signal: a proxy can keep one alive, and once reads become polling there is no
-- connection to close at all. The writing process polls this column instead.

ALTER TABLE conversations ADD COLUMN IF NOT EXISTS next_message_seq bigint NOT NULL DEFAULT 0;

ALTER TABLE messages ADD COLUMN IF NOT EXISTS seq bigint;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS status text NOT NULL DEFAULT 'complete';
ALTER TABLE messages ADD COLUMN IF NOT EXISTS error_code text NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN IF NOT EXISTS version integer NOT NULL DEFAULT 1;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS cancel_requested_at timestamptz;

-- Existing transcripts keep the order they read in today.
WITH ordered AS (
    SELECT id,
           row_number() OVER (PARTITION BY conversation_id ORDER BY created_at, id) AS ordinal
    FROM messages
)
UPDATE messages m
SET seq = ordered.ordinal
FROM ordered
WHERE m.id = ordered.id AND m.seq IS NULL;

UPDATE conversations c
SET next_message_seq = COALESCE(
    (SELECT max(m.seq) FROM messages m WHERE m.conversation_id = c.id), 0)
WHERE c.next_message_seq = 0;

ALTER TABLE messages ALTER COLUMN seq SET NOT NULL;
ALTER TABLE messages ADD CONSTRAINT messages_seq_positive CHECK (seq > 0);
ALTER TABLE messages ADD CONSTRAINT messages_status_known
    CHECK (status IN ('streaming', 'complete', 'partial'));
CREATE UNIQUE INDEX IF NOT EXISTS messages_conversation_seq_uniq
    ON messages (conversation_id, seq);

CREATE TABLE IF NOT EXISTS message_chunks (
    message_id uuid NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    seq        integer NOT NULL,
    content    text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (message_id, seq)
);

-- What the model produced, in the order it produced it: a sentence, its reasoning, or a call to a
-- tool. They are rows of the same log because the order between them is the thing that matters —
-- a thought, the call it led to, the thought that followed, and then the answer.
ALTER TABLE messages DROP CONSTRAINT IF EXISTS messages_role_chk;
ALTER TABLE messages ADD CONSTRAINT messages_role_chk
    CHECK (role IN ('user', 'assistant', 'reasoning', 'tool_call', 'tool_result'));

-- Finding turns nobody is writing any more is the compaction loop's whole query.
CREATE INDEX IF NOT EXISTS messages_streaming_idx
    ON messages (status, created_at) WHERE status = 'streaming';
