-- Settings the platform keeps about itself rather than about a person or a page.
CREATE TABLE IF NOT EXISTS settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    version    bigint NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('platform:settings:update', 'Change platform settings',
     'Choose the model that names conversations and anything else the platform decides for itself.',
     'platform', 80)
ON CONFLICT (key) DO NOTHING;

INSERT INTO role_permissions (role_key, permission_key, granted) VALUES
    ('owner', 'platform:settings:update', true),
    ('admin', 'platform:settings:update', true)
ON CONFLICT (role_key, permission_key) DO NOTHING;
