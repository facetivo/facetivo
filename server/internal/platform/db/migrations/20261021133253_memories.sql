-- What the assistant is allowed to remember about a person, across threads.
--
-- One row is one fact, in the person's own words or the model's — it is a note, not a
-- document: matching is by substring (`ILIKE '%q%'`), and there is no embedding here. A
-- memory belongs to its owner and to nothing else; the conversation it came from is kept
-- only so a row can be traced back, and losing that thread must not lose the note.
INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('ai:memories:write', 'Manage memories',
     'Add, edit and remove what the assistant remembers.', 'ai', 100)
ON CONFLICT (key) DO NOTHING;

CREATE TABLE IF NOT EXISTS memories (
    id                     uuid PRIMARY KEY,
    owner_id               uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    content                text NOT NULL,
    source_conversation_id uuid REFERENCES conversations (id) ON DELETE SET NULL,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS memories_owner_idx ON memories (owner_id, updated_at DESC);
