-- What was asked of a data source, by whom, and what it cost.
--
-- A query is a record before it is a result. The row is written when the statement is accepted,
-- not when it finishes, so a query still running — or one whose process died — is visible rather
-- than lost, and so "what has this platform run against that database" has an answer.
--
-- The result is deliberately not stored. This is a log of what was asked and what it cost, not a
-- cache: rows from somebody else's database are the one thing this platform should keep the least
-- of, and a results backend is what a query history turns into a second database.
--
-- The statement is kept exactly as written. It is a person's or a model's own words about data,
-- and a normalised copy would answer a different question than the one this table is for.

CREATE TABLE IF NOT EXISTS queries (
    id              uuid PRIMARY KEY,
    datasource_id   uuid NOT NULL REFERENCES datasources (id) ON DELETE CASCADE,
    -- Whoever is accountable: the person whose turn it was, not the tool that typed it. A user
    -- removed later leaves the record behind, which is what an audit trail is for.
    actor_id        uuid REFERENCES users (id) ON DELETE SET NULL,
    -- Where it was asked from. Null for a statement run outside any conversation.
    conversation_id uuid REFERENCES conversations (id) ON DELETE SET NULL,
    -- `agent` for a tool call, `user` for the workbench. Which one it was is the first thing
    -- anyone reading this table wants to know.
    source          text NOT NULL DEFAULT 'agent',
    statement       text NOT NULL,
    status          text NOT NULL,
    error           text NOT NULL DEFAULT '',
    row_count       integer NOT NULL DEFAULT 0,
    truncated       boolean NOT NULL DEFAULT false,
    elapsed_ms      integer NOT NULL DEFAULT 0,
    created_at      timestamptz NOT NULL DEFAULT now(),
    finished_at     timestamptz
);

CREATE INDEX IF NOT EXISTS queries_recent ON queries (created_at DESC);

CREATE INDEX IF NOT EXISTS queries_by_conversation
    ON queries (conversation_id, created_at DESC)
    WHERE conversation_id IS NOT NULL;

-- Running a statement is its own capability, and a smaller one than editing the connection:
-- somebody who may ask a database a question is not thereby somebody who may repoint it.
INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('data:datasources:query', 'Query data sources',
     'Ask a data source a question. The connection''s account decides what it may read.',
     'data', 50)
ON CONFLICT (key) DO NOTHING;
