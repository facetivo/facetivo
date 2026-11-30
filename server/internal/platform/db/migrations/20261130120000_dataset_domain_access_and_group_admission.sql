CREATE TABLE dataset_domain_grants (
    domain_id uuid NOT NULL REFERENCES dataset_domains (id) ON DELETE CASCADE,
    principal_type text NOT NULL CHECK (principal_type IN ('user', 'group')),
    principal_id uuid NOT NULL,
    granted_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (domain_id, principal_type, principal_id)
);

CREATE VIEW dataset_effective_grants AS
    SELECT dataset_id, principal_type, principal_id FROM dataset_grants
    UNION ALL
    SELECT d.id, g.principal_type, g.principal_id
    FROM dataset_domain_grants g JOIN datasets d ON d.domain_id = g.domain_id;

CREATE TABLE group_data_admission (
    group_id uuid PRIMARY KEY REFERENCES groups (id) ON DELETE CASCADE,
    mode text NOT NULL CHECK (mode IN ('all', 'selected')),
    version bigint NOT NULL CHECK (version > 0)
);

CREATE TABLE group_admitted_datasets (
    group_id uuid NOT NULL REFERENCES group_data_admission (group_id) ON DELETE CASCADE,
    dataset_id uuid NOT NULL REFERENCES datasets (id) ON DELETE CASCADE,
    PRIMARY KEY (group_id, dataset_id)
);

CREATE TABLE group_admitted_domains (
    group_id uuid NOT NULL REFERENCES group_data_admission (group_id) ON DELETE CASCADE,
    domain_id uuid NOT NULL REFERENCES dataset_domains (id) ON DELETE CASCADE,
    PRIMARY KEY (group_id, domain_id)
);

CREATE INDEX group_admitted_datasets_dataset_idx ON group_admitted_datasets (dataset_id);
CREATE INDEX group_admitted_domains_domain_idx ON group_admitted_domains (domain_id);

ALTER TABLE audit_events DROP CONSTRAINT audit_events_entity;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_entity
    CHECK (entity_type IN ('dataset', 'datasource', 'dataset_domain', 'group'));
