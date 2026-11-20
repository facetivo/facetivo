-- A channel is a way one conversation may send. It is not a preset: a conversation may bind
-- several, each with the condition that says when it is the right one.
CREATE TABLE conversation_channels (
    id uuid PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    connector_id uuid NOT NULL REFERENCES connectors (id) ON DELETE CASCADE,
    chat_type text NOT NULL CHECK (chat_type IN ('single', 'group', 'webhook')),
    chat_id text NOT NULL DEFAULT '',
    condition text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT conversation_channels_condition_length CHECK (char_length(condition) <= 2000),
    UNIQUE (conversation_id, connector_id, chat_type, chat_id)
);
CREATE INDEX conversation_channels_conversation
    ON conversation_channels (conversation_id, created_at);

-- A task is a timetable; it does not carry a destination of its own.
ALTER TABLE scheduled_tasks
    DROP COLUMN IF EXISTS notify_connector_id,
    DROP COLUMN IF EXISTS notify_chat_type,
    DROP COLUMN IF EXISTS notify_chat_id,
    DROP COLUMN IF EXISTS connector_preset_id;

ALTER TABLE scheduled_task_runs
    DROP COLUMN IF EXISTS delivery_connector_id,
    DROP COLUMN IF EXISTS delivery_chat_type,
    DROP COLUMN IF EXISTS delivery_chat_id;

-- Undo the connector-preset experiments if this database saw them. A connector is a channel
-- binding now, never a preset.
DELETE FROM presets WHERE kind = 'connector';
ALTER TABLE presets DROP CONSTRAINT IF EXISTS presets_connector_fields;
ALTER TABLE presets
    DROP COLUMN IF EXISTS connector_id,
    DROP COLUMN IF EXISTS chat_type,
    DROP COLUMN IF EXISTS chat_id;
ALTER TABLE presets DROP CONSTRAINT IF EXISTS presets_kind_chk;
ALTER TABLE presets ADD CONSTRAINT presets_kind_chk
    CHECK (kind IN ('playbook', 'guideline'));
