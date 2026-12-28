-- Run after the trigger commits, without holding its write lock on messages
-- during the scan. Live responses and the backfill share the same identity.
INSERT INTO model_token_usage
SELECT * FROM message_token_usage WHERE occurred_at >= now() - interval '90 days'
ON CONFLICT (id) DO NOTHING;
