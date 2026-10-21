-- Disclosure is a residency, not a boolean.
--
-- A tool whose arguments have been read is sent with every request until it falls out of use:
-- permanently resident wastes the window on tools nobody calls any more, and dropping it the
-- moment it is used buys the same lookup again on the next turn. So the record is a map from a
-- tool's name to the turn it was last read or called, and a tool is resident while that turn is
-- within the residency window.
ALTER TABLE conversations DROP COLUMN IF EXISTS disclosed_tools;

ALTER TABLE conversations
    ADD COLUMN disclosed_tools jsonb NOT NULL DEFAULT '{}'::jsonb;
