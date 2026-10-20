-- Providers, and with them the three-segment permission keys: once a second
-- domain exists, `providers:create` stops saying which one it belongs to.
--
-- A new file rather than an edit to 20261019230400_init.sql: the runner keys
-- applied files by name alone, so a change made to a file that already ran would
-- never reach an existing database.

CREATE TABLE IF NOT EXISTS providers (
    id              uuid PRIMARY KEY,
    slug            text NOT NULL
                    CONSTRAINT providers_slug_chk
                    CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$'),
    name            text NOT NULL,
    base_url        text NOT NULL,

    -- Sealed with AES-256-GCM before it reaches this column; the API only ever
    -- returns credential_hint.
    credential      bytea,
    credential_hint text NOT NULL DEFAULT '',

    models          jsonb NOT NULL DEFAULT '[]'::jsonb,
    enabled         boolean NOT NULL DEFAULT true,
    version         integer NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS providers_slug_lower_uniq ON providers (lower(slug));
CREATE INDEX IF NOT EXISTS providers_enabled_idx ON providers (enabled);

-- The built-in roles' grants are code (`DefaultGrant`), so role_permissions holds
-- overrides from here on, and an override is either a grant or a revocation. The
-- column is added with a default because existing rows need one; the default is
-- dropped again so every later insert has to say which it means.
ALTER TABLE role_permissions ADD COLUMN IF NOT EXISTS granted boolean NOT NULL DEFAULT true;
ALTER TABLE role_permissions ALTER COLUMN granted DROP DEFAULT;

-- The rows the first baseline seeded for owner and admin go with the keys they
-- named: the delete cascades to role_permissions.
DELETE FROM permissions WHERE key IN (
    'users:create', 'users:update', 'users:suspend', 'users:delete',
    'groups:create', 'groups:update', 'groups:delete', 'groups:members',
    'roles:create', 'roles:update', 'roles:delete', 'roles:permissions',
    'providers:create', 'providers:update', 'providers:delete'
);

INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('platform:users:create',  'Create accounts',   'Add accounts and set their initial password.', 'people', 10),
    ('platform:users:update',  'Edit accounts',     'Rename, re-email and change roles.',           'people', 20),
    ('platform:users:suspend', 'Suspend accounts',  'Move an account between active, invited and suspended.', 'people', 30),
    ('platform:users:delete',  'Delete accounts',   'Revoke an account for good.',                   'people', 40),

    ('platform:groups:create',  'Create groups',    'Add member groups.',                            'people', 50),
    ('platform:groups:update',  'Edit groups',      'Rename or re-describe a group.',                 'people', 60),
    ('platform:groups:delete',  'Delete groups',    'Remove a group and its membership.',             'people', 70),
    ('platform:groups:members', 'Change membership','Add and remove accounts in a group.',            'people', 80),

    ('platform:roles:create',      'Create roles',      'Add a role below your own.',                 'platform', 10),
    ('platform:roles:update',      'Edit roles',        'Rename a role or change its default flag.',  'platform', 20),
    ('platform:roles:delete',      'Delete roles',      'Remove a role nothing is assigned to.',      'platform', 30),
    ('platform:roles:permissions', 'Change permissions','Grant and revoke capabilities on a role.',   'platform', 40),

    ('ai:providers:create', 'Connect providers', 'Add a model endpoint.',                       'platform', 50),
    ('ai:providers:update', 'Edit providers',    'Change an endpoint, its credential or models.','platform', 60),
    ('ai:providers:delete', 'Delete providers',  'Remove an endpoint and its stored credential.', 'platform', 70)
ON CONFLICT (key) DO NOTHING;
