-- Webhook-based WeCom message push is outbound-only; Bot ID and Agent belong to WebSocket bots.
ALTER TABLE im_connectors DROP CONSTRAINT im_connectors_kind_check;
ALTER TABLE im_connectors ADD CONSTRAINT im_connectors_kind_check CHECK (kind IN ('wecom', 'wecom_webhook'));
ALTER TABLE im_connectors ALTER COLUMN bot_id DROP NOT NULL;
ALTER TABLE im_connectors ALTER COLUMN agent_id DROP NOT NULL;
ALTER TABLE im_connectors DROP CONSTRAINT im_connectors_bot_id_key;
CREATE UNIQUE INDEX im_connectors_bot_id_key ON im_connectors(bot_id) WHERE kind = 'wecom';
ALTER TABLE im_connectors ADD CONSTRAINT im_connectors_credentials_check CHECK (
    (kind = 'wecom' AND bot_id IS NOT NULL AND bot_id <> '' AND agent_id IS NOT NULL)
    OR (kind = 'wecom_webhook' AND bot_id IS NULL AND agent_id IS NULL)
);
