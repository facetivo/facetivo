# Facetivo

Admin console for a server-side agent platform: accounts, roles and groups. The agent runtime (sessions, tools, quotas) is not part of this skeleton.

```
React 19 + TypeScript + Vite   ──/api──▶   Go 1.27 + PostgreSQL
     (apps/admin/)                          (server/)
```

## Quick start

```bash
# 1. PostgreSQL
docker compose up -d              # POSTGRES_PORT=5434 if 5432 is taken

# 2. API (port 8080)
cd server
cp .env.example .env              # replace APP_JWT_SECRET outside development
go run ./cmd/api                  # migrates and seeds the owner on boot

# 3. Console (port 5173)
cd apps/admin
npm install
npm run dev
```

The seeded owner is `admin` with the password from `APP_BOOTSTRAP_PASSWORD` — `facetivo-admin` in development, which the process refuses to boot with once `APP_ENV=production`. The login field accepts either username or email.

`make dev` runs both sides. Extra flags: `-envfile <path>` points at a dotenv file other than `./.env`; `APP_ROLES=admin|workbench` limits which plane a process serves.

## Layout

```
compose.yaml                 PostgreSQL for local development
server/
  cmd/api/main.go            entry point: config, roles, logging, shutdown
  internal/config/           env parsing (caarlos0/env), -envfile
  internal/db/               connection pool, embedded migrations (go:embed)
  internal/domain/           User / Role / Status / Group, no framework types
  internal/store/            SQL only; the single layer that touches database/sql
  internal/service/          validation, permission policy, password hashing
  internal/auth/             JWT issue/parse, bcrypt
  internal/api/              routes, middleware, handlers
  internal/httpx/            error envelope, JSON helpers, request logging
  test/smoke.py              end-to-end checks against a running API
apps/admin/src/
  pages/                     Login / Overview / Users / Groups / Roles
  components/                ui.tsx, UserDrawer, icons
  layouts/AppLayout.tsx      sidebar, topbar, theme and language switches
  i18n/                      message catalogs (en, zh), locale resolution, useI18n
  state/  lib/               session + toast, api client, formatting, theme
  styles.css                 design tokens and all styles (light/dark)
```

## Design

| Topic | Decision | Why |
| --- | --- | --- |
| Identity | `username` is required and unique (`lower(username)`); `email` is optional contact data; login takes either | Platform accounts do not always have a mailbox. `username` never contains `@`, so one field can match both without ambiguity |
| Groups | `groups` + `group_members`, many-to-many, no role and no capability | A group only answers "who belongs together"; a later grant or quota layer can target it without reshaping roles |
| Session | JWT in an `HttpOnly` + `SameSite=Lax` cookie, 12h; `Authorization: Bearer` also accepted | The browser never sees the token; scripts can still call the API |
| Concurrency | `users.version` optimistic lock, `PATCH` carries `expectedVersion`, mismatch returns 409 | Matches the optimistic locking used elsewhere on the platform |
| Deletion | Soft delete (`deleted_at`); usernames and emails are never recycled | Admin actions need a trail, and old handles must not be re-claimable |
| Permission | Role rank (owner 100 / admin 80 / member 10); strictly higher rank may manage | Enough for a skeleton; replaceable by capability checks later |
| Invariants | The last owner cannot be demoted, suspended or deleted; nobody can delete themselves | Prevents locking the platform out of administration |
| Process roles | `APP_ROLES` lists `admin` / `workbench`; unset means both. Routes of an absent role are not mounted at all | Single container for the open-source build, one process per network zone when compliance requires it |
| Routing | `net/http` ServeMux with method patterns (`GET /api/users/{userID}`) | Go 1.22+ covers what we need; no router dependency |
| Config | Every field carries an `env` tag; `-envfile` overrides the default `./.env`; environment always beats the file; missing required keys are reported together | A container only has env, a laptop only has a file, both work. Policy (cross-field rules, role whitelist) stays in `Validate()` |
| Migrations | One SQL baseline, embedded with `go:embed`, applied in lexical order inside a transaction, ledger in `schema_migrations`. The run holds a PostgreSQL advisory lock and only the admin role runs it | No migration tool; deployment is a single binary, and two processes starting together serialize instead of colliding |
| Errors | `{"error":{code,message,fields}}` | The console maps `fields` straight onto form inputs |
| i18n | Flat typed catalogs; `en` defines the key set and `zh` is typed against it. The locale comes from `localStorage`, then the browser, and drives `Intl` date and relative-time formatting | A missing translation fails `tsc` instead of putting a raw key on screen. Two locales do not justify a framework |

