# Facetivo

A server-side agent platform: one Go process holds the model providers, the conversations an agent
runs in, and the accounts allowed to read them. Two Vite apps sit on top of it — the workbench,
where a conversation happens, and the console, where the platform is administered.

```
┌───────────────────┐         ┌──────────────────────────┐
│ apps/workbench    │         │ apps/admin               │
│ threads · agents  │         │ accounts · roles         │
│ context · notes   │         │ providers · datasources │
└───────────────────┘         └──────────────────────────┘
          │                                 │
          └─────────────────────────────────┘
                           │ /api
                           ▼
              ┌────────────────────────┐
              │ server/   Go 1.27      │
              │ net/http · PostgreSQL  │
              └────────────────────────┘
```

## Quick start

```bash
docker compose up -d                                      # PostgreSQL; POSTGRES_PORT=5434 if 5432 is taken

cd server && cp .env.example .env && go run ./cmd/api      # :8080, migrates and seeds the owner

cd apps/admin     && npm install && npm run dev            # :5173
cd apps/workbench && npm install && npm run dev            # :5174
```

Object bytes live in two places at once: a row holds what fits in it and a bucket holds what does
not, with `APP_OBJECTS_S3_THRESHOLD` (bytes, 256 KiB by default) deciding which — a chart's rows are
read straight out of the table, a picture somebody uploaded is not. Each row says where its own bytes
are, so turning the bucket on never strands what was stored before it. On AWS only the bucket name is
configuration. Locally, `docker compose up -d s3` runs Versity's gateway over `./.data/s3`, where
every object that went to the bucket is a file you can `ls`.

`APP_AUTH_MODE` picks the door. The default, `standalone`, serves its own sign-in form: the seeded
owner is `admin` with `APP_BOOTSTRAP_PASSWORD` — `facetivo-admin` in development, which the process
refuses to boot with once `APP_ENV=production`. The field takes either a username or an email.
`external` trusts an issuer instead and has no password anywhere; see `docs/identity.md`. `make dev`
starts the API and the console together.

An account an administrator creates — or whose password an administrator resets — signs in once and
is then asked to choose its own. Until it does, the API serves the password form and nothing else.

## Layout

```
examples/datasources/      five engines behind compose; verify.py registers and probes them
docs/                      one file per part of the runtime — see below
packages/console/          components, i18n, api client and session state shared by both apps
server/
  cmd/api/main.go          entry point: config, roles, logging, shutdown
  internal/db/             connection pool, embedded migrations (go:embed)
  internal/domain/         the records, with no framework types
  internal/{store,service}/    SQL only, then validation and policy
  internal/agent/          the tool protocol: appearance, schema, prompt, asking
  internal/datasource/     engine registry and pool for databases this platform does not own
  internal/api/            routes, middleware, handlers
  test/smoke.py            end-to-end checks against a running API
apps/workbench/src/        the conversation and agent surface
apps/admin/src/            the console
```

## Images

| Image | What it is |
| --- | --- |
| `ghcr.io/facetivo/facetivo-api` | Go binary, migrations embedded, `:8080` |
| `ghcr.io/facetivo/facetivo-admin` | the console, nginx, `/api` proxied |
| `ghcr.io/facetivo/facetivo-workbench` | the workbench, same shape |

All three ship `linux/amd64` and `linux/arm64`. The web images take `API_UPSTREAM` (default
`http://api:8080`), resolved once when nginx starts — so the name has to exist by then, and a Service
that moves needs a restart.

```bash
docker run -p 8080:8080 -e API_UPSTREAM=http://facetivo-api:8080 ghcr.io/facetivo/facetivo-admin
```

`ci` runs the checks on every push and pull request, and pushes images from `main` and `v*` tags only.

## Where to read next

Follow a [conversation turn](docs/run.md) through [context budgeting](docs/context.md),
[tool dispatch and message reads](docs/tools.md) and the [stream protocol](docs/chat-stream.md).
The [Qwen4 benchmark](docs/context-benchmark.md) measures input usage, window limits
and answer accuracy on large queries and follow-up questions. The
[artifact benchmark](docs/artifact-benchmark.md) checks saved drafts, concurrent edits
and input usage for large HTML documents and dashboards.

The other runtime guides cover `ask.md`, `memory.md`, `record.md`, `query.md`,
`identity.md`, `datasets.md` and [Workbench integrations](docs/integrations.md).

What is decided about the platform rather than about a run — identity, how authorization is
expressed, what is locked, what is sealed — is written above the code that enforces it:
`server/internal/domain` for the records and their rules, `store` for what the database is asked
to guarantee, `service` for policy.

## HTTP API

One API process serves `/api/admin/*` and `/api/workbench/*`. It runs database migrations, bootstraps
the owner and starts the workers. The former `APP_ROLES` setting has no effect.

The two route lists are in `server/internal/api/admin_routes.go` and
`server/internal/api/workbench_routes.go`. `router.go` registers shared handlers under both prefixes.
Both apps use their own paths and the same session, account roles and business authorization.
Original `/api/*` URLs continue to work as aliases, including existing links to stored objects.

A session lives in an `HttpOnly`, `SameSite=Lax` cookie. The API also accepts `Authorization: Bearer`.
Health, auth config and share-token reads are available without a session. Sign-in, sign-out and
password changes are available in `APP_AUTH_MODE=standalone`. See `docs/identity.md` for external auth.

Connect Codex or another MCP client to tools in authorized workspaces through the
[Facetivo MCP server](docs/mcp-server.md).

When migrating a split deployment, point both apps at the unified process. If the public Workbench
proxy previously relied on the backend role for path isolation, restrict that proxy to
`/api/workbench/*`, the [MCP OAuth discovery paths](docs/mcp-server.md#deploy-the-endpoint),
and any explicit legacy paths required by existing clients or links.

## Console

Both apps carry a light/dark theme and an English/Chinese switch. Styles and design tokens live in
`packages/console/src/styles.css`, under the Click UI names the LibreChat admin panel uses
(`--cui-color-*`, `--cui-radii-sm`, `--z-*`).

## Commands

```bash
make db       # PostgreSQL via docker compose
make api      # API on :8080
make admin    # console on :5173
make dev      # API and console together
make build    # bin/facetivo-api + apps/admin/dist
make lint     # go vet + tsc --noEmit
make examples-up       # the five example engines
make examples-verify   # register and probe all five against the running API
```

`python3 server/test/smoke.py` exercises the API end to end against a running instance.
