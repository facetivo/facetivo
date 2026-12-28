-- Databases that ran the original usage migrations already have all rows.
-- Keep the ledger and its primary keys intact when switching writers.
DROP TRIGGER IF EXISTS messages_usage ON messages;
DROP FUNCTION IF EXISTS record_message_token_usage();
DROP VIEW IF EXISTS message_token_usage;