There is no CORS layer: the console talks to `/api` through the Vite proxy in development and through the same origin in production, and the session cookie is `SameSite=Lax` anyway.

## HTTP API

Everything except `health` and `login` needs a session. `/api/auth/*` and `/api/health` exist under every role; `/api/overview` and below only when `APP_ROLES` includes `admin`.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/health` | Version, environment, roles, uptime |
| POST | `/api/auth/login` | Sign in (`identifier` = username or email), sets the cookie |
| POST | `/api/auth/logout` | Clear the cookie |
| GET | `/api/auth/me` | Current account |
| PATCH | `/api/auth/me` | Change own display name |
| POST | `/api/auth/me/password` | Change own password |
| GET | `/api/overview` | Counts, role split, recent accounts |
| GET | `/api/users` | Paged list with `q` / `role` / `status` / `sort` / `order` |
| POST | `/api/users` | Create (`username` required, `email` optional) |
| GET | `/api/users/{id}` | Detail |
| PATCH | `/api/users/{id}` | Rename, re-email, change role or status (optimistic lock) |
| DELETE | `/api/users/{id}?version=` | Soft delete |
| POST | `/api/users/{id}/password` | Admin password reset |
| GET | `/api/roles` | Built-in roles with member counts |
| GET | `/api/groups` | Paged list with member counts |
| POST | `/api/groups` | Create (owner/admin) |
| PATCH | `/api/groups/{id}` | Rename or re-describe (optimistic lock) |
| DELETE | `/api/groups/{id}?version=` | Delete group, membership cascades |
| GET | `/api/groups/{id}/members` | Members |
| POST | `/api/groups/{id}/members` | Add `{"userId"}` |
| DELETE | `/api/groups/{id}/members/{userId}` | Remove |

## Console

Visual tokens follow the Click UI naming used by the LibreChat admin panel (`--cui-color-*`, `--cui-radii-sm`, `--z-*`). The sidebar collapses to 56px and expands to 252px (`⌘B`); the topbar is 61px and carries the page title. Pages stack full width in one column.

This is a data-heavy screen, so density wins: one KPI strip instead of four cards, 36px table rows, 12px header text, `16px 20px` content padding with 12px gaps. Horizontal space is spent on columns, never on taller rows. Light and dark themes follow the system and can be toggled; no UI framework.

The topbar carries a language switch between English and 中文. The choice is remembered per browser and applies immediately, including dates and relative times.

## Commands

```bash
make db       # PostgreSQL via docker compose
make api      # API on :8080
make admin    # console on :5173
make dev      # both
make build    # bin/facetivo-api + apps/admin/dist
make lint     # go vet + tsc --noEmit
```

`python3 server/test/smoke.py` exercises the API end to end against a running instance.

## Next

1. Agent domain: `agents` / `conversations` / `runs` tables behind their own package, user id as owner.
2. Capability layer: replace `roles.rank` with `permissions` + `role_permissions`; `group_members` is already a ready subject.
3. Audit: `audit_events(actor_id, action, target_type, target_id, payload, created_at)`, written from the service layer.
4. Production: login rate limiting, CSRF double-submit, OIDC/SSO, serve `apps/admin/dist` from the same process.
