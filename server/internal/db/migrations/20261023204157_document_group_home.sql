-- A page used to belong to a person and nothing else, which left the document tree with no way to
-- be anything but private. It now has a *home*: a person, or a group.
--
-- Group pages are the platform's own idea of a team space, rather than a second concept beside it:
-- `groups` already exists, `group_members` already says who is in one, and the grants tables already
-- speak of `principal_type = group`. Nothing new is introduced here — a group simply owns pages.
--
-- Null means personal: visible to its owner and to nobody else, which is what every page written
-- before this migration is. Existing rows are therefore already correct.
--
-- RESTRICT rather than CASCADE: deleting a group that has pages is refused, because a page is text
-- somebody wrote and a deleted group is not a reason to lose it.
ALTER TABLE documents
  ADD COLUMN IF NOT EXISTS group_id uuid REFERENCES groups(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS documents_group_tree
  ON documents (group_id, parent_id, "position", created_at);
