-- A connection may name no database.
--
-- For the MySQL family the name was only ever the default schema — `db.table` reads across the
-- rest — and ClickHouse treats it the same way. Empty therefore means "every database this
-- credential can see", which is what one account against a cluster holding forty of them actually
-- wants: the credential is the boundary, not a field on a form.
--
-- PostgreSQL is the exception and stays required: there the name is the connection itself, and no
-- qualifier reaches another database. That rule lives in the engine registry, next to the other
-- per-engine differences, rather than in a constraint that would have to name an engine.

ALTER TABLE datasources ALTER COLUMN database_name SET DEFAULT '';
