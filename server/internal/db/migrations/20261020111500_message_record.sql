-- What a reply is, beyond its text: what it thought, who wrote it, what it cost, and whether
-- the reader thought it was any good.
--
-- `reasoning` is not a display nicety. A thinking model streams its working-out on a channel
-- of its own, and some vendors refuse to continue a tool-using turn unless every assistant
-- turn hands its own reasoning back — DeepSeek answers "The `reasoning_content` in the
-- thinking mode must be passed back to the API." Storage is what makes the second step of a
-- tool call possible at all.
--
-- `provider` and `model_id` live on the message rather than being read back through the
-- conversation: a thread can move between providers and models, and an old reply has to keep
-- saying what actually produced it. The same goes for the token counts — "what did this reply
-- cost" is a question about a row, and a conversation total cannot answer it.
--
-- `cached_tokens` is part of `prompt_tokens`, not additional to it: it says how much of what
-- was sent the endpoint already had. `cache_write_tokens` is the other side of that and is
-- zero on vendors that report only reads. Zero also means "the endpoint reported nothing" —
-- a stream that carried no usage object, or a turn stopped before the end.
--
-- Feedback is one row per person per message. A rating is a position, not a history:
-- withdrawing it deletes the row, which is why there is no "no opinion" value — absence is
-- that state.

ALTER TABLE messages ADD COLUMN IF NOT EXISTS reasoning text NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN IF NOT EXISTS prompt_tokens integer NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS completion_tokens integer NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS cached_tokens integer NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS provider text NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN IF NOT EXISTS cache_write_tokens integer NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS message_feedback (
    message_id uuid NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    rating     smallint NOT NULL CHECK (rating IN (1, -1)),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (message_id, user_id)
);
