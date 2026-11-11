-- Objects: bytes put away under an id, and the prefix they were put under.
--
-- This is a store, not a table of answers. `dataset_answers` is a cache — keyed by the question,
-- thrown away when it expires, and nothing may depend on a row being there. An object is the other
-- thing: handed over, addressable, and read instead of being produced again.
--
-- One table for every kind. The row is the same shape whatever the bytes are: an id, who put it
-- there, and the bytes. `kind` is the producer's own word for what it stored, which a reader needs
-- before it parses anything; nothing here interprets it.
--
-- The body is bytes rather than jsonb. A reader parses it once and draws it; a jsonb column would be
-- parsed on write into a representation nobody reads, then serialised again on the way out.
-- `content_type` says what the bytes are. Inline, because what a run can hand back is bounded well
-- under what a row holds; `size` is written down so the day that changes, the decision is made from
-- measurements rather than a guess.

CREATE TABLE IF NOT EXISTS objects (
    id           uuid PRIMARY KEY,
    owner_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- The space it was put in. Readable by its owner and by the members of that space, which is the
    -- rule the question that produced it was asked under.
    group_id     uuid REFERENCES groups (id) ON DELETE CASCADE,
    kind         text NOT NULL,
    content_type text NOT NULL DEFAULT 'application/json',
    -- Where it lives: the prefix the caller gave, followed by the name generated for this row.
    -- `document/<id>/revenue/` and a generated name make `document/<id>/revenue/<name>`.
    --
    -- Nothing in this column is parsed. A slash is a character, not a separator: a reader's question
    -- is a string prefix — "everything under this, newest first" — and every row under one is written
    -- by the same caller with the same prefix. The name is generated rather than asked for, so two
    -- runs of one job land side by side instead of overwriting each other.
    --
    -- Null is a real answer: bytes that only the reply that asked for them ever draws are addressed
    -- by their id alone, and belong to no prefix.
    prefix       text CONSTRAINT objects_prefix_chk
                 CHECK (prefix IS NULL OR char_length(prefix) BETWEEN 1 AND 1024),
    -- What this row came from, as one coordinate: `kind:id`.
    --
    -- One column rather than a kind and an id side by side, because the two are only ever meaningful
    -- together — a kind with no id names nothing, and an id with no kind cannot be looked up. Here
    -- the malformed row cannot exist, and "put away with no origin at all" is simply null.
    --
    -- Deliberately not a foreign key: an object may come from a tool's answer, from a person
    -- uploading one, or from a migration that carried old rows across, and a column can only
    -- reference one table. The sweep is what knows what each kind means — it asks the table that
    -- kind names whether the row is still there — and a kind it does not know is a kind whose rows
    -- are never reclaimed, which is the right answer for "written by hand, on purpose".
    origin       text CONSTRAINT objects_origin_chk
                 CHECK (origin ~ '^[a-z][a-z0-9_]*:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'),
    -- When it lost its origin. Written by the sweep that found it gone — there is no foreign key
    -- here to do it — and measured from the loss rather than from the write: a row put away in
    -- January and orphaned this morning has had a morning's grace, not a year's.
    orphaned_at  timestamptz,
    -- The rest of what it is, as pairs: `report=revenue`, `period=week-42`. A prefix is one dimension
    -- and these are all the others — `report` and `period` are both questions somebody asks, and one
    -- string can only be ordered one way. Values are strings because the app writes strings; a number
    -- written here by hand would never match a filter.
    meta         jsonb NOT NULL DEFAULT '{}'::jsonb,
    size         bigint NOT NULL,
    body         bytea NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- "Everything under this prefix", newest first: the query a page makes, and the one a routine job
-- makes when it wants the run it did this morning. Text pattern ops, because a prefix is matched by
-- a prefix — a string one, which is all it is.
CREATE INDEX IF NOT EXISTS objects_prefix_idx ON objects (prefix text_pattern_ops)
    WHERE prefix IS NOT NULL;

CREATE INDEX IF NOT EXISTS objects_prefix_created ON objects (prefix, created_at DESC)
    WHERE prefix IS NOT NULL;

-- "rows whose part is revenue" is a containment question, and containment is what a GIN index answers.
CREATE INDEX IF NOT EXISTS objects_meta_idx ON objects USING gin (meta);

-- The sweep, when it asks which rows came from a kind it knows how to check. Text pattern ops,
-- because that question is a string one — `origin LIKE 'tool_call:%'` — and because the kind is the
-- first half of the coordinate. Partial, because a row with no origin at all has nothing to match.
CREATE INDEX IF NOT EXISTS objects_origin_idx ON objects (origin text_pattern_ops)
    WHERE origin IS NOT NULL;

-- What the sweep deletes: rows that have lost their origin, oldest loss first. Partial for the same
-- reason — a row that still has one is never looked at, and that is almost every row.
CREATE INDEX IF NOT EXISTS objects_orphan_idx ON objects (orphaned_at) WHERE orphaned_at IS NOT NULL;
