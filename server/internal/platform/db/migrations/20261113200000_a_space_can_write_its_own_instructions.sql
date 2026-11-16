-- A space is where a team works, and what a team works by — its definitions, its conventions, who
-- its readers are — is worth telling the model once for the space rather than in every thread.
-- Empty is the normal case: a space says nothing and inherits the platform's behaviour.
ALTER TABLE groups ADD COLUMN instructions TEXT NOT NULL DEFAULT '';
