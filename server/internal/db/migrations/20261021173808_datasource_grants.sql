-- Who may query through a data source, when the answer is not everybody.
--
-- Two axes on purpose. `data:datasources:query` says a person may run a statement at all;
-- a grant says through which connection. A role is a set of capabilities, not a list of
-- databases, and folding the two together would mean one role per connection.
--
-- `restricted` is the switch. Off — the default, and what every connection was before this
-- table existed — means anyone holding the capability may query. On, and the only way in is a
-- grant to the person, or to a group they belong to. A role is deliberately not a principal
-- here: a role already decides capabilities, and a role grant would be a second way of writing
-- down what `role_permissions` says once.

ALTER TABLE datasources ADD COLUMN IF NOT EXISTS restricted boolean NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS datasource_grants (
    datasource_id  uuid NOT NULL REFERENCES datasources (id) ON DELETE CASCADE,
    -- 'user' or 'group'. Groups are the platform's unit of "these people", which is why a
    -- decision about one connection is expressed with them rather than with a role.
    principal_type text NOT NULL CHECK (principal_type IN ('user', 'group')),
    principal_id   uuid NOT NULL,
    -- Who granted it. A grant is a decision, and a decision has an author.
    granted_by     uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (datasource_id, principal_type, principal_id)
);

-- The check a query makes is on the principal, not on the connection: "what may this person
-- reach" is asked on every tool call, and "who may reach this" only when a page is drawn.
CREATE INDEX IF NOT EXISTS datasource_grants_principal
    ON datasource_grants (principal_type, principal_id);
