-- A conversation belongs to the person who started it; the group it was started in decides what
-- its tools may see.
--
-- Two different questions, deliberately kept apart. Who may read a thread is its author, and this
-- column does not change that: a conversation is somebody thinking, not a shared document. What a
-- run can reach is another matter — a thread started in a group is working with that group's pages,
-- presets and datasets, and a tool that answers with every group's material at once is answering
-- the wrong question.
--
-- Empty means personal: the tools then see what the person's own space holds, which is what every
-- conversation written before this column did.
ALTER TABLE conversations ADD COLUMN IF NOT EXISTS group_id uuid REFERENCES groups (id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS conversations_group_idx ON conversations (group_id);
