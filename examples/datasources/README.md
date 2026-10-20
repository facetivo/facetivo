# Example data sources

Five engines behind one compose file, so the data source layer can be exercised
against real servers instead of mocks: PostgreSQL, MySQL, ClickHouse, and the two
MySQL-protocol engines that are *not* MySQL — StarRocks and Doris.

The point is the matrix. Three drivers cover five dialects, and the two OLAP
engines are the ones that prove the distinction matters: they answer on the
MySQL port, speak the MySQL protocol, and lie about their version when asked the
MySQL way.

## Run it

```bash
# 1. the engines
docker compose up -d                    # postgres, mysql, clickhouse
docker compose --profile olap up -d     # ... plus starrocks and doris

# 2. the platform (in another terminal)
cd ../../server && go run ./cmd/api     # :8080
cd ../../apps/admin && npm run dev      # :5173

# 3. register all five and probe them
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
doris       mysql       127.0.0.1:59031  ok     doris version doris-4.1.3-rc02-7126cf65d96        11ms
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
| `doris` | `apache/doris:all-in-one-4.1.3` | `59031 → 9030`, `58031 → 8030`, `58041 → 8040` | `analytics` | `root` / *(empty)* |

Every port can be moved with an environment variable (`POSTGRES_HOST_PORT`,
`MYSQL_HOST_PORT`, `CLICKHOUSE_NATIVE_HOST_PORT`, `STARROCKS_HOST_PORT`,
`DORIS_HOST_PORT`, …); `verify.py` reads the same variables, so both sides move
together.

Each engine gets the same `analytics.events` table with two rows. PostgreSQL,
MySQL and ClickHouse seed themselves from `seed/` through the image's init
directory. StarRocks and Doris have no such hook, so `verify.py` applies
`seed/olap.sql` over their MySQL port once they answer.

## Things this setup taught us

- **`version()` lies on both OLAP engines.** StarRocks answers `8.0.33`, Doris
  `5.7.99` — the client versions they emulate. The real ones are
  `current_version()` on StarRocks and `@@version_comment` on Doris, and that is
  what the registry now asks for. Without it the probe would report a StarRocks
  frontend as MySQL 8.0.33, which is precisely the confusion the `engine` column
  exists to prevent.
- **A `--` comment line breaks a StarRocks batch.** Feeding `seed/olap.sql`
  verbatim over the MySQL protocol returns `ERROR 1064 … Unexpected input '<EOF>'`;
  the same statements with the comments stripped apply cleanly. `verify.py`
  strips full-line comments before sending, so the file stays readable.
- **An open port is not a ready engine.** A StarRocks frontend listens on 9030
  while its catalog is still loading, so a socket that accepts does not mean a
  statement will run. The seeder retries until a statement succeeds.
- **`vm.max_map_count` is a host concern, not a container one.** Setting it via
  compose `sysctls` fails on kernels where it is not namespaced ("is not in a
  separate kernel namespace"). Doris runs fine on the VM default (1048576); if a
  backend refuses to start, raise it in the VM instead:
  `colima ssh -- sudo sysctl -w vm.max_map_count=2000000`.

## Cost

Both OLAP engines start a frontend and a backend in one container:

- `starrocks` sits at ~0.9 GB once quiet, `doris` ~2 GB — each is capped at 4 GB
  in the file.
- Both are behind the `olap` profile, because they are the reason a laptop
  complains. Three core engines together stay under 1 GB.
- First boot of StarRocks takes a couple of minutes; Doris starts answering in
  well under one.

## Flags

```
--engines postgresql,mysql,clickhouse   subset, default all five
--draft                                 probe through /datasources/test, save nothing
--no-seed                               skip the StarRocks/Doris DDL
--reset                                 delete the example rows again
--api http://host:8080                  point at another server
--wait 600                              override the per-engine readiness budget
```

Slugs are `example-<engine>`, so `--reset` never touches anything else. Saved
passwords are encrypted with `APP_ENCRYPTION_KEY`, same as any other data
source: the plaintext above exists only in this file and in the containers.
