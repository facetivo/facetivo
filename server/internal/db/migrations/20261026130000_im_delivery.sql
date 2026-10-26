-- A destination becomes available only after an allowed member has contacted the bot.
CREATE TABLE im_destinations (
    connector_id uuid NOT NULL REFERENCES im_connectors(id) ON DELETE CASCADE,
    chat_type text NOT NULL CHECK (chat_type IN ('single','group')),
    chat_id text NOT NULL,
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(connector_id,chat_type,chat_id)
);
ALTER TABLE im_connectors
    ADD COLUMN allowed_chats jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN mention_name text NOT NULL DEFAULT '';
ALTER TABLE im_threads ADD COLUMN chat_type text NOT NULL DEFAULT 'single';
ALTER TABLE im_threads RENAME COLUMN sender_id TO peer_id;
ALTER TABLE im_threads DROP CONSTRAINT im_threads_pkey;
ALTER TABLE im_threads ADD PRIMARY KEY(connector_id,chat_type,peer_id);

ALTER TABLE scheduled_tasks
    ADD COLUMN notify_connector_id uuid REFERENCES im_connectors(id) ON DELETE SET NULL,
    ADD COLUMN notify_chat_type text NOT NULL DEFAULT 'single' CHECK (notify_chat_type IN ('single','group')),
    ADD COLUMN notify_chat_id text NOT NULL DEFAULT '';
ALTER TABLE scheduled_task_runs
    ADD COLUMN delivery_connector_id uuid REFERENCES im_connectors(id) ON DELETE SET NULL,
    ADD COLUMN delivery_chat_type text NOT NULL DEFAULT 'single' CHECK (delivery_chat_type IN ('single','group')),
    ADD COLUMN delivery_chat_id text NOT NULL DEFAULT '',
    ADD COLUMN delivery_status text NOT NULL DEFAULT 'none' CHECK (delivery_status IN ('none','pending','sending','sent','failed')),
    ADD COLUMN delivery_attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN delivery_next_attempt_at timestamptz,
    ADD COLUMN delivery_claimed_until timestamptz,
    ADD COLUMN delivery_error text NOT NULL DEFAULT '',
    ADD COLUMN delivered_at timestamptz;
CREATE INDEX scheduled_task_delivery_due ON scheduled_task_runs(delivery_connector_id,delivery_next_attempt_at)
    WHERE delivery_status IN ('pending','sending');
