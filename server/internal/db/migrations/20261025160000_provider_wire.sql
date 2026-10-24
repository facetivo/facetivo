-- An endpoint is more than a hostname: what it speaks, how it spells an effort, whether it caches.
--
-- `kind` says which wire a provider answers on. Stored rather than derived from the URL, because a
-- Bedrock endpoint and an OpenAI-compatible one are both just a hostname, and guessing wrong turns a
-- working connection into a validation error at the first call. `region` is where a Bedrock provider
-- lives; an OpenAI one leaves it empty and keeps its URL. A Bedrock credential is not stored here at
-- all — it is the AWS SDK's own chain, so the role the pod already runs as is enough and no key
-- outlives the process that needed it.
ALTER TABLE providers
    ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'openai',
    ADD COLUMN IF NOT EXISTS region text NOT NULL DEFAULT '';

ALTER TABLE providers DROP CONSTRAINT IF EXISTS providers_kind_chk;
ALTER TABLE providers
    ADD CONSTRAINT providers_kind_chk CHECK (kind IN ('openai', 'bedrock'));

-- How the endpoint wants an effort written, as the endpoint's own fragment.
--
-- Which efforts a model accepts is a per-model fact and sits in the models column. How one is spelled
-- is per endpoint and does not reduce to one shape: OpenAI takes `reasoning_effort`, Nova takes
-- `reasoningConfig` with a declared type, Claude takes a token budget. Rather than a constant per
-- vendor, the column holds the fragment itself — YAML merged into the request's extra fields, with
-- {{effort}} standing where the chosen tier goes. Empty means nothing is sent.
ALTER TABLE providers ADD COLUMN IF NOT EXISTS reasoning text NOT NULL DEFAULT '';

-- Whether a request's prefix is worth keeping.
--
-- Bedrock reads a cache point as "everything up to here", so a conversation that only ever appends
-- hits the previous turn's cache and pays for the new turn alone — which is most of a long thread. It
-- is off by default because it is a property of the model, not of the endpoint: a model that does not
-- cache refuses the marker rather than ignoring it.
ALTER TABLE providers ADD COLUMN IF NOT EXISTS cache boolean NOT NULL DEFAULT false;

-- A thinking model's working-out is not replayable without the signature the vendor signs it with.
--
-- The text is already kept for the transcript; this column is the other half of the same fact. Bedrock
-- refuses an assistant turn that hands its reasoning back without it, so a conversation that crosses
-- turns — which is every conversation with a tool in it — needs the signature beside the words.
ALTER TABLE messages ADD COLUMN IF NOT EXISTS reasoning_signature text NOT NULL DEFAULT '';
