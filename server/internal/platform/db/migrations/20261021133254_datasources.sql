-- Data sources: databases the platform can reach on someone's behalf.
--
-- `engine` is the dialect, not the wire protocol. StarRocks and Doris speak the
-- MySQL protocol but are not MySQL: the driver that talks to them is the same,
-- and everything that actually differs — which catalog tables exist, what
-- VERSION() answers, which functions are legal — is dialect knowledge that lives
-- in the Go registry next to the driver, not in a second column here.
--
-- The set of engines is therefore not a CHECK constraint: adding a dialect is a
-- code change, and a constraint would turn it into a code change plus a
-- migration. The service validates against the registry and the console reads
-- the list from it, so a wrong value never reaches this table.
--
-- Connection is server-side only. The password is sealed before it lands here
-- and the API never returns it — only password_hint, the same mask a provider
-- credential gets.

CREATE TABLE IF NOT EXISTS datasources (
    id            uuid PRIMARY KEY,
    slug          text NOT NULL
                  CONSTRAINT datasources_slug_chk
                  CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$'),
    name          text NOT NULL,
    engine        text NOT NULL,

    host          text NOT NULL,
    port          integer NOT NULL
                  CONSTRAINT datasources_port_chk
                  CHECK (port BETWEEN 1 AND 65535),
    database_name text NOT NULL,
    username      text NOT NULL,

    -- Sealed with AES-256-GCM before it reaches this column; the API only ever
    -- returns password_hint. Nullable: a local or trusted-network instance is
    -- allowed to authenticate without one.
    password      bytea,
    password_hint text NOT NULL DEFAULT '',

    -- Extra driver parameters, merged into the DSN query string. An escape hatch
    -- rather than a modelled feature: sslmode, charset and friends are the
    -- driver's business, and a column per knob would only fall behind.
    params        jsonb NOT NULL DEFAULT '{}'::jsonb,

    enabled       boolean NOT NULL DEFAULT true,
    version       integer NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS datasources_slug_lower_uniq ON datasources (lower(slug));
CREATE INDEX IF NOT EXISTS datasources_enabled_idx ON datasources (enabled);

INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('data:datasources:create', 'Connect data sources', 'Add a database the platform can query.',            'data', 10),
    ('data:datasources:update', 'Edit data sources',    'Change where a data source points, or its credential.', 'data', 20),
    ('data:datasources:delete', 'Delete data sources',  'Remove a data source and its stored credential.',     'data', 30),
    ('data:datasources:test',   'Test data sources',    'Open a connection to check reachability.',            'data', 40)
ON CONFLICT (key) DO NOTHING;
