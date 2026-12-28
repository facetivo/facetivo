# Facetivo

## Database migrations

- Treat applied migrations in `server/internal/platform/db/migrations/` as immutable. Never edit, rename, delete or reorder them. If a migration may already have run in any environment, leave it intact.
- Put corrections, backfills and removal of obsolete database objects in a new timestamped SQL file after the latest migration. The runner records filenames in `schema_migrations` and skips versions it has already applied.
- Before merging, compare the migration directory against the target branch. Only new files should appear. For schema changes, verify that both a fresh install and an upgrade preserve the intended schema and existing data.

## Go and PostgreSQL

- Keep business decisions, orchestration and response assembly in Go so they can scale across application instances. Avoid adding stored procedures, database functions or triggers for application logic.
- Use PostgreSQL for persistence, constraints, transactions, filtering and set-based aggregation. Keep related writes atomic and retries idempotent.

## Verification

- Start with the smallest test that exercises the changed behavior. Run affected packages and relevant integration tests locally, including PostgreSQL cases that CI skips without a test database.
- Leave routine full-suite runs to CI. Broaden local coverage when a change crosses boundaries, a failure warrants it or the user requests it.
- Keep successful output to a summary. Inspect the relevant failure and surrounding lines before requesting more logs.
