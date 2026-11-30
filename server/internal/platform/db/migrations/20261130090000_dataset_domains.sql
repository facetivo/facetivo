CREATE TABLE dataset_domains (
    id uuid PRIMARY KEY,
    name text NOT NULL CHECK (btrim(name) <> ''),
    description text NOT NULL DEFAULT '',
    datasource_id uuid NOT NULL REFERENCES datasources (id) ON DELETE RESTRICT,
    version bigint NOT NULL DEFAULT 1,
    UNIQUE (id, datasource_id)
);

CREATE UNIQUE INDEX dataset_domains_name_uniq ON dataset_domains (lower(name));
CREATE INDEX dataset_domains_source_idx ON dataset_domains (datasource_id);

-- Existing datasets start as standalone until an administrator assigns them to a domain.
-- MATCH SIMPLE allows an explicitly assigned inline dataset to have no physical connection.
ALTER TABLE datasets
    ADD COLUMN domain_id uuid REFERENCES dataset_domains (id) ON DELETE RESTRICT,
    ADD CONSTRAINT datasets_domain_source_fk
        FOREIGN KEY (domain_id, datasource_id) REFERENCES dataset_domains (id, datasource_id),
    DROP COLUMN open_to_join;

CREATE INDEX datasets_domain_idx ON datasets (domain_id, lower(name));

DROP TABLE dataset_relations;

-- A query log can identify every dataset used in a domain query.
ALTER TABLE queries
    ADD COLUMN dataset_ids uuid[] NOT NULL DEFAULT '{}',
    ADD COLUMN dataset_slugs jsonb NOT NULL DEFAULT '[]';
CREATE INDEX queries_dataset_ids_idx ON queries USING gin (dataset_ids);
