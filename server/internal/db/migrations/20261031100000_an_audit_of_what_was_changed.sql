-- Two trails, because they answer two questions.
--
-- `queries` already says what the platform ran against somebody's database. This adds the other
-- half: who changed what — a dataset's definition, a datasource's connection, either one's grants.
-- A question about "why did this number change" ends at the first trail; "who made this column
-- mean something else" ends here.
--
-- The row is written after the change is committed, in its own request: an audit that rolls back
-- with the thing it describes is a record of what somebody tried, not of what happened.
--
-- Nothing secret is stored. A datasource carries credentials, and a trail that copies them into a
-- second table is a trail that widened where the secret lives. A changed secret is recorded as
-- changed, and that is the fact an audit needs.
--
-- An audit nobody can check is a log. Every row carries a digest of itself and of the row before it,
-- so a deleted or rewritten row breaks every row after it: not that nobody would edit it, but that
-- editing it cannot go unnoticed. `seq` exists because the chain has an order and `at` does not —
-- two events in the same millisecond would otherwise have no before and after. It is an identity
-- column, so the order is the order of inserting, which is the order things actually happened.

CREATE TABLE IF NOT EXISTS audit_events (
    id          uuid PRIMARY KEY,
    -- Position in the chain, and the only strict order this table has.
    seq         bigint GENERATED ALWAYS AS IDENTITY,
    at          timestamptz NOT NULL DEFAULT now(),
    -- Whoever is accountable. A user removed later leaves the record behind: the id is the trail's,
    -- and the name is copied in beside it so a reader does not have to resolve a deleted account.
    actor_id    uuid REFERENCES users (id) ON DELETE SET NULL,
    actor_name  text NOT NULL DEFAULT '',
    entity_type text NOT NULL,
    entity_id   uuid,
    -- The name it had at the time. A page deleted tomorrow still read `dwd_tracklog_sample_rt` when
    -- it was renamed today.
    entity_name text NOT NULL DEFAULT '',
    action      text NOT NULL,
    -- What changed: a list of {field, before, after}. Null for a delete, where the fact is the row.
    changes     jsonb,
    -- Where it was changed from, when the request carried one: the same id the logs use.
    request_id  text NOT NULL DEFAULT '',
    source      text NOT NULL DEFAULT '',
    prev_hash   text NOT NULL DEFAULT '',
    hash        text NOT NULL DEFAULT '',
    CONSTRAINT audit_events_entity CHECK (entity_type IN ('dataset', 'datasource')),
    CONSTRAINT audit_events_action CHECK (action IN ('create', 'update', 'delete', 'grants'))
);

CREATE INDEX IF NOT EXISTS audit_events_entity ON audit_events (entity_type, entity_id, at DESC);
CREATE INDEX IF NOT EXISTS audit_events_recent ON audit_events (at DESC);
CREATE INDEX IF NOT EXISTS audit_events_actor ON audit_events (actor_id, at DESC);
CREATE INDEX IF NOT EXISTS audit_events_seq ON audit_events (seq DESC);

-- The query trail learns which dataset a statement was written for, and stops holding its own
-- history hostage: deleting a datasource used to delete every query ever run against it, which is
-- the one thing an audit must not do.
ALTER TABLE queries ADD COLUMN IF NOT EXISTS dataset_id uuid REFERENCES datasets (id) ON DELETE SET NULL;
ALTER TABLE queries ADD COLUMN IF NOT EXISTS dataset_slug text NOT NULL DEFAULT '';
ALTER TABLE queries ADD COLUMN IF NOT EXISTS datasource_slug text NOT NULL DEFAULT '';

UPDATE queries q SET datasource_slug = d.slug FROM datasources d WHERE d.id = q.datasource_id AND q.datasource_slug = '';

ALTER TABLE queries DROP CONSTRAINT IF EXISTS queries_datasource_id_fkey;
ALTER TABLE queries
    ADD CONSTRAINT queries_datasource_id_fkey
    FOREIGN KEY (datasource_id) REFERENCES datasources (id) ON DELETE SET NULL;

ALTER TABLE queries ALTER COLUMN datasource_id DROP NOT NULL;

CREATE INDEX IF NOT EXISTS queries_by_dataset ON queries (dataset_id, created_at DESC)
    WHERE dataset_id IS NOT NULL;
