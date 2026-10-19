-- Baseline schema: roles, accounts and member groups.
-- The permission matrix is intentionally out of scope for this skeleton; role
-- rank drives "who may manage whom".

CREATE TABLE IF NOT EXISTS roles (
    key         text PRIMARY KEY,
    name        text NOT NULL,
    description text NOT NULL,
    rank        integer NOT NULL,
    builtin     boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now()
);

INSERT INTO roles (key, name, description, rank, builtin) VALUES
    ('owner',  'Owner',  'Full control, including role changes and platform settings.', 100, true),
    ('admin',  'Admin',  'Manage users and day-to-day operations.',                       80, true),
    ('member', 'Member', 'Standard account with read-only access to the console.',        10, true)
ON CONFLICT (key) DO NOTHING;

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

-- Groups are plain member sets: no role, no capability. A later grants or quota
-- layer can target a group instead of enumerating accounts.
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
