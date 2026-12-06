ALTER TABLE dashboards ADD COLUMN published boolean NOT NULL DEFAULT true;

CREATE TABLE dashboard_drafts (
    dashboard_id uuid PRIMARY KEY REFERENCES dashboards (id) ON DELETE CASCADE,
    name text NOT NULL,
    description text NOT NULL,
    body jsonb NOT NULL,
    version bigint GENERATED ALWAYS AS IDENTITY,
    base_version bigint NOT NULL CHECK (base_version > 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);
