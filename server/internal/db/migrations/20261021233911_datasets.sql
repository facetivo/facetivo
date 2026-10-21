-- A dataset is what a table means, not the table itself.
--
-- `kind` decides where it comes from: `physical` is a table somebody already has, `virtual` is a
-- query that stands in for one — the shape Superset calls a virtual dataset. A virtual dataset is
-- kept as SQL rather than as a parsed tree because it is read back and sent to the engine exactly
-- as written, the same decision the query path makes.
--
-- The columns are rows of their own rather than a JSON blob because they are the semantics: which
-- of them is a time, which may be grouped by, which may be summed. A model choosing how to answer
-- a question reads these, and a blob would make every one of those questions a decode.
CREATE TABLE IF NOT EXISTS datasets (
    id            uuid PRIMARY KEY,
    slug          text NOT NULL,
    name          text NOT NULL,
    datasource_id uuid NOT NULL REFERENCES datasources (id) ON DELETE CASCADE,
    kind          text NOT NULL,
    schema_name   text NOT NULL DEFAULT '',
    table_name    text NOT NULL DEFAULT '',
    statement     text NOT NULL DEFAULT '',
    description   text NOT NULL DEFAULT '',
    enabled       boolean NOT NULL DEFAULT true,
    restricted    boolean NOT NULL DEFAULT false,
    version       bigint NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT datasets_kind_check CHECK (kind IN ('physical', 'virtual')),
    CONSTRAINT datasets_source_check CHECK (
        (kind = 'physical' AND table_name <> '')
        OR (kind = 'virtual' AND statement <> ''))
);

CREATE UNIQUE INDEX IF NOT EXISTS datasets_slug_uniq ON datasets (lower(slug));
CREATE INDEX IF NOT EXISTS datasets_datasource_idx ON datasets (datasource_id, lower(name));

-- One column's meaning. `is_dimension` is not "may I group by it": every column may be grouped by,
-- and that is a query's decision. It is "its own value may enter the result" — an id or an amount
-- can be grouped and still is not an answer anybody asked for, while a status or a day is.
--
-- A temporal column is a dimension, is filterable and is aggregatable by nature; what changes at
-- query time is only the grain it is bucketed into, which is the query's business rather than a
-- property stored here.
CREATE TABLE IF NOT EXISTS dataset_columns (
    dataset_id     uuid NOT NULL REFERENCES datasets (id) ON DELETE CASCADE,
    name           text NOT NULL,
    type           text NOT NULL DEFAULT '',
    expression     text NOT NULL DEFAULT '',
    is_temporal    boolean NOT NULL DEFAULT false,
    is_filterable  boolean NOT NULL DEFAULT true,
    is_dimension   boolean NOT NULL DEFAULT false,
    is_aggregatable boolean NOT NULL DEFAULT false,
    -- How this column is formatted, as a JSON bag of specs.
    --
    -- One column rather than a column per setting, because these accumulate: a layout, a time
    -- zone, a currency, a number format. Each one added as its own column is a migration, and a
    -- schema that grows a field every time somebody has a formatting idea. Keys the platform does
    -- not know are kept as written.
    --
    -- For a time the bag carries `kind` ('layout' or 'epoch'), `layout` (a Go layout, written the
    -- way the value looks) or `unit` ('s', 'ms', 'us', 'ns'), and an optional `tz`. It is what a
    -- filter has to be written in, not what the column has to be converted to: `day >= '2026-09-01'`
    -- compares the column as stored, where `cast(day as timestamp)` throws the index away. A layout
    -- whose fields are out of order cannot be compared that way at all — the platform warns when
    -- one is written and accepts it anyway, because the person may know something it does not.
    format jsonb NOT NULL DEFAULT '{}'::jsonb,
    description    text NOT NULL DEFAULT '',
    -- Free-form labels a reader or a model can browse by: 'currency', 'pii', 'revenue'. Not an
    -- enum, because the useful set is discovered rather than designed.
    tags           jsonb NOT NULL DEFAULT '[]'::jsonb,
    position       integer NOT NULL DEFAULT 0,
    PRIMARY KEY (dataset_id, name)
);

-- A measure is an aggregation over the dataset's own columns: SUM(amount * fx_rate) is a measure,
-- a column is not. It has no expression of its own beyond that — the engine evaluates it, and the
-- platform's job is to say it exists and what it means.
CREATE TABLE IF NOT EXISTS dataset_measures (
    dataset_id  uuid NOT NULL REFERENCES datasets (id) ON DELETE CASCADE,
    name        text NOT NULL,
    expression  text NOT NULL,
    description text NOT NULL DEFAULT '',
    tags        jsonb NOT NULL DEFAULT '[]'::jsonb,
    position    integer NOT NULL DEFAULT 0,
    PRIMARY KEY (dataset_id, name)
);

-- Who may query a restricted dataset, once one is restricted.
--
-- Two gates rather than one: the connection says whether this platform may read through it at
-- all, and the dataset says which of its tables the person is allowed to see. A dataset inside a
-- connection somebody cannot reach is not reachable either, so both are checked.
CREATE TABLE IF NOT EXISTS dataset_grants (
    dataset_id     uuid NOT NULL REFERENCES datasets (id) ON DELETE CASCADE,
    principal_type text NOT NULL,
    principal_id   uuid NOT NULL,
    granted_by     uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (dataset_id, principal_type, principal_id)
);

INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('data:datasets:create', 'Create datasets',
     'Describe a table or a query as a dataset with typed columns and measures.', 'data', 60),
    ('data:datasets:update', 'Edit datasets',
     'Change a dataset''s columns, measures, statement, and who may query it.', 'data', 61),
    ('data:datasets:delete', 'Delete datasets', 'Remove a dataset.', 'data', 62)
ON CONFLICT (key) DO NOTHING;
