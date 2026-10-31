-- A page's name is what a conversation calls it, so it only has to be unique where it is used: in
-- the tree it lives in. A group's tree and each person's own are different homes, and two people
-- both having a "notes" is not a collision — it is two people.
--
-- The identity in a URL is the id, which is unique everywhere; the name is a name.

DROP INDEX IF EXISTS documents_slug_uniq;

CREATE UNIQUE INDEX IF NOT EXISTS documents_slug_personal_uniq
    ON documents (owner_id, lower(slug)) WHERE group_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS documents_slug_group_uniq
    ON documents (group_id, lower(slug)) WHERE group_id IS NOT NULL;
