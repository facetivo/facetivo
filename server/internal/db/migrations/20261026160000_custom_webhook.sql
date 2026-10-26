-- Custom outbound webhooks reuse the encrypted connector credential and
-- the existing webhook delivery target. No private endpoint is stored in plaintext.
ALTER TABLE im_connectors DROP CONSTRAINT im_connectors_kind_check;
ALTER TABLE im_connectors ADD CONSTRAINT im_connectors_kind_check
    CHECK (kind IN ('wecom', 'wecom_webhook', 'custom_webhook'));
ALTER TABLE im_connectors DROP CONSTRAINT im_connectors_credentials_check;
ALTER TABLE im_connectors ADD CONSTRAINT im_connectors_credentials_check CHECK (
    (kind = 'wecom' AND bot_id IS NOT NULL AND bot_id <> '' AND agent_id IS NOT NULL)
    OR (kind IN ('wecom_webhook', 'custom_webhook') AND bot_id IS NULL AND agent_id IS NULL)
);
