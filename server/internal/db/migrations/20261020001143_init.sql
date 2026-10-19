-- Baseline schema: roles, accounts, member groups and the capability table.
--
-- Built-in roles carry an empty name and description on purpose: their text
-- lives in the console's message catalogs, one entry per language, so the
-- database holds no English to leak into a translated interface. A role a team
-- creates does carry its own text, because nobody can translate a name they
-- invented.
--
-- `rank` answers "may I manage this account"; `role_permissions` answers "may I
-- perform this kind of action". They are deliberately separate questions.

CREATE TABLE IF NOT EXISTS roles (
    key         text PRIMARY KEY,
    rank        integer NOT NULL,
    builtin     boolean NOT NULL DEFAULT true,
    is_default  boolean NOT NULL DEFAULT false,
    version     integer NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS roles_default_uniq ON roles (is_default) WHERE is_default;

-- A role's name is data, and data that people read exists in more than one
-- language: each row here is one language's rendering of one role. Built-in
-- roles ship with a row per catalog language; a role a team creates starts with
-- the language its author was using.
CREATE TABLE IF NOT EXISTS role_translations (
    role_key    text NOT NULL REFERENCES roles (key) ON DELETE CASCADE,
    locale      text NOT NULL,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    PRIMARY KEY (role_key, locale)
);

INSERT INTO roles (key, rank, builtin, is_default) VALUES
    ('owner',  1, true, false),
    ('admin',  2, true, false),
    ('member', 3, true, true)
ON CONFLICT (key) DO NOTHING;

INSERT INTO role_translations (role_key, locale, name, description) VALUES
    ('owner', 'en', 'Owner', 'Full control, including role changes and platform settings.'),
    ('owner', 'zh', '所有者', '拥有全部权限，包括变更角色与调整平台设置。'),
    ('admin', 'en', 'Admin', 'Manage users and day-to-day operations.'),
    ('admin', 'zh', '管理员', '管理用户与日常运维。'),
    ('member', 'en', 'Member', 'Standard account with read-only access to the console.'),
    ('member', 'zh', '成员', '标准账号，仅可只读访问控制台。')
ON CONFLICT (role_key, locale) DO NOTHING;

CREATE TABLE IF NOT EXISTS users (
    id            uuid PRIMARY KEY,
    username      text NOT NULL
                  CHECK (username ~ '^[a-z0-9][a-z0-9._-]{2,31}$'),
    email         text,
    name          text NOT NULL,
    password_hash text NOT NULL,
    role_key      text NOT NULL REFERENCES roles (key),
    status        text NOT NULL DEFAULT 'active'
                  CHECK (status IN ('active', 'invited', 'suspended')),
    -- Set when a password was handed out rather than chosen: the seeded owner,
    -- or an admin reset. Login still works once, then the console insists on a
    -- new password before anything else.
    must_change_password boolean NOT NULL DEFAULT false,
    version       integer NOT NULL DEFAULT 1,
    last_login_at timestamptz,
    deleted_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS users_username_lower_uniq ON users (lower(username));

-- Several accounts may have no email; the ones that do stay unique even after a
-- soft delete, so revoked addresses are never recycled.
CREATE UNIQUE INDEX IF NOT EXISTS users_email_lower_uniq
    ON users (lower(email)) WHERE email IS NOT NULL;

CREATE INDEX IF NOT EXISTS users_role_idx ON users (role_key) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS users_status_idx ON users (status) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS users_created_at_idx ON users (created_at DESC) WHERE deleted_at IS NULL;

-- Groups are plain member sets: no role, no capability. A later grants layer can
-- target a group instead of enumerating accounts.
CREATE TABLE IF NOT EXISTS groups (
    id          uuid PRIMARY KEY,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    version     integer NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS groups_name_lower_uniq ON groups (lower(name));

CREATE TABLE IF NOT EXISTS group_members (
    group_id uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    added_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, user_id)
);

CREATE INDEX IF NOT EXISTS group_members_user_idx ON group_members (user_id);

CREATE TABLE IF NOT EXISTS permissions (
    key         text PRIMARY KEY,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    category    text NOT NULL DEFAULT 'general',
    sort_order  integer NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS role_permissions (
    role_key       text NOT NULL REFERENCES roles (key) ON DELETE CASCADE,
    permission_key text NOT NULL REFERENCES permissions (key) ON DELETE CASCADE,
    PRIMARY KEY (role_key, permission_key)
);

CREATE INDEX IF NOT EXISTS role_permissions_role_idx ON role_permissions (role_key);

INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('users:create',  'Create accounts',   'Add accounts and set their initial password.', 'people', 10),
    ('users:update',  'Edit accounts',     'Rename, re-email and change roles.',           'people', 20),
    ('users:suspend', 'Suspend accounts',  'Move an account between active, invited and suspended.', 'people', 30),
    ('users:delete',  'Delete accounts',   'Revoke an account for good.',                   'people', 40),

    ('groups:create',  'Create groups',    'Add member groups.',                            'people', 50),
    ('groups:update',  'Edit groups',      'Rename or re-describe a group.',                 'people', 60),
    ('groups:delete',  'Delete groups',    'Remove a group and its membership.',             'people', 70),
    ('groups:members', 'Change membership','Add and remove accounts in a group.',            'people', 80),

    ('roles:create',      'Create roles',      'Add a role below your own.',                 'platform', 10),
    ('roles:update',      'Edit roles',        'Rename a role or change its default flag.',  'platform', 20),
    ('roles:delete',      'Delete roles',      'Remove a role nothing is assigned to.',      'platform', 30),
    ('roles:permissions', 'Change permissions','Grant and revoke capabilities on a role.',   'platform', 40),

    ('providers:create', 'Connect providers', 'Add a model endpoint.',                       'platform', 50),
    ('providers:update', 'Edit providers',    'Change an endpoint, its credential or models.','platform', 60),
    ('providers:delete', 'Delete providers',  'Remove an endpoint and its stored credential.', 'platform', 70)
ON CONFLICT (key) DO NOTHING;

INSERT INTO role_permissions (role_key, permission_key)
SELECT 'owner', key FROM permissions
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_key, permission_key)
SELECT 'admin', key FROM permissions WHERE key LIKE 'users:%' OR key LIKE 'groups:%'
ON CONFLICT DO NOTHING;
