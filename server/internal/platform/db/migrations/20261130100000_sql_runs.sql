CREATE TABLE sql_runs (
    id uuid PRIMARY KEY,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    surface text NOT NULL CHECK (surface IN ('admin', 'workbench')),
    group_id text NOT NULL DEFAULT '',
    domain_id text NOT NULL DEFAULT '',
    source_id text NOT NULL DEFAULT '',
    engine text NOT NULL DEFAULT '',
    statement text NOT NULL,
    script boolean NOT NULL DEFAULT false,
    max_rows integer NOT NULL CHECK (max_rows > 0),
    binding text NOT NULL,
    timeout_seconds integer NOT NULL CHECK (timeout_seconds > 0),
    queue_timeout_seconds integer NOT NULL CHECK (queue_timeout_seconds > 0),
    status text NOT NULL DEFAULT 'queued' CHECK (status IN
        ('queued', 'running', 'cancelling', 'succeeded', 'failed', 'cancelled', 'timed_out', 'interrupted')),
    submit_key uuid NOT NULL,
    queued_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    lease_until timestamptz,
    error jsonb,
    results_truncated boolean NOT NULL DEFAULT false,
    UNIQUE (actor_id, surface, submit_key)
);

CREATE INDEX sql_runs_owner_idx ON sql_runs (actor_id, surface, queued_at DESC);
CREATE INDEX sql_runs_queued_idx ON sql_runs (queued_at) WHERE status = 'queued';
CREATE INDEX sql_runs_running_idx ON sql_runs (source_id, lease_until) WHERE status IN ('running', 'cancelling');
CREATE INDEX sql_runs_finished_idx ON sql_runs (finished_at) WHERE finished_at IS NOT NULL;

CREATE TABLE sql_run_results (
    run_id uuid REFERENCES sql_runs(id) ON DELETE CASCADE,
    position integer NOT NULL,
    info jsonb NOT NULL,
    rows jsonb NOT NULL,
    PRIMARY KEY (run_id, position)
);

CREATE TABLE sql_run_policies (
    source_id uuid PRIMARY KEY REFERENCES datasources(id) ON DELETE CASCADE,
    concurrency integer NOT NULL CHECK (concurrency BETWEEN 1 AND 6),
    queue_timeout_seconds integer NOT NULL CHECK (queue_timeout_seconds BETWEEN 1 AND 1800),
    execution_timeout_seconds integer NOT NULL CHECK (execution_timeout_seconds BETWEEN 1 AND 1800)
);
