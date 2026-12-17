# Workbench usage and paths

## Investigating activity in Admin

**Overview** uses a seven-day summary. The totals link to the corresponding reports,
each bar opens the selected day, and query failures lead to the filtered query log
when the viewer has access. Account status and role distribution describe provisioned
accounts. Active users count accounts that used Workbench in the selected period.

**Insights** supports today, the last 7, 30 or 90 calendar days including today, and
a single day from that period of retained history. A snapshot carries the cutoff
through links, filters and pagination. Refresh advances the cutoff. Dates use the
browser's time zone, including daylight saving transitions.

Choose **Pages** or **Actions** to start from one step. **Paths** starts with pairs
of consecutive steps. The transitions-only option hides repeated steps and missing
successors in the initial list. The selected path can be extended in either direction.
Click its visit or user count to see matching records. Each visit opens at the first
match, with the full matched sequence highlighted and surrounding steps available.

## Counting rules

- A step is a page view or a named UI action. A click captures the interaction at the
  instrumented control. Use the query log or audit trail to check its outcome.
- A visit groups steps by authenticated account and tab visit ID. A visit can span
  midnight and appear on both days. A period counts distinct visits and accounts
  over the full interval. Adding daily reach can double-count them.
- Paths match one to eight consecutive steps within a visit in database sequence
  order. Checkpoints, leaves and session initialization do not interrupt a path.
  Each match counts, including overlapping occurrences. A branch's share uses
  occurrences as its denominator. One account or visit can follow several branches.
- Missing earlier or later steps describe the selected window. A reporting cutoff,
  missing events or an open tab can also explain these boundaries.
- The header, pages and actions cover the full period for the current population.
  A path narrows the branch breakdown, user list and visits. Their context counts
  include the other steps in those matching visits within the window.
- Visible time uses the largest cumulative checkpoint or leave associated with a
  view in the window, capped at 30 minutes per view. Hidden time is excluded.
  Missing samples are excluded from averages and percentiles and shown as a dash.
- Query totals count statements created during the period. Failures use status
  `failed`. A target is the dataset slug, sorted dataset slugs for a join, or the
  datasource slug when no dataset is present. The failure breakdown and query
  log use the same expression and time bounds. Chat metrics count conversations
  created during the period and only their queries within the same period.
- The API prunes events after 90 days and query logs after 30 days. Reports use
  retained rows directly. Older chat counts can outlive their statements.

## Collection

The authenticated Workbench shell installs one tracker per account. It tracks
resource and mode changes, skips hidden views and ignores filter values in the URL.
The tracker reuses a visit across reloads in a tab, starts another after 30 minutes
away or a change of account, and uses an eight-character local ID if initialization
fails. Requests are best effort. Failed batches are dropped.

The browser calls `POST /api/workbench/analytics/session` to create a visit and
sends ordered batches to `POST /api/workbench/events`. It flushes on a visible page
change, when hidden, on page hide, every five seconds or at 20 events. The endpoint
accepts up to 50 items per batch and returns the number stored. The server sets the
account from the request and rebuilds event properties from allowed keys.

| Event | Recorded data |
| --- | --- |
| `session.init` | Server-created visit |
| `page.view` | Page key, optional resource UUID and view ID |
| `ui.click` | Named action on that page, plus format for document creation |
| `page.stay`, `page.leave` | Cumulative visible milliseconds and optional cap marker |
| `api.error` | The ingest endpoint accepts a numeric HTTP error status. It contributes no path step. |

The tracker does not send URLs, SQL, prompts, filter or legend values, result rows,
document content, user-entered names, or integration payloads. Page and action keys
live in `packages/console/src/lib/analyticsCatalog.ts` and
`server/internal/business/analytics/catalog.go`. Each key has a localized label.
Older views without view IDs use sequence order for dwell and known list routes
are mapped on read. Historical events cannot reconstruct newly instrumented actions.

## Reporting API and access

The following GET routes are under `/api/admin`. The service enforces permissions
independently of the navigation shown in the browser.

| Route | Permission | Result |
| --- | --- | --- |
| `/analytics/insights?summary=true` | `analytics:read` | Totals, daily counts and query health without building paths |
| `/analytics/insights` | `analytics:read` | Aggregate paths, pages, actions and query health |
| `/analytics/people` | `analytics:people` | Matching accounts with optional username substring `q` |
| `/analytics/person/{actorID}` | `analytics:people` | Activity and paths for one account |
| `/analytics/sessions` | `analytics:sessions` | Visits and previews. Names and account IDs require `analytics:people` as well. |
| `/analytics/sessions/{sessionID}` | `analytics:sessions` | Ordered steps with optional resource UUID and match flags |
| `/audit/queries` | `data:datasets:update` or `data:datasources:update` | Query logs, with optional `status` and exact `target` filters |

Use RFC 3339 timestamps for the inclusive `from` and exclusive `to` bounds. Analytics
accepts an IANA `tz` and at most 90 calendar days. Use `path=dataset>dataset.analysis`
for consecutive steps. Optional `start=true` and `end=true` anchor a path to the first
or last recorded step within those bounds. Lists accept `offset` and `pageSize`
(up to 100). Both visit routes also require `analytics:people` when filtering by
`actor`. Pass `visit` from the list's `visitId` to disambiguate a session key shared
across accounts. An ambiguous key alone produces no trail.

## Verification

Run `npm run check` from the repository root and `go test ./...` from `server`.
For the database cases, set `ANALYTICS_TEST_DATABASE_URL` to a disposable PostgreSQL
database and run `go test -count=1 ./internal/business/analytics` in `server`.
These tests run migrations and create their own data. They cover matching and
pagination, access boundaries, visibility checkpoints and query log consistency.
