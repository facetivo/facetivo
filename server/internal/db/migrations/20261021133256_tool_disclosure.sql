-- Which tool arguments this conversation has already read.
--
-- Disclosure used to live for one run, so a model that read a schema had to read it again on
-- the next turn — a lookup bought and thrown away every round. What has been read is a fact
-- about the conversation, not about the run, so it is stored with the conversation.
ALTER TABLE conversations ADD COLUMN IF NOT EXISTS disclosed_tools text[] NOT NULL DEFAULT '{}';
