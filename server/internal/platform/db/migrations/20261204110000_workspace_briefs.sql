CREATE TABLE workspace_briefs (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    group_id uuid REFERENCES groups (id) ON DELETE CASCADE,
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 20000),
    source text NOT NULL DEFAULT '' CHECK (char_length(source) <= 2048),
    applicability text NOT NULL DEFAULT '' CHECK (char_length(applicability) <= 1000),
    effective_from date,
    effective_until date,
    published boolean NOT NULL DEFAULT true,
    fingerprint bytea NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (effective_until IS NULL OR effective_from IS NULL OR effective_until >= effective_from)
);

CREATE INDEX workspace_briefs_personal_list ON workspace_briefs (owner_id, updated_at DESC, id) WHERE group_id IS NULL;
CREATE INDEX workspace_briefs_group_list ON workspace_briefs (group_id, updated_at DESC, id) WHERE group_id IS NOT NULL;
CREATE UNIQUE INDEX workspace_briefs_personal_fingerprint ON workspace_briefs (owner_id, fingerprint) WHERE group_id IS NULL;
CREATE UNIQUE INDEX workspace_briefs_group_fingerprint ON workspace_briefs (group_id, fingerprint) WHERE group_id IS NOT NULL;
