ALTER TABLE conversations ADD COLUMN handbook_defaults jsonb NOT NULL DEFAULT '{}'::jsonb
    CHECK (jsonb_typeof(handbook_defaults) = 'object');
