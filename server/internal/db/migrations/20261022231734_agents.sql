-- An agent is a conversation somebody saved the settings of.
--
-- It holds what a thread already holds — provider, model, budget, effort, instructions — plus the
-- two things a thread does not have: a name to pick it by, and the set of tools it may reach for.
-- Nothing here is a new execution path: starting a thread from an agent copies these columns into
-- `conversations` and records where the copy came from. The conversation is the record; the agent
-- is the template.
--
-- `tools` is an allowlist over the registry. JSON null means every tool the run could reach; an
-- empty array means none, which is a real answer for an agent that is only a way of talking. The
-- two are different shapes on purpose: "I did not narrow anything" and "I narrowed it to nothing"
-- are not the same decision, and a page drawing switches has to be able to say which.
-- It is not a grant: a tool still checks the permissions of whoever the run belongs to. It narrows
-- what the catalogue offers, which is focus and cost rather than authority.
--
-- `asks` is whether a run may stop and ask a person. An unattended run removes the tool whatever
-- this says, but an agent may also decide it wants to decide.

INSERT INTO permissions (key, name, description, category, sort_order) VALUES
    ('ai:agents:create', 'Create agents', 'Save a named set of instructions, model and tools.', 'ai', 85)
ON CONFLICT (key) DO NOTHING;

CREATE TABLE IF NOT EXISTS agents (
    id               uuid PRIMARY KEY,
    owner_id         uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name             text NOT NULL,
    description      text NOT NULL DEFAULT '',
    -- A glyph the page knows by name, the same contract a tool's appearance has: what a bot looks
    -- like is the page's business, and a name is what lets a page with a different set of pictures
    -- draw the same agent.
    icon             text NOT NULL DEFAULT '',
    provider_id      uuid NOT NULL REFERENCES providers (id) ON DELETE CASCADE,
    model_id         text NOT NULL,
    context_window   integer NOT NULL DEFAULT 0,
    reasoning_effort text NOT NULL DEFAULT '',
    system_prompt    text NOT NULL DEFAULT '',
    tools            jsonb NOT NULL DEFAULT 'null'::jsonb,
    asks             boolean NOT NULL DEFAULT true,
    starters         jsonb NOT NULL DEFAULT '[]'::jsonb,
    version          bigint NOT NULL DEFAULT 1,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);

-- A picker with two agents of the same name is a picker nobody can use. The name is unique per
-- owner rather than globally: two people may each have a "Sales analyst" and never meet.
CREATE UNIQUE INDEX IF NOT EXISTS agents_owner_name_uniq ON agents (owner_id, lower(name));
CREATE INDEX IF NOT EXISTS agents_owner_updated ON agents (owner_id, updated_at DESC);

-- The conversation records the copy and where it came from. `agent_id` is SET NULL rather than
-- CASCADE: deleting an agent must not delete the threads it wrote. The name and version survive on
-- the conversation so the transcript can still say what it was made from.
ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS agent_id uuid REFERENCES agents (id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS agent_name text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS agent_version bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS tools jsonb NOT NULL DEFAULT 'null'::jsonb,
    ADD COLUMN IF NOT EXISTS asks boolean NOT NULL DEFAULT true,
    ADD COLUMN IF NOT EXISTS starters jsonb NOT NULL DEFAULT '[]'::jsonb;

CREATE INDEX IF NOT EXISTS conversations_agent_idx
    ON conversations (agent_id) WHERE agent_id IS NOT NULL;
