INSERT INTO settings (key, value) VALUES ('content.language', '{"locale":""}') ON CONFLICT DO NOTHING;

-- Applying a platform language can swap two existing names in one workspace.
DROP INDEX agents_owner_name_key_uniq;
ALTER TABLE agents ADD COLUMN name_key_folded text GENERATED ALWAYS AS (lower(name_key)) STORED;
ALTER TABLE agents ADD CONSTRAINT agents_owner_name_key_uniq UNIQUE (owner_id, name_key_folded) DEFERRABLE INITIALLY IMMEDIATE;
