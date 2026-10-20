-- A call is a message of its own; the row that remembers what became of it does not need to say
-- which message it hangs off, because its id *is* that message's id.
--
-- `message_id` was the assistant reply the call belonged to. With calls standing on their own, the
-- column only tied two tables together that already record the same moment, and it made an empty
-- reply impossible to drop: the foreign key would have taken the calls with it.

ALTER TABLE tool_calls DROP CONSTRAINT IF EXISTS tool_calls_message_id_fkey;
ALTER TABLE tool_calls DROP COLUMN IF EXISTS message_id;
ALTER TABLE tool_calls DROP COLUMN IF EXISTS step;
