-- A push is a caller's request to send through a connector. The caller owns the
-- id (a task run id, for instance), so a repeated request cannot enqueue twice.
-- Claims and retries live here, not in the connector: the connector only sends.
CREATE TABLE message_deliveries (
    id uuid PRIMARY KEY,
    connector_id uuid NOT NULL REFERENCES connectors(id) ON DELETE CASCADE,
    title text NOT NULL DEFAULT '',
    chat_type text NOT NULL CHECK (chat_type IN ('single','group','webhook')),
    chat_id text NOT NULL DEFAULT '',
    content text NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','sending','sent','failed')),
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    claimed_until timestamptz,
    error text NOT NULL DEFAULT '',
    delivered_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX message_deliveries_due ON message_deliveries(next_attempt_at)
    WHERE status IN ('pending','sending');

-- A task is an unattended turn on a local wall-clock timetable. The connector
-- and the destination are only an address: sending is done by message_deliveries.
--
-- A task either starts a fresh conversation for every run, or keeps one thread
-- and appends each run to it. The thread is created lazily on the first run and
-- is only ever written by the scheduler; NULL means the next reuse run creates one.
CREATE TABLE scheduled_tasks (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name text NOT NULL,
    prompt text NOT NULL,
    agent_id uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    notify_connector_id uuid REFERENCES connectors(id) ON DELETE SET NULL,
    notify_chat_type text NOT NULL DEFAULT 'webhook' CHECK (notify_chat_type IN ('single','group','webhook')),
    notify_chat_id text NOT NULL DEFAULT '',
    timezone text NOT NULL,
    hour smallint NOT NULL CHECK (hour BETWEEN 0 AND 23),
    minute smallint NOT NULL CHECK (minute BETWEEN 0 AND 59),
    weekdays jsonb NOT NULL DEFAULT '[0,1,2,3,4,5,6]'::jsonb,
    cron_expression text NOT NULL DEFAULT '',
    conversation_mode text NOT NULL DEFAULT 'new' CHECK (conversation_mode IN ('new','reuse')),
    conversation_id uuid REFERENCES conversations(id) ON DELETE SET NULL,
    enabled boolean NOT NULL DEFAULT true,
    next_run_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX scheduled_tasks_due ON scheduled_tasks(next_run_at) WHERE enabled;
CREATE INDEX scheduled_tasks_owner ON scheduled_tasks(owner_id, created_at DESC);

-- One row per claimed slot. Delivery is keyed by the run id, so a completed run
-- can be joined to its push without another table.
CREATE TABLE scheduled_task_runs (
    id uuid PRIMARY KEY,
    task_id uuid NOT NULL REFERENCES scheduled_tasks(id) ON DELETE CASCADE,
    scheduled_for timestamptz NOT NULL,
    status text NOT NULL CHECK (status IN ('running','completed','failed')),
    conversation_id uuid REFERENCES conversations(id) ON DELETE SET NULL,
    delivery_connector_id uuid REFERENCES connectors(id) ON DELETE SET NULL,
    delivery_chat_type text NOT NULL DEFAULT 'webhook',
    delivery_chat_id text NOT NULL DEFAULT '',
    result text NOT NULL DEFAULT '',
    error text NOT NULL DEFAULT '',
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    UNIQUE (task_id, scheduled_for)
);
CREATE UNIQUE INDEX scheduled_task_one_running ON scheduled_task_runs(task_id) WHERE status = 'running';
CREATE INDEX scheduled_task_runs_latest ON scheduled_task_runs(task_id, started_at DESC);
