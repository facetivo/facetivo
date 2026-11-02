-- Starters become a set of translations rather than one list.
--
-- A starter is read by the person opening the thread, and that person may not share the author's
-- language. The shape is a map from an interface language to the questions written in it:
--
--   {"zh": ["...", "..."], "en": ["...", "..."], "*": ["..."]}
--
-- `*` is the fallback the author writes deliberately; the page chooses exact language, then base
-- language, then `*`. It never machine-translates at render time: what is shown is what will be
-- sent, and the author chose every word of it.
--
-- Existing rows are arrays, so they become the fallback. An empty array becomes an empty map,
-- which is the new "no starters" — not a fallback set with nothing in it.

UPDATE agents
SET starters = CASE
    WHEN jsonb_array_length(starters) = 0 THEN '{}'::jsonb
    ELSE jsonb_build_object('*', starters)
END
WHERE jsonb_typeof(starters) = 'array';

UPDATE conversations
SET starters = CASE
    WHEN jsonb_array_length(starters) = 0 THEN '{}'::jsonb
    ELSE jsonb_build_object('*', starters)
END
WHERE jsonb_typeof(starters) = 'array';

ALTER TABLE agents ALTER COLUMN starters SET DEFAULT '{}'::jsonb;
ALTER TABLE conversations ALTER COLUMN starters SET DEFAULT '{}'::jsonb;
