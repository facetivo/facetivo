-- One content model: every authored text is a map keyed by a real UI language, and the agent
-- declares which of those languages is its default.
--
-- This replaces the two earlier compromises at once:
--
--   * name/description as a canonical string plus a translation map
--   * starters as a map with a "*" fallback bucket
--
-- A fallback bucket is not a language: it cannot be selected in the editor, it carries no date
-- or direction, and it drifts from the real translations. The default locale is a real language,
-- visible and editable, and it is also the reader's fallback. Names keep a separate `name_key`
-- because the canonical name is still needed for the unique index; it is derived from the default
-- locale's name rather than kept as a second copy of the content.
--
-- Existing content is Chinese; the migration labels it `zh` and makes that the default. New agents
-- start with `en`, the platform's default interface language.

ALTER TABLE agents ADD COLUMN IF NOT EXISTS default_locale text NOT NULL DEFAULT 'en';
UPDATE agents SET default_locale = 'zh';

ALTER TABLE agents ADD COLUMN IF NOT EXISTS name_key text;
UPDATE agents SET name_key = name;
ALTER TABLE agents ALTER COLUMN name_key SET NOT NULL;
DROP INDEX IF EXISTS agents_owner_name_uniq;
CREATE UNIQUE INDEX IF NOT EXISTS agents_owner_name_key_uniq
    ON agents (owner_id, lower(name_key));

-- The old defaults are strings; a string default cannot be cast to jsonb automatically.
ALTER TABLE agents ALTER COLUMN description DROP DEFAULT;
ALTER TABLE agents ALTER COLUMN system_prompt DROP DEFAULT;

-- The name is a map now; name_key above holds the default locale's value.
ALTER TABLE agents ALTER COLUMN name TYPE jsonb
    USING (COALESCE(name_i18n, '{}'::jsonb) || jsonb_build_object('zh', name));
ALTER TABLE agents ALTER COLUMN description TYPE jsonb
    USING (COALESCE(description_i18n, '{}'::jsonb) || jsonb_build_object('zh', description));
ALTER TABLE agents ALTER COLUMN system_prompt TYPE jsonb
    USING jsonb_build_object('zh', system_prompt);
ALTER TABLE agents DROP COLUMN IF EXISTS name_i18n;
ALTER TABLE agents DROP COLUMN IF EXISTS description_i18n;

-- "*" was the Chinese fallback in the old world; it becomes the default locale's set. If a real
-- zh set already exists, it wins over the bucket.
UPDATE agents
SET starters = (jsonb_build_object('zh', starters -> '*') || (starters - '*'))
WHERE starters ? '*';

ALTER TABLE agents ALTER COLUMN description SET DEFAULT '{}'::jsonb;
ALTER TABLE agents ALTER COLUMN system_prompt SET DEFAULT '{}'::jsonb;
ALTER TABLE agents ALTER COLUMN starters SET DEFAULT '{}'::jsonb;
ALTER TABLE agents DROP CONSTRAINT IF EXISTS agents_default_locale_chk;
ALTER TABLE agents ADD CONSTRAINT agents_default_locale_chk
    CHECK (default_locale IN ('en', 'zh'));

-- A conversation copies the starter map and the default locale; the page needs both to pick a set
-- when the reader changes the interface language. The title and system prompt are already resolved
-- strings and do not need it.
ALTER TABLE conversations ADD COLUMN IF NOT EXISTS agent_default_locale text NOT NULL DEFAULT 'en';
UPDATE conversations SET agent_default_locale = 'zh';
UPDATE conversations
SET starters = (jsonb_build_object('zh', starters -> '*') || (starters - '*'))
WHERE starters ? '*';
ALTER TABLE conversations ALTER COLUMN starters SET DEFAULT '{}'::jsonb;
ALTER TABLE conversations DROP CONSTRAINT IF EXISTS conversations_agent_default_locale_chk;
ALTER TABLE conversations ADD CONSTRAINT conversations_agent_default_locale_chk
    CHECK (agent_default_locale IN ('en', 'zh'));
