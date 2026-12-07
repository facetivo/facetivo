ALTER TABLE mcp_oauth_codes
    ADD COLUMN grant_duration_days smallint NOT NULL DEFAULT 0 CHECK (grant_duration_days IN (0, 1, 7, 30));

ALTER TABLE mcp_oauth_grants
    ADD COLUMN fixed_expiration boolean NOT NULL DEFAULT false;
