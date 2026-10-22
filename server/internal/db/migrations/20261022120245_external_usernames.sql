ALTER TABLE users DROP CONSTRAINT users_username_check;
ALTER TABLE users ADD CONSTRAINT users_username_check
    CHECK (external_subject IS NOT NULL OR username ~ '^[a-z0-9][a-z0-9._-]{2,31}$');

UPDATE users
   SET username = external_subject, version = version + 1, updated_at = now()
 WHERE external_subject IS NOT NULL AND username <> external_subject;
