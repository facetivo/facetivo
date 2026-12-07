CREATE TABLE mcp_oauth_clients (
    id uuid PRIMARY KEY,
    issuer text NOT NULL,
    name text NOT NULL,
    redirect_uris jsonb NOT NULL,
    auth_method text NOT NULL,
    secret_hash bytea,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE mcp_oauth_codes (
    code_hash bytea PRIMARY KEY,
    client_id uuid NOT NULL REFERENCES mcp_oauth_clients(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    workspaces jsonb NOT NULL CHECK (jsonb_typeof(workspaces) = 'array' AND workspaces <> '[]'),
    resource text NOT NULL,
    redirect_uri text NOT NULL,
    challenge text NOT NULL,
    scope text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX mcp_oauth_codes_expiration ON mcp_oauth_codes(expires_at);

CREATE TABLE mcp_oauth_grants (
    id uuid PRIMARY KEY,
    client_id uuid NOT NULL REFERENCES mcp_oauth_clients(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    workspaces jsonb NOT NULL CHECK (jsonb_typeof(workspaces) = 'array' AND workspaces <> '[]'),
    resource text NOT NULL,
    scope text NOT NULL,
    refresh_hash bytea NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mcp_oauth_grants_user ON mcp_oauth_grants(user_id, created_at DESC);
CREATE INDEX mcp_oauth_grants_expiration ON mcp_oauth_grants(expires_at);

CREATE TABLE mcp_oauth_access_tokens (
    token_hash bytea PRIMARY KEY,
    grant_id uuid NOT NULL REFERENCES mcp_oauth_grants(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX mcp_oauth_access_tokens_grant ON mcp_oauth_access_tokens(grant_id);
CREATE INDEX mcp_oauth_access_tokens_expiration ON mcp_oauth_access_tokens(expires_at);

CREATE TABLE mcp_oauth_used_refresh_tokens (
    token_hash bytea PRIMARY KEY,
    grant_id uuid NOT NULL REFERENCES mcp_oauth_grants(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX mcp_oauth_used_refresh_tokens_grant ON mcp_oauth_used_refresh_tokens(grant_id);
CREATE INDEX mcp_oauth_used_refresh_tokens_expiration ON mcp_oauth_used_refresh_tokens(expires_at);

CREATE TABLE mcp_channel_deliveries (
    conversation_id uuid NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    request_id uuid NOT NULL,
    payload_hash bytea NOT NULL CHECK (octet_length(payload_hash) = 32),
    status text NOT NULL DEFAULT 'sending' CHECK (status IN ('sending', 'sent', 'failed', 'unknown', 'rejected')),
    PRIMARY KEY (conversation_id, actor_id, request_id)
);
CREATE INDEX mcp_channel_deliveries_actor ON mcp_channel_deliveries(actor_id);
