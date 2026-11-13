-- What people do in the product: which kind of thing they were looking at, for how long, and which
-- one of them. The unit is an entity, not a URL — a path is the router's shape of the day, and
-- counting by it makes a rename look like a change in behaviour.
--
-- The fourth record, and the poorest of them: names, ids, durations, counts. No statement, no
-- message, no text a person typed.
CREATE TABLE IF NOT EXISTS events (
    id          uuid PRIMARY KEY,
    -- Arrival order, which two events in the same millisecond still have; a trail read back from
    -- `occurred_at` alone cannot tell them apart.
    seq         bigint GENERATED ALWAYS AS IDENTITY,
    occurred_at timestamptz NOT NULL,
    name        text NOT NULL,
    actor_id    uuid,
    session_id  text NOT NULL,
    -- The kind of thing on screen, and which one: 'dataset' with an id is one dataset, 'dataset'
    -- with none is the list.
    entity      text NOT NULL,
    entity_id   text NOT NULL DEFAULT '',
    props       jsonb NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS events_by_time ON events (occurred_at);
CREATE INDEX IF NOT EXISTS events_by_name ON events (name, occurred_at);
CREATE INDEX IF NOT EXISTS events_by_entity ON events (entity, occurred_at);
CREATE INDEX IF NOT EXISTS events_by_actor ON events (actor_id, occurred_at);
CREATE INDEX IF NOT EXISTS events_by_session ON events (session_id);

-- Behaviour is its own axis: how the product is used, not what it is made of. Three keys because the
-- three readings differ — a summary, one person's numbers, one person's visits.
INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('analytics:read', 'Read behaviour analytics',
     'See how the product is used: screens, time spent, counts, actions. Aggregate only.',
     'analytics', 10),
    ('analytics:people', 'Read one person''s visits',
     'Narrow the aggregate to one account and read its numbers.',
     'analytics', 20),
    ('analytics:sessions', 'Read one person''s sessions',
     'When each visit happened and the order it went in. The detail behind a person''s numbers.',
     'analytics', 30)
ON CONFLICT (key) DO NOTHING;
