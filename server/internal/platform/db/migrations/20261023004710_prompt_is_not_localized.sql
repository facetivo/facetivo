-- The system prompt is behaviour, not reader-facing copy. It stays one string shared by every
-- content language: the model is asked to answer in the reader's language, not to become a
-- different agent per language. Name, description and starters remain content maps.
--
-- The previous shape stored the prompt as a language map. Take the agent's default language, then
-- English, then Chinese, then empty, so an existing agent keeps the prompt it actually used.

ALTER TABLE agents ALTER COLUMN system_prompt DROP DEFAULT;
ALTER TABLE agents ALTER COLUMN system_prompt TYPE text
    USING COALESCE(system_prompt ->> default_locale, system_prompt ->> 'en',
                   system_prompt ->> 'zh', '');
ALTER TABLE agents ALTER COLUMN system_prompt SET DEFAULT '';
