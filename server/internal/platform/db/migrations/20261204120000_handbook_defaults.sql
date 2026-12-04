CREATE TABLE group_handbook_defaults (
    group_id uuid PRIMARY KEY REFERENCES groups (id) ON DELETE CASCADE,
    configuration jsonb NOT NULL CHECK (jsonb_typeof(configuration) = 'object'),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0)
);

CREATE TABLE agent_handbook_overrides (
    agent_id uuid PRIMARY KEY REFERENCES agents (id) ON DELETE CASCADE,
    configuration jsonb NOT NULL CHECK (jsonb_typeof(configuration) = 'object'),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0)
);
