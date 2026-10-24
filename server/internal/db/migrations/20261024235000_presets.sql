-- Presets: a playbook or a guideline, written once and installed into a conversation's context.
--
-- One table for both because they are the same physical thing — a titled piece of text somebody
-- wrote — and only differ in how many a context may hold: a playbook is 0 or 1, a guideline is any
-- number. That rule lives in assembly, not in the shape of a row.
--
-- A preset is owned like a page: by a person, or by a group. Null `group_id` means personal, visible
-- to its owner alone; a group owns it means the team space, which is the same idea `documents` uses
-- rather than a second one invented here.
CREATE TABLE IF NOT EXISTS presets (
    id         uuid PRIMARY KEY,
    owner_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    group_id   uuid REFERENCES groups (id) ON DELETE RESTRICT,
    key        text NOT NULL
               CONSTRAINT presets_key_chk CHECK (key ~ '^[a-z0-9][a-z0-9_-]{0,59}$'),
    kind       text NOT NULL
               CONSTRAINT presets_kind_chk CHECK (kind IN ('playbook', 'guideline')),
    title      text NOT NULL,
    body       text NOT NULL DEFAULT '',
    enabled    boolean NOT NULL DEFAULT true,
    version    bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT presets_title_length CHECK (char_length(title) <= 120),
    CONSTRAINT presets_body_length CHECK (char_length(body) <= 20000)
);

CREATE UNIQUE INDEX IF NOT EXISTS presets_group_key
    ON presets (group_id, key) WHERE group_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS presets_person_key
    ON presets (owner_id, key) WHERE group_id IS NULL;

-- What one conversation has installed. Null means nothing has been chosen and the platform's own
-- prompt is the whole prompt.
--
-- `playbook` is a value, not a list: two flows cannot run at once. `guidelines` is a list because
-- constraints stack — and it is ordered, because the last one read is the one the model weighs most.
-- Keys here are preset ids, not the human `key`: a rename must not break a conversation that
-- installed it.
ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS assembly jsonb NOT NULL DEFAULT 'null'::jsonb;
