-- A share is a published selection, not a window onto a conversation. The messages are copied at
-- the moment somebody ticks them, because a link is something handed to a reader: it must not widen
-- when the author keeps typing, and it must not break when the author tidies up.
--
-- One row per link, and the selection is a jsonb array on it. It is read whole — a page draws a
-- share from beginning to end — never filtered by a field and never edited one message at a time, so
-- a child table would buy joins and constraints this table has no use for. The conversation is kept
-- as provenance only, and cleared rather than cascaded when it goes away.
CREATE TABLE IF NOT EXISTS conversation_shares (
    token           text PRIMARY KEY,
    conversation_id uuid REFERENCES conversations (id) ON DELETE SET NULL,
    created_by      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title           text NOT NULL DEFAULT '',
    include_tools   boolean NOT NULL DEFAULT false,
    -- [{position, role, content, tools: [{name, arguments, result, status, errorCode}]}], in the
    -- order the messages happened.
    items           jsonb NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    -- A link is a loan, not a gift. Every share ends on its own unless it is revoked first, and the
    -- only choices are a week or a month: "forever" is how a link outlives the reason it was made.
    expires_at      timestamptz NOT NULL,
    revoked_at      timestamptz,
    CONSTRAINT conversation_shares_items_check
        CHECK (jsonb_typeof(items) = 'array' AND jsonb_array_length(items) > 0),
    CONSTRAINT conversation_shares_expiry_check CHECK (expires_at > created_at)
);

CREATE INDEX IF NOT EXISTS conversation_shares_conversation_idx
    ON conversation_shares (conversation_id) WHERE revoked_at IS NULL;
