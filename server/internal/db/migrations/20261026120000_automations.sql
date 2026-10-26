-- A schedule belongs to the person whose permissions its unattended turns use.
CREATE TABLE scheduled_tasks (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name text NOT NULL,
    prompt text NOT NULL,
    agent_id uuid REFERENCES agents(id) ON DELETE SET NULL,
    provider_id uuid REFERENCES providers(id) ON DELETE SET NULL,
    model_id text NOT NULL DEFAULT '',
    context_window integer NOT NULL DEFAULT 0,
    reasoning_effort text NOT NULL DEFAULT '',
    system_prompt text NOT NULL DEFAULT '',
    group_id uuid REFERENCES groups(id) ON DELETE SET NULL,
    preset_keys jsonb NOT NULL DEFAULT '[]'::jsonb,
    timezone text NOT NULL,
    hour smallint NOT NULL CHECK (hour BETWEEN 0 AND 23),
    minute smallint NOT NULL CHECK (minute BETWEEN 0 AND 59),
    weekdays jsonb NOT NULL DEFAULT '[0,1,2,3,4,5,6]'::jsonb,
    enabled boolean NOT NULL DEFAULT true,
    next_run_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX scheduled_tasks_due ON scheduled_tasks(next_run_at) WHERE enabled;
CREATE INDEX scheduled_tasks_owner ON scheduled_tasks(owner_id, created_at DESC);

CREATE TABLE scheduled_task_runs (
    id uuid PRIMARY KEY,
    task_id uuid NOT NULL REFERENCES scheduled_tasks(id) ON DELETE CASCADE,
    scheduled_for timestamptz NOT NULL,
    status text NOT NULL CHECK (status IN ('running','completed','failed')),
    conversation_id uuid REFERENCES conversations(id) ON DELETE SET NULL,
    result text NOT NULL DEFAULT '',
    error text NOT NULL DEFAULT '',
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    UNIQUE(task_id, scheduled_for)
);
CREATE UNIQUE INDEX scheduled_task_one_running ON scheduled_task_runs(task_id) WHERE status = 'running';
CREATE INDEX scheduled_task_runs_latest ON scheduled_task_runs(task_id, started_at DESC);

-- Secrets never leave the server, including on GET and PATCH responses.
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

-- Deduplicate retries and keep one separate thread per bot/user (no impersonation of an IM user).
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
