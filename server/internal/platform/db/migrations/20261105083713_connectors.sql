-- A connector is one owner's channel to somewhere else. Everything generic lives here.
CREATE TABLE connectors (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category text NOT NULL CHECK (category IN ('im')),
    kind text NOT NULL CHECK (kind IN ('wecom', 'wecom_webhook', 'custom_webhook')),
    name text NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    status text NOT NULL DEFAULT 'disconnected',
    last_error text NOT NULL DEFAULT '',
    connected_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, owner_id)
);
CREATE INDEX connectors_owner ON connectors(owner_id, created_at DESC);

-- IM is one connector category: bot credentials and who may talk to them.
CREATE TABLE im_connectors (
    connector_id uuid PRIMARY KEY,
    owner_id uuid NOT NULL,
    CONSTRAINT im_connectors_parent_fk FOREIGN KEY (connector_id, owner_id)
        REFERENCES connectors(id, owner_id) ON DELETE CASCADE,
    bot_id text,
    secret_ciphertext bytea NOT NULL,
    secret_hint text NOT NULL,
    agent_id uuid REFERENCES agents(id) ON DELETE CASCADE,
    allowed_users jsonb NOT NULL DEFAULT '[]'::jsonb,
    allowed_chats jsonb NOT NULL DEFAULT '[]'::jsonb,
    mention_name text NOT NULL DEFAULT '',
    CONSTRAINT im_connectors_credentials_check CHECK (
        (bot_id IS NOT NULL AND bot_id <> '' AND agent_id IS NOT NULL)
        OR (bot_id IS NULL AND agent_id IS NULL AND allowed_users = '[]'::jsonb AND allowed_chats = '[]'::jsonb AND mention_name = '')
    )
);
CREATE UNIQUE INDEX im_connectors_bot_id_key ON im_connectors(bot_id) WHERE bot_id IS NOT NULL;

CREATE TABLE im_messages (
    connector_id uuid NOT NULL REFERENCES im_connectors(connector_id) ON DELETE CASCADE,
    msg_id text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(connector_id, msg_id)
);
-- The chats a channel has heard from. A caller picks one as a Send destination.
CREATE TABLE im_destinations (
    connector_id uuid NOT NULL REFERENCES im_connectors(connector_id) ON DELETE CASCADE,
    chat_type text NOT NULL CHECK (chat_type IN ('single','group')),
    chat_id text NOT NULL,
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(connector_id, chat_type, chat_id)
);
