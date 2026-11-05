-- A webhook address and its headers are public configuration, not a secret.
-- Only the WeCom bot's Bot Secret stays sealed in secret_ciphertext.
ALTER TABLE im_connectors
    ADD COLUMN IF NOT EXISTS webhook_url text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS webhook_headers jsonb NOT NULL DEFAULT '{}'::jsonb;
