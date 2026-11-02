-- An agent is a way of working, and a way of working can belong to a group.
--
-- Until now every agent was personal and reached other people only through a grant or by being
-- `platform`. That is fine for handing one agent to one person, and wrong for a team's shared
-- assistant: it has no home, it does not appear beside the group's pages, and every new member
-- needs a grant of their own.
--
-- `group_id` is what a page has: the group the agent belongs to. Its members may use it because
-- they are in the group — no grant needed. Grants and `visibility = 'platform'` still answer the
-- other question (sharing beyond the home), and an agent with no group is personal, as before.
ALTER TABLE agents ADD COLUMN IF NOT EXISTS group_id uuid REFERENCES groups (id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS agents_group_idx ON agents (group_id);
