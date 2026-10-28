-- Scheduled runs own their timetable; completed results are queued by the connector's delivery system.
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
    notify_connector_id uuid REFERENCES im_connectors(id) ON DELETE SET NULL,
    notify_chat_type text NOT NULL DEFAULT 'single' CHECK (notify_chat_type IN ('single','group','webhook')),
    notify_chat_id text NOT NULL DEFAULT '',
    timezone text NOT NULL,
    hour smallint NOT NULL CHECK (hour BETWEEN 0 AND 23),
    minute smallint NOT NULL CHECK (minute BETWEEN 0 AND 59),
    weekdays jsonb NOT NULL DEFAULT '[0,1,2,3,4,5,6]'::jsonb,
    cron_expression text NOT NULL DEFAULT '',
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
    delivery_connector_id uuid REFERENCES im_connectors(id) ON DELETE SET NULL,
    delivery_chat_type text NOT NULL DEFAULT 'single' CHECK (delivery_chat_type IN ('single','group','webhook')),
    delivery_chat_id text NOT NULL DEFAULT '',
    UNIQUE(task_id, scheduled_for)
);
CREATE UNIQUE INDEX scheduled_task_one_running ON scheduled_task_runs(task_id) WHERE status = 'running';
CREATE INDEX scheduled_task_runs_latest ON scheduled_task_runs(task_id, started_at DESC);

ALTER TABLE im_deliveries ADD COLUMN source_run_id uuid UNIQUE REFERENCES scheduled_task_runs(id) ON DELETE CASCADE;
