CREATE TABLE wecom_debug_sessions (
    id uuid PRIMARY KEY,
    connector_id uuid NOT NULL REFERENCES connectors(id) ON DELETE CASCADE,
    connector_revision timestamptz NOT NULL,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash bytea UNIQUE,
    include_history boolean NOT NULL,
    duration_minutes int NOT NULL CHECK (duration_minutes BETWEEN 1 AND 120),
    created_at timestamptz NOT NULL DEFAULT now(),
    challenge_expires_at timestamptz NOT NULL,
    chat_type text CHECK (chat_type IN ('single', 'group')),
    chat_id text,
    peer_key text,
    legacy_thread_key text,
    authorized_at timestamptz,
    expires_at timestamptz,
    revoked_at timestamptz
);
CREATE INDEX wecom_debug_sessions_actor
    ON wecom_debug_sessions(connector_id, actor_id, created_at DESC);
CREATE INDEX wecom_debug_sessions_peer
    ON wecom_debug_sessions(connector_id, peer_key, expires_at)
    WHERE revoked_at IS NULL AND authorized_at IS NOT NULL;

CREATE TABLE wecom_debug_callbacks (
    id uuid PRIMARY KEY,
    connector_id uuid NOT NULL REFERENCES connectors(id) ON DELETE CASCADE,
    peer_key text NOT NULL,
    msg_id text NOT NULL,
    sender_id text NOT NULL,
    input text NOT NULL,
    req_id text NOT NULL,
    stream_id text NOT NULL,
    turn_id uuid REFERENCES conversation_turns(id) ON DELETE SET NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    events jsonb NOT NULL DEFAULT '[]'
);
CREATE INDEX wecom_debug_callbacks_peer ON wecom_debug_callbacks(connector_id, peer_key, received_at DESC);
CREATE INDEX wecom_debug_callbacks_age ON wecom_debug_callbacks(received_at);

CREATE INDEX conversation_turns_wecom_peer
    ON conversation_turns ((source->>'connectorId'), (source->>'peerKey'), created_at DESC)
    WHERE source->>'kind' = 'wecom';
