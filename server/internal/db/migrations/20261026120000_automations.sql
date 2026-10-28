-- Connector credentials stay on the server; only their hints are returned to clients.
CREATE TABLE im_connectors (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind = 'wecom'),
    name text NOT NULL,
    bot_id text NOT NULL,
    secret_ciphertext bytea NOT NULL,
    secret_hint text NOT NULL,
    agent_id uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    allowed_users jsonb NOT NULL DEFAULT '[]'::jsonb,
    enabled boolean NOT NULL DEFAULT true,
    status text NOT NULL DEFAULT 'disconnected',
    last_error text NOT NULL DEFAULT '',
    connected_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(bot_id)
);
CREATE INDEX im_connectors_owner ON im_connectors(owner_id, created_at DESC);

CREATE TABLE im_messages (
    connector_id uuid NOT NULL REFERENCES im_connectors(id) ON DELETE CASCADE,
    msg_id text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(connector_id, msg_id)
);
CREATE TABLE im_threads (
    connector_id uuid NOT NULL REFERENCES im_connectors(id) ON DELETE CASCADE,
    sender_id text NOT NULL,
    conversation_id uuid NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    PRIMARY KEY(connector_id, sender_id)
);
