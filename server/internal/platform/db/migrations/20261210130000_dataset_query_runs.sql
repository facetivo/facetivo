CREATE TABLE dataset_query_runs (
    id uuid PRIMARY KEY,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id text NOT NULL,
    domain_id text NOT NULL,
    source_id text NOT NULL,
    engine text NOT NULL,
    statement text NOT NULL,
    max_rows integer NOT NULL CHECK (max_rows > 0),
    binding text NOT NULL,
    timeout_seconds integer NOT NULL CHECK (timeout_seconds > 0),
    queue_timeout_seconds integer NOT NULL CHECK (queue_timeout_seconds > 0),
    status text NOT NULL DEFAULT 'queued' CHECK (status IN
        ('queued', 'running', 'succeeded', 'failed', 'timed_out', 'interrupted')),
    submit_key uuid NOT NULL,
    queued_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    lease_until timestamptz,
    error jsonb,
    answer jsonb,
    UNIQUE (actor_id, submit_key)
);

CREATE INDEX dataset_query_runs_queued_idx ON dataset_query_runs (queued_at, id) WHERE status = 'queued';
CREATE INDEX dataset_query_runs_running_idx ON dataset_query_runs (source_id, lease_until) WHERE status = 'running';
CREATE INDEX dataset_query_runs_finished_idx ON dataset_query_runs (finished_at) WHERE finished_at IS NOT NULL;
