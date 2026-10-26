-- A slug names something in the API, and the rows that carry one did not agree on what it may
-- hold: a dataset's took an underscore, a connection's and a provider's could not. The names people
-- actually type are database and schema names — odcdw_online_db, odcdw.online — so the narrower
-- rule was the wrong one, and it was written twice: once in the service and once in this table.
--
-- One rule now, in both: lowercase letters, digits, dots, dashes and underscores, three to forty
-- characters, starting and ending on a letter or a digit.

ALTER TABLE datasources DROP CONSTRAINT IF EXISTS datasources_slug_chk;
ALTER TABLE datasources
    ADD CONSTRAINT datasources_slug_chk
    CHECK (slug ~ '^[a-z0-9][a-z0-9._-]{1,38}[a-z0-9]$');

ALTER TABLE providers DROP CONSTRAINT IF EXISTS providers_slug_chk;
ALTER TABLE providers
    ADD CONSTRAINT providers_slug_chk
    CHECK (slug ~ '^[a-z0-9][a-z0-9._-]{1,38}[a-z0-9]$');
