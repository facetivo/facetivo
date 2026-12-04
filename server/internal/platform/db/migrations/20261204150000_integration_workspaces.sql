ALTER TABLE connectors
    ALTER COLUMN owner_id DROP NOT NULL,
    ADD COLUMN group_id uuid REFERENCES groups(id) ON DELETE CASCADE,
    ADD CONSTRAINT connectors_workspace CHECK (num_nonnulls(owner_id, group_id) = 1);

ALTER TABLE im_connectors
    DROP CONSTRAINT im_connectors_parent_fk,
    DROP CONSTRAINT im_connectors_credentials_check,
    DROP COLUMN owner_id,
    DROP COLUMN agent_id,
    DROP COLUMN allowed_users,
    ADD FOREIGN KEY (connector_id) REFERENCES connectors(id) ON DELETE CASCADE,
    ADD CONSTRAINT im_connectors_credentials_check CHECK (
        (bot_id IS NOT NULL AND bot_id <> '')
        OR (bot_id IS NULL AND allowed_chats = '[]'::jsonb AND mention_name = '')
    );

ALTER TABLE connectors DROP CONSTRAINT connectors_id_owner_id_key;
CREATE INDEX connectors_group ON connectors(group_id, created_at DESC) WHERE group_id IS NOT NULL;

ALTER TABLE conversations
    ADD COLUMN external_thread_key text UNIQUE,
    ADD COLUMN integration_run_key text UNIQUE,
    ADD COLUMN external_peer_key text,
    ADD COLUMN wecom_private boolean NOT NULL DEFAULT false;

ALTER TABLE conversation_turns
    ADD COLUMN source jsonb,
    ADD COLUMN integration_instructions text NOT NULL DEFAULT '',
    ADD COLUMN channel_tools jsonb;

CREATE TABLE conversation_checkpoints (
    id uuid PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    agent_id uuid REFERENCES agents(id) ON DELETE SET NULL,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    settings jsonb NOT NULL,
    transcript jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX conversation_checkpoints_owner ON conversation_checkpoints(owner_id,created_at DESC,id DESC);
CREATE INDEX conversation_checkpoints_source ON conversation_checkpoints(conversation_id);

CREATE TABLE integration_endpoints (
    id uuid PRIMARY KEY,
    owner_id uuid REFERENCES users(id) ON DELETE CASCADE,
    name text NOT NULL,
    secret_ciphertext bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    group_id uuid REFERENCES groups(id) ON DELETE CASCADE,
    CONSTRAINT integration_endpoints_workspace CHECK (num_nonnulls(owner_id, group_id) = 1)
);
CREATE INDEX integration_endpoints_owner ON integration_endpoints(owner_id);
CREATE INDEX integration_endpoints_group ON integration_endpoints(group_id) WHERE group_id IS NOT NULL;

CREATE TABLE integration_bindings (
    id uuid PRIMARY KEY,
    created_by uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    owner_type text NOT NULL CHECK (owner_type IN ('agent','conversation')),
    owner_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('schedule','webhook','wecom','send')),
    name text NOT NULL,
    enabled boolean NOT NULL,
    connection_id uuid,
    config jsonb NOT NULL,
    next_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    group_id uuid REFERENCES groups(id) ON DELETE CASCADE
);
CREATE INDEX integration_bindings_actor ON integration_bindings(created_by, owner_type, owner_id);
CREATE INDEX integration_bindings_due ON integration_bindings(next_at) WHERE enabled AND kind = 'schedule';
CREATE INDEX integration_bindings_group ON integration_bindings(group_id, owner_type, owner_id) WHERE group_id IS NOT NULL;
CREATE UNIQUE INDEX integration_bindings_outbound_destination
    ON integration_bindings (COALESCE(group_id, created_by), owner_type, owner_id, connection_id,
        COALESCE(config #>> '{recipient,chatType}', ''), COALESCE(config #>> '{recipient,chatId}', ''))
    WHERE kind = 'send';

-- Pausing a trigger keeps its inbound connection reserved.
CREATE UNIQUE INDEX integration_bindings_inbound_connection
    ON integration_bindings(kind, connection_id)
    WHERE kind IN ('webhook', 'wecom') AND connection_id IS NOT NULL;

CREATE TABLE integration_receipts (
    endpoint_id uuid NOT NULL REFERENCES integration_endpoints(id) ON DELETE CASCADE,
    event_id text NOT NULL,
    payload jsonb NOT NULL,
    outcome jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    thread_key text NOT NULL DEFAULT '',
    PRIMARY KEY(endpoint_id, event_id)
);

CREATE TABLE integration_runs (
    id uuid PRIMARY KEY,
    created_by uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    binding_id uuid,
    binding jsonb NOT NULL,
    event_id text NOT NULL,
    event_key text NOT NULL,
    payload jsonb NOT NULL,
    input text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('pending','submitted','skipped','failed')),
    error text NOT NULL DEFAULT '',
    turn_id uuid REFERENCES conversation_turns(id) ON DELETE SET NULL,
    conversation_id uuid REFERENCES conversations(id) ON DELETE SET NULL,
    attempts int NOT NULL DEFAULT 0,
    retryable boolean NOT NULL DEFAULT false,
    test boolean NOT NULL DEFAULT false,
    available_at timestamptz NOT NULL DEFAULT now(),
    lease_token uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    thread_key text NOT NULL DEFAULT '',
    group_id uuid REFERENCES groups(id) ON DELETE CASCADE,
    final_status text,
    final_delivery_status text,
    UNIQUE(binding_id, event_key)
);
CREATE INDEX integration_runs_actor ON integration_runs(created_by, created_at DESC);
CREATE INDEX integration_runs_pending ON integration_runs(available_at) WHERE status = 'pending';
CREATE INDEX integration_runs_group_actor ON integration_runs(group_id, created_by, created_at DESC) WHERE group_id IS NOT NULL;

CREATE TABLE integration_delivery_retries (
    tool_call_id uuid PRIMARY KEY REFERENCES tool_calls(id) ON DELETE CASCADE,
    status text NOT NULL CHECK (status IN ('sending','sent','failed','unknown')),
    error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);

CREATE INDEX tool_calls_channel_turn ON tool_calls(turn_id) WHERE name IN ('channel_reply','channel_send');

CREATE TABLE connector_socket_deliveries (
    id uuid PRIMARY KEY,
    connector_id uuid NOT NULL REFERENCES connectors(id) ON DELETE CASCADE,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    binding_id uuid NOT NULL,
    chat_type text NOT NULL CHECK (chat_type IN ('single','group')),
    chat_id text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending','sending','sent','rejected','unknown')),
    sealed_content bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    CHECK ((status = 'pending') = (sealed_content IS NOT NULL))
);

CREATE INDEX connector_socket_deliveries_pending
    ON connector_socket_deliveries(connector_id, created_at, id) WHERE status = 'pending';
CREATE INDEX connector_socket_deliveries_expiry ON connector_socket_deliveries(expires_at);
