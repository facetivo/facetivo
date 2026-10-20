-- Workbench threads: a conversation pins the model and tier it runs on, and every
-- message records what actually answered, so a transcript stays honest after the
-- conversation's model is changed.
--
-- This is a new file rather than an edit to 20261019230400_init.sql: the runner keys
-- applied files by name alone, so a change made to a file that already ran would never
-- reach an existing database.

INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('ai:conversations:create', 'Start conversations', 'Open a workbench thread against a model.', 'ai', 80),
    ('ai:conversations:delete', 'Delete conversations', 'Remove a thread and its transcript.',      'ai', 90)
ON CONFLICT (key) DO NOTHING;

CREATE TABLE IF NOT EXISTS conversations (
    id               uuid PRIMARY KEY,
    title            text NOT NULL,
    provider_id      uuid NOT NULL REFERENCES providers (id) ON DELETE CASCADE,
    model_id         text NOT NULL,
    context_window   integer NOT NULL DEFAULT 0,
    reasoning_effort text NOT NULL DEFAULT '',
    system_prompt    text NOT NULL DEFAULT '',
    created_by       uuid REFERENCES users (id) ON DELETE SET NULL,
    version          integer NOT NULL DEFAULT 1,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS conversations_created_by_idx
    ON conversations (created_by, updated_at DESC);

CREATE TABLE IF NOT EXISTS messages (
    id               uuid PRIMARY KEY,
    conversation_id  uuid NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    role             text NOT NULL CONSTRAINT messages_role_chk CHECK (role IN ('user', 'assistant')),
    content          text NOT NULL,
    model_id         text NOT NULL DEFAULT '',
    reasoning_effort text NOT NULL DEFAULT '',
    context_window   integer NOT NULL DEFAULT 0,
    created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS messages_conversation_idx
    ON messages (conversation_id, created_at);
