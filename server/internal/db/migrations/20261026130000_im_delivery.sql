-- Discoverable recipients and a durable delivery queue belong to the connector, not to a schedule.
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

CREATE TABLE im_deliveries (
    id uuid PRIMARY KEY,
    connector_id uuid NOT NULL REFERENCES im_connectors(id) ON DELETE CASCADE,
    name text NOT NULL,
    chat_type text NOT NULL CHECK (chat_type IN ('single','group','webhook')),
    chat_id text NOT NULL DEFAULT '',
    content text NOT NULL,
    conversation_id uuid REFERENCES conversations(id) ON DELETE SET NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','sending','sent','failed')),
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz DEFAULT now(),
    claimed_until timestamptz,
    error text NOT NULL DEFAULT '',
    delivered_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX im_deliveries_due ON im_deliveries(connector_id,next_attempt_at)
    WHERE status IN ('pending','sending');
