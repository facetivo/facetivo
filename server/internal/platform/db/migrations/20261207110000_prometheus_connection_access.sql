-- Keep the audience of existing connections. New connections use the open default.
ALTER TABLE prometheus_connections ADD COLUMN restricted boolean NOT NULL DEFAULT true;
ALTER TABLE prometheus_connections ALTER COLUMN restricted SET DEFAULT false;

CREATE TABLE prometheus_connection_users (
    connection_id uuid NOT NULL REFERENCES prometheus_connections (id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (connection_id, user_id)
);

CREATE INDEX prometheus_connection_users_by_user ON prometheus_connection_users (user_id);
