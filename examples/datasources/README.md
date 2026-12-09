# Example data sources

The Compose setup runs four data source engines: PostgreSQL, MySQL, ClickHouse,
and StarRocks. StarRocks uses the MySQL driver and has its own SQL dialect.

## Run it

```bash
# 1. the engines
docker compose up -d                    # postgres, mysql, clickhouse
docker compose --profile olap up -d     # ... plus starrocks

# 2. the platform (in another terminal)
cd ../../server && go run ./cmd/api     # :8080
cd ../../apps/admin && npm run dev      # :5173

# 3. register all four and probe them
python3 verify.py
```

`verify.py` talks only to `/api/*` — the same calls the console makes — so a
green table means the console works too:

```
engine      driver      endpoint         probe  server                                            latency
postgresql  pgx         127.0.0.1:55432  ok     PostgreSQL 16.15 on aarch64-unknown-linux-musl,   9ms
mysql       mysql       127.0.0.1:53306  ok     8.4.11                                            8ms
clickhouse  clickhouse  127.0.0.1:59000  ok     24.8.14.39                                        9ms
starrocks   mysql       127.0.0.1:59030  ok     3.5.21-85fccf8                                    11ms
```

Or from the repository root: `make examples-up && make examples-verify`.

## What is where

Host ports are deliberately far from the defaults, because a developer machine
usually already has a PostgreSQL on 5432 and this file must be safe to start
next to it. Container ports are the real ones.

| Engine | Image | Host → container | Database | User / password |
| --- | --- | --- | --- | --- |
| `postgresql` | `postgres:16-alpine` | `55432 → 5432` | `analytics` | `facetivo` / `facetivo` |
| `mysql` | `mysql:8.4` | `53306 → 3306` | `analytics` | `root` / `facetivo` |
| `clickhouse` | `clickhouse/clickhouse-server:24.8-alpine` | `59000 → 9000` (native), `58123 → 8123` (HTTP) | `analytics` | `default` / `facetivo` |
| `starrocks` | `starrocks/allin1-ubuntu:3.5.21` | `59030 → 9030`, `58030 → 8030`, `58040 → 8040` | `analytics` | `root` / *(empty)* |

Every port can be moved with an environment variable (`POSTGRES_HOST_PORT`,
`MYSQL_HOST_PORT`, `CLICKHOUSE_NATIVE_HOST_PORT`, `STARROCKS_HOST_PORT`, …).
`verify.py` reads the same variables.

Each engine gets the same `analytics.events` table with two rows. PostgreSQL,
MySQL and ClickHouse seed themselves from `seed/` through the image's init
directory. For StarRocks, `verify.py` applies `seed/olap.sql` over the MySQL
port once the engine is ready.

## Things this setup taught us

- **StarRocks reports its MySQL compatibility version in `version()`.** The
  platform probes `current_version()` to get the actual StarRocks release.
- **A `--` comment line breaks a StarRocks batch.** Feeding `seed/olap.sql`
  verbatim over the MySQL protocol returns `ERROR 1064 … Unexpected input '<EOF>'`;
  the same statements with the comments stripped apply cleanly. `verify.py`
  strips full-line comments before sending, so the file stays readable.
- **An open port is not a ready engine.** A StarRocks frontend listens on 9030
  while its catalog is still loading, so a socket that accepts does not mean a
  statement will run. The seeder retries until a statement succeeds.

## Cost

StarRocks starts its frontend and backend in one container under the `olap`
profile, with a 4 GB memory limit in Compose. First startup can take a couple
of minutes.

## Flags

```
--engines postgresql,mysql,clickhouse   subset, default all four
--draft                                 probe through /datasources/test, save nothing
--no-seed                               skip the StarRocks DDL
--reset                                 delete the example rows again
--api http://host:8080                  point at another server
--wait 600                              override the per-engine readiness budget
```

Slugs are `example-<engine>`, so `--reset` never touches anything else. Saved
passwords are encrypted with `APP_ENCRYPTION_KEY`, same as any other data
source: the plaintext above exists only in this file and in the containers.
