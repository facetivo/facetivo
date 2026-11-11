-- The SQL workbench runs a statement against a connection as it was written. That is a right of its
-- own, and it is neither of the two that already exist: it is not editing the connection (a person
-- trusted to debug a query is not necessarily trusted to repoint a database), and it is not asking a
-- dataset (there is no dataset in the way — that is the point of it).
--
-- Registering it here is what makes it assignable: the permissions table is the list every role is
-- resolved against, so a right with no row is a right nobody can be given and nobody can take away.
-- Admin and owner hold it by default, like every other data capability; a team's own role holds it
-- only if somebody says so.
INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('data:datasources:query', 'Run SQL on data sources',
     'Run an ad-hoc statement against a connection, from the SQL workbench.', 'data', 50)
ON CONFLICT (key) DO NOTHING;
