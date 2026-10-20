#!/usr/bin/env python3
"""Register every engine in compose.yaml with the platform and probe it.

This is the acceptance test for the data source layer: five rows, five dialects,
three drivers. It talks to the admin API only — the same calls the console
makes — so a green run here means the console works too.

    docker compose --profile olap up -d --wait   # or let this script wait
    python3 verify.py                           # save every data source and probe
    python3 verify.py --draft --engines mysql    # probe without saving anything
    python3 verify.py --reset                   # delete the example rows again

Nothing here reaches into the database directly: the password is handed to the
server once and the server opens the connection. If the platform cannot connect,
this script cannot either — which is the whole point.
"""

from __future__ import annotations

import argparse
import json
import os
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request
from dataclasses import dataclass, field
from pathlib import Path

HERE = Path(__file__).resolve().parent
# Matches `name:` in compose.yaml, so the seeder can find the network the
# engines are attached to even when nothing is running on the host.
COMPOSE_PROJECT = "facetivo-datasources"


@dataclass(frozen=True)
class Engine:
    """One row of the matrix: what the console picks, where the container is."""

    key: str
    slug: str
    container: str
    port_var: str
    port: int
    database: str
    username: str
    password: str
    # Engines the image cannot seed through an init directory get their DDL
    # applied over the MySQL port once they answer.
    seed_via_protocol: bool = False
    # Wall-clock patience: a frontend plus a backend starting in one container.
    startup_budget: int = 60
    tags: tuple[str, ...] = field(default_factory=tuple)


ENGINES: list[Engine] = [
    Engine("postgresql", "example-postgresql", "postgres", "POSTGRES_HOST_PORT",
           55432, "analytics", "facetivo", "facetivo", startup_budget=60),
    Engine("mysql", "example-mysql", "mysql", "MYSQL_HOST_PORT",
           53306, "analytics", "root", "facetivo", startup_budget=120),
    Engine("clickhouse", "example-clickhouse", "clickhouse", "CLICKHOUSE_NATIVE_HOST_PORT",
           59000, "analytics", "default", "facetivo", startup_budget=60),
    Engine("starrocks", "example-starrocks", "starrocks", "STARROCKS_HOST_PORT",
           59030, "analytics", "root", "", startup_budget=300,
           seed_via_protocol=True, tags=("olap",)),
    Engine("doris", "example-doris", "doris", "DORIS_HOST_PORT",
           59031, "analytics", "root", "", startup_budget=300,
           seed_via_protocol=True, tags=("olap",)),
]

BY_KEY = {e.key: e for e in ENGINES}


class API:
    def __init__(self, base: str, identifier: str, password: str) -> None:
        self.base = base.rstrip("/")
        self.token = self._call("POST", "/api/auth/login",
                                {"identifier": identifier, "password": password})["token"]

    def _call(self, method: str, path: str, body: dict | None = None,
              query: str = "") -> dict:
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request(self.base + path + query, data=data, method=method)
        req.add_header("Content-Type", "application/json")
        if getattr(self, "token", None):
            req.add_header("Authorization", "Bearer " + self.token)
        try:
            with urllib.request.urlopen(req, timeout=60) as resp:
                raw = resp.read()
                return json.loads(raw) if raw else {}
        except urllib.error.HTTPError as err:
            raw = err.read().decode(errors="replace")
            try:
                payload = json.loads(raw)
            except json.JSONDecodeError:
                payload = {"error": raw.strip() or err.reason}
            raise RuntimeError(f"{method} {path} → {err.code} {json.dumps(payload)}") from None

    def dialects(self) -> dict[str, dict]:
        return {d["key"]: d for d in self._call("GET", "/api/datasources/dialects")["items"]}

    def find(self, slug: str) -> dict | None:
        for item in self._call("GET", "/api/datasources", query="?limit=200")["items"]:
            if item["slug"] == slug:
                return item
        return None

    def create(self, payload: dict) -> dict:
        return self._call("POST", "/api/datasources", payload)

    def remove(self, item: dict) -> None:
        self._call("DELETE", f"/api/datasources/{item['id']}", query=f"?version={item['version']}")

    def test_saved(self, item: dict) -> dict:
        return self._call("POST", f"/api/datasources/{item['id']}/test")

    def test_draft(self, payload: dict) -> dict:
        return self._call("POST", "/api/datasources/test", payload)


def port_of(engine: Engine) -> int:
    return int(os.environ.get(engine.port_var, engine.port))


def wait_for_port(host: str, port: int, budget: int) -> tuple[bool, float]:
    """A published port that accepts a socket is the earliest honest signal.

    Health checks inside the container answer sooner than the published port
    does, so waiting on the socket we are about to dial avoids probing a
    connection that is not reachable yet.
    """
    started = time.monotonic()
    deadline = started + budget
    while time.monotonic() < deadline:
        try:
            with socket.create_connection((host, port), timeout=1):
                return True, time.monotonic() - started
        except OSError:
            time.sleep(1.5)
    return False, time.monotonic() - started


