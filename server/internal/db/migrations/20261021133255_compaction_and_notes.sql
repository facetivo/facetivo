-- Two things a long conversation needs.
--
-- `replaces_through` marks a summary: it stands in for every message up to that seq, and a
-- request begins at the newest such row. The transcript keeps every message either way —
-- what a conversation said is a record, what it sends is a decision about that record, so a
-- compaction is a read rather than a delete and can be undone by hand.
--
-- `conversation_notes` is a scratchpad that lives and dies with its thread. It is searchable
-- like memory and, unlike memory, it is never injected into a request: a note is found by
-- asking for it, which is what keeps a conversation from carrying every note it ever wrote.
ALTER TABLE messages ADD COLUMN IF NOT EXISTS replaces_through integer NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS conversation_notes (
    id              uuid PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    content         text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS conversation_notes_conversation_idx
    ON conversation_notes (conversation_id, updated_at DESC);
