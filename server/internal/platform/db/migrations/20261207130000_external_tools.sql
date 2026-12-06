ALTER TABLE agents ADD COLUMN external_tools jsonb NOT NULL DEFAULT '[]';
ALTER TABLE conversations ADD COLUMN external_tools jsonb NOT NULL DEFAULT '[]';

CREATE TABLE external_tool_connections (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id uuid REFERENCES groups(id) ON DELETE CASCADE,
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('openapi','mcp')),
    endpoint text NOT NULL,
    spec text NOT NULL DEFAULT '',
    auth jsonb NOT NULL,
    credential bytea,
    operations jsonb NOT NULL DEFAULT '[]',
    version bigint NOT NULL DEFAULT 1,
    auth_version bigint NOT NULL DEFAULT 1
);
CREATE INDEX external_tool_connections_group ON external_tool_connections(group_id);
CREATE INDEX external_tool_connections_owner ON external_tool_connections(owner_id) WHERE group_id IS NULL;

CREATE TABLE external_tool_grants (
    connection_id uuid NOT NULL REFERENCES external_tool_connections(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    auth_version bigint NOT NULL,
    token bytea NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (connection_id, user_id)
);

CREATE TABLE external_tool_oauth_sessions (
    state_hash bytea PRIMARY KEY,
    connection_id uuid NOT NULL REFERENCES external_tool_connections(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    call_id uuid REFERENCES tool_calls(id) ON DELETE CASCADE,
    call_version bigint NOT NULL DEFAULT 0,
    auth_version bigint NOT NULL,
    verifier bytea NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX external_tool_oauth_sessions_expired ON external_tool_oauth_sessions(expires_at);
CREATE INDEX external_tool_oauth_sessions_account ON external_tool_oauth_sessions(connection_id, user_id);

ALTER TABLE tool_calls ADD COLUMN resume_oauth text NOT NULL DEFAULT '';