def seed_olap(engine: Engine, quiet: bool, budget: int = 180) -> str:
    """Create the sample schema on StarRocks/Doris over their MySQL port.

    The SQL goes through a stock MySQL client container on the compose network
    rather than the engine's own image: neither image is guaranteed to ship a
    client on PATH, and pulling one more small image is cheaper than guessing.

    Retried on purpose. A frontend starts listening on 9030 long before it can
    answer a statement — the socket is open while the catalog is still loading —
    so "the port is up" is not "the engine is ready".
    """
    # Comment lines are stripped before the batch is sent: a StarRocks
    # frontend answers a `--` line fed to it over the MySQL protocol with a
    # parser error, so the file is documentation for humans and the payload is
    # statements only.
    sql = "\n".join(
        line for line in (HERE / "seed" / "olap.sql").read_text().splitlines()
        if not line.lstrip().startswith("--")
    )
    cmd = [
        "docker", "run", "--rm", "-i",
        "--network", f"{COMPOSE_PROJECT}_default",
        "mysql:8.4",
        "mysql", "--protocol=tcp", "-h", engine.container, "-P", "9030",
        "-u", engine.username, "--default-character-set=utf8mb4",
    ]
    if engine.password:
        cmd.append(f"-p{engine.password}")

    deadline = time.monotonic() + budget
    attempt, last = 0, ""
    while time.monotonic() < deadline:
        attempt += 1
        done = subprocess.run(cmd, input=sql.encode(), capture_output=True)
        if done.returncode == 0:
            if not quiet:
                print(f"  seeded {engine.container} (attempt {attempt})", flush=True)
            return "seeded"
        last = (done.stderr.decode(errors="replace").strip() or "mysql client failed")[:200]
        time.sleep(3)
    raise RuntimeError(last)


def upsert(api: API, engine: Engine, host: str, port: int) -> dict:
    existing = api.find(engine.slug)
    if existing:
        api.remove(existing)
    created = api.create({
        "slug": engine.slug,
        "name": f"Example {engine.key}",
        "engine": engine.key,
        "host": host,
        "port": port,
        "database": engine.database,
        "username": engine.username,
        "password": engine.password,
    })
    return created["dataSource"]


def draft_payload(engine: Engine, host: str, port: int) -> dict:
    return {
        "engine": engine.key,
        "host": host,
        "port": port,
        "database": engine.database,
        "username": engine.username,
        "password": engine.password,
    }


def render(rows: list[tuple], headers: list[str]) -> str:
    widths = [max(len(str(r[i])) for r in [headers, *rows]) for i in range(len(headers))]
    line = "  ".join(str(h).ljust(w) for h, w in zip(headers, widths))
    sep = "  ".join("-" * w for w in widths)
    body = "\n".join("  ".join(str(c).ljust(w) for c, w in zip(r, widths)) for r in rows)
    return "\n".join([line, sep, body])


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--api", default=os.environ.get("FACETIVO_API", "http://localhost:8080"))
    parser.add_argument("--identifier", default=os.environ.get("FACETIVO_USER", "admin"))
    parser.add_argument("--password", default=os.environ.get("FACETIVO_PASSWORD", "facetivo-admin"))
    parser.add_argument("--host", default="127.0.0.1", help="where the containers are published")
    parser.add_argument("--engines", default=",".join(e.key for e in ENGINES),
                        help="comma separated subset, default all five")
    parser.add_argument("--draft", action="store_true",
                        help="probe through /datasources/test, saving nothing")
    parser.add_argument("--reset", action="store_true", help="delete the example rows and exit")
    parser.add_argument("--no-seed", action="store_true", help="skip the StarRocks/Doris DDL")
    parser.add_argument("--wait", type=int, default=None,
                        help="seconds to wait per engine (default: its own budget)")
    args = parser.parse_args()

    chosen = [s.strip() for s in args.engines.split(",") if s.strip()]
    unknown = [k for k in chosen if k not in BY_KEY]
    if unknown:
        print(f"unknown engine(s): {', '.join(unknown)}", file=sys.stderr)
        return 2

    api = API(args.api, args.identifier, args.password)

    if args.reset:
        removed = 0
        for key in chosen:
            item = api.find(BY_KEY[key].slug)
            if item:
                api.remove(item)
                removed += 1
        print(f"removed {removed} example data source(s)")
        return 0

    dialects = api.dialects()
    rows: list[tuple] = []
    failures = 0

    for key in chosen:
        engine = BY_KEY[key]
        port = port_of(engine)
        budget = args.wait if args.wait is not None else engine.startup_budget

        reachable, waited = wait_for_port(args.host, port, budget)
        if not reachable:
            failures += 1
            rows.append((engine.key, dialects[key]["driver"], f"{args.host}:{port}",
                         "no", "-", f"{waited:.0f}s", f"port closed after {budget}s"))
            continue

        note = ""
        if engine.seed_via_protocol and not args.no_seed and not args.draft:
            try:
                note = seed_olap(engine, quiet=False)
            except RuntimeError as err:
                note = f"seed failed: {err}"[:60]
                print(f"  warning: could not seed {engine.container}: {err}", file=sys.stderr)

        try:
            if args.draft:
                probe = api.test_draft(draft_payload(engine, args.host, port))
            else:
                item = upsert(api, engine, args.host, port)
                probe = api.test_saved(item)
        except RuntimeError as err:
            failures += 1
            rows.append((engine.key, dialects[key]["driver"], f"{args.host}:{port}",
                         "error", "-", "-", str(err)[:80]))
            continue

        if not probe.get("ok"):
            failures += 1
        rows.append((
            engine.key,
            dialects[key]["driver"],
            f"{args.host}:{port}",
            "ok" if probe.get("ok") else "fail",
            (probe.get("server") or "-")[:48],
            f"{probe.get('latencyMs', 0)}ms",
            probe.get("error", "")[:80] or note,
        ))

    print()
    print(render(rows, ["engine", "driver", "endpoint", "probe", "server", "latency", "note"]))
    print()
    if failures:
        print(f"{failures} of {len(chosen)} engine(s) did not answer.")
        return 1
    mode = "probed as drafts" if args.draft else "saved and probed"
    print(f"all {len(chosen)} engine(s) {mode}.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
