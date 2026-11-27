-- Who is in a space and what they may do in it are two different questions, and until now only the
-- first one had an answer. A member is everybody; a manager is the person who adds the others and
-- keeps the space's own description straight. Installing a space used to be the creator's alone,
-- which does not survive a team with two people who run it.
ALTER TABLE group_members ADD COLUMN role TEXT NOT NULL DEFAULT 'member';

ALTER TABLE group_members ADD CONSTRAINT group_members_role_check
    CHECK (role IN ('manager', 'member'));

-- Whoever made the space keeps doing what they could already do.
UPDATE group_members m SET role = 'manager'
  FROM groups g WHERE g.id = m.group_id AND g.created_by = m.user_id;
