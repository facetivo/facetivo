-- Objects: bytes in the database, or bytes in a bucket, and the row says which.
--
-- The bytes were a `bytea` column because a reply's chart and a page's segment are small. An object
-- can now be a picture, and a bucket is the right place for the ones that are: the row keeps what it
-- is, the bucket keeps the bytes.
--
-- `storage_key` is stored rather than derived from the id: a key is a deployment's choice — a bucket
-- prefix, a folder per tenant — and a row that guessed it would stop reading its own bytes the day
-- that choice changed.
ALTER TABLE objects ADD COLUMN IF NOT EXISTS storage text NOT NULL DEFAULT 'postgres';
ALTER TABLE objects ADD COLUMN IF NOT EXISTS storage_key text;

-- A row whose bytes are in a bucket has no body here, and "no bytes" has to be sayable.
ALTER TABLE objects ALTER COLUMN body DROP NOT NULL;

ALTER TABLE objects ADD CONSTRAINT objects_storage_is_known
    CHECK (storage IN ('postgres', 's3'));

-- Where the bytes are is not a filter anybody reads by; it is a fact about a row they already have.
COMMENT ON COLUMN objects.storage IS 'postgres: body is in this row. s3: body is at storage_key.';
