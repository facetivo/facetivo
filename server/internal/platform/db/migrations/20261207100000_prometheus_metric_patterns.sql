CREATE TABLE prometheus_workspace_patterns (
    workspace_key text PRIMARY KEY,
    group_id uuid UNIQUE REFERENCES groups (id) ON DELETE CASCADE,
    owner_id uuid UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    configuration jsonb NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    CHECK (num_nonnulls(group_id, owner_id) = 1)
);

CREATE TABLE prometheus_agent_patterns (
    agent_id uuid PRIMARY KEY REFERENCES agents (id) ON DELETE CASCADE,
    configuration jsonb NOT NULL,
    version bigint NOT NULL DEFAULT 1
);
