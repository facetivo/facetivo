-- Whether everyone who has an account here may see this group and what it holds. Members can see it
-- either way, and this does not add members: a grant made to the group stays a grant to them.
ALTER TABLE groups ADD COLUMN IF NOT EXISTS everyone boolean NOT NULL DEFAULT false;
