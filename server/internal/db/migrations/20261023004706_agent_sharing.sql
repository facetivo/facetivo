-- An agent may be used by people other than the one who wrote it.
--
-- Two mechanisms, deliberately not one:
--
--   visibility = 'platform'  every active account may start a thread from it;
--   agent_grants             this person, or this group, may start a thread from it.
--
-- A grant is *use*, not *edit*. The owner remains the only editor, and a run is always
-- authorized as the person running it: a shared agent's tools are checked against that person's
-- permissions, never the author's. There is no "run as the author" mode, for the same reason
-- there is no system account.
--
-- Visibility is an agent column rather than a grant with a null principal because "everybody"
-- is a property of the agent, not somebody it was granted to. Keeping it separate also means a
-- page can say "open to the platform" without reading a special row out of a grants table.

ALTER TABLE agents ADD COLUMN IF NOT EXISTS visibility text NOT NULL DEFAULT 'private';
ALTER TABLE agents DROP CONSTRAINT IF EXISTS agents_visibility_chk;
ALTER TABLE agents ADD CONSTRAINT agents_visibility_chk
    CHECK (visibility IN ('private', 'platform'));

CREATE TABLE IF NOT EXISTS agent_grants (
    agent_id       uuid NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    -- 'user' or 'group'. A role is deliberately not a principal: a role is a set of capabilities,
    -- and a share is a decision about one agent rather than a second way to write down a role.
    principal_type text NOT NULL CHECK (principal_type IN ('user', 'group')),
    principal_id   uuid NOT NULL,
    -- Who granted it. A grant is a decision, and a decision has an author.
    granted_by     uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, principal_type, principal_id)
);

-- "What may this person reach" is asked when the agent list is drawn; "who may reach this" only
-- when the sharing page is. The principal index serves the first.
CREATE INDEX IF NOT EXISTS agent_grants_principal
    ON agent_grants (principal_type, principal_id);
