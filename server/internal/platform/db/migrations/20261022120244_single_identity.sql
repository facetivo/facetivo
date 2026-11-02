-- One table, one identity, two ways in.
--
-- The account is the row in users. A standalone deployment opens it with the
-- password_hash on that row; an external one with the subject its issuer vouches
-- for, stored beside it. Neither is a second table: nothing here keys a person the
-- way the two dropped at the bottom do.
--
-- A subject only means something inside the issuer that assigned it, so the pair is
-- what has to be unique — leaving the issuer out would let a second issuer's
-- subject resolve to an account it never vouched for.
ALTER TABLE users ADD COLUMN IF NOT EXISTS external_issuer text;
ALTER TABLE users ADD COLUMN IF NOT EXISTS external_subject text;

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_subject_needs_issuer;
ALTER TABLE users ADD CONSTRAINT users_subject_needs_issuer
    CHECK (external_subject IS NULL OR external_issuer IS NOT NULL);

CREATE UNIQUE INDEX IF NOT EXISTS users_external_subject_uniq
    ON users (external_issuer, external_subject)
    WHERE external_subject IS NOT NULL;

-- The password stays on the row, but both columns become optional, because which
-- one a deployment fills is a deployment decision: a standalone one writes a hash
-- and never a pair, an external one the pair and never a hash. A schema that
-- insisted on either would be insisting on the other door.
ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash text;
ALTER TABLE users ALTER COLUMN password_hash DROP NOT NULL;

-- must_change_password is what init.sql already described: a password somebody
-- else typed opens the account once, then only asks to be replaced. It keeps its
-- shape here rather than being redefined.
ALTER TABLE users ADD COLUMN IF NOT EXISTS must_change_password boolean NOT NULL DEFAULT false;

-- The two tables the pair above replaces. No rows are carried over: an identity is
-- the pair, and a secret belongs to the row that holds it.
DROP TABLE IF EXISTS user_credentials;
DROP TABLE IF EXISTS user_identities;
