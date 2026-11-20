-- A task either starts its own conversations from an agent, or runs a
-- conversation the person already has. The second case needs no agent: the
-- thread already pins its provider, model and instructions.
ALTER TABLE scheduled_tasks ALTER COLUMN agent_id DROP NOT NULL;

-- An agent may be deleted while a task that points at one of its threads stays.
-- The thread keeps its copied configuration, so the task should survive too.
ALTER TABLE scheduled_tasks DROP CONSTRAINT IF EXISTS scheduled_tasks_agent_id_fkey;
ALTER TABLE scheduled_tasks ADD CONSTRAINT scheduled_tasks_agent_id_fkey
    FOREIGN KEY (agent_id) REFERENCES agents (id) ON DELETE SET NULL;
