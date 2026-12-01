ALTER TABLE dataset_measures ADD COLUMN bound_expression jsonb
    CHECK (bound_expression IS NULL OR jsonb_typeof(bound_expression) = 'object');

CREATE TABLE dataset_definitions (
    group_id uuid REFERENCES groups(id) ON DELETE CASCADE,
    owner_id uuid REFERENCES users(id) ON DELETE CASCADE,
    scope_type text GENERATED ALWAYS AS (CASE WHEN group_id IS NULL THEN 'user' ELSE 'group' END) STORED,
    scope_id uuid GENERATED ALWAYS AS (COALESCE(group_id, owner_id)) STORED,
    dataset_id uuid NOT NULL REFERENCES datasets(id) ON DELETE CASCADE,
    name text NOT NULL,
    version bigint NOT NULL CHECK (version > 0),
    retired boolean NOT NULL DEFAULT false,
    CHECK ((group_id IS NULL) <> (owner_id IS NULL)),
    PRIMARY KEY (scope_type, scope_id, dataset_id, name)
);

CREATE INDEX dataset_definitions_dataset ON dataset_definitions(dataset_id);
CREATE INDEX dataset_definitions_group ON dataset_definitions(group_id) WHERE group_id IS NOT NULL;
CREATE INDEX dataset_definitions_owner ON dataset_definitions(owner_id) WHERE owner_id IS NOT NULL;

CREATE TABLE dataset_definition_versions (
    scope_type text NOT NULL,
    scope_id uuid NOT NULL,
    dataset_id uuid NOT NULL,
    name text NOT NULL,
    version bigint NOT NULL CHECK (version > 0),
    kind text NOT NULL CHECK (kind IN ('metric', 'filter')),
    description text NOT NULL,
    expression text NOT NULL,
    PRIMARY KEY (scope_type, scope_id, dataset_id, name, version),
    FOREIGN KEY (scope_type, scope_id, dataset_id, name)
        REFERENCES dataset_definitions(scope_type, scope_id, dataset_id, name) ON DELETE CASCADE
);

ALTER TABLE sql_runs ADD COLUMN bound_statement text NOT NULL DEFAULT '';
