-- What a chunk carries: what was said, or what was thought.
--
-- Reasoning is streamed to the reader the same way the answer is, and the same rule has to hold
-- for it: nothing reaches the browser that the database does not already have. It used to have
-- nowhere to go — only the finished row kept it — which made the thinking the one thing a reader
-- could watch arrive and then lose to a restart.
ALTER TABLE message_chunks ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'text';

DO $$ BEGIN
    ALTER TABLE message_chunks ADD CONSTRAINT message_chunk_kind_known
        CHECK (kind IN ('text', 'reasoning'));
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;
