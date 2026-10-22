-- The name and description get translations without losing their canonical form.
--
-- A name is not just display text: it is the unique key `(owner_id, lower(name))` and the string a
-- conversation copies at creation. So the row keeps a canonical name and description — the
-- fallback — and adds maps of translations beside them. The page picks exact language, then base
-- tag, then the canonical string. A row has one name for uniqueness even when it has several for
-- reading.
--
-- This is deliberately not the shape of starters, where the fallback is `*` inside one map. The
-- canonical column has to stay a string for the unique index and for `conversations.agent_name`;
-- adding a second representation of the same fallback would be two places to keep in step.

ALTER TABLE agents
    ADD COLUMN IF NOT EXISTS name_i18n jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS description_i18n jsonb NOT NULL DEFAULT '{}';
