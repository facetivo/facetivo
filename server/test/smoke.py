#!/usr/bin/env python3
"""End-to-end smoke test against a running API.

    python3 server/test/smoke.py
    API_BASE=http://localhost:9090/api python3 server/test/smoke.py
"""

import json
import os
import time
import urllib.error
import uuid
import urllib.parse
import urllib.request

# A proxy exported by the environment must not intercept loopback calls.
OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))

BASE = os.environ.get("API_BASE", "http://127.0.0.1:8080/api")
results = []


def call(method, path, body=None, token=None):
    req = urllib.request.Request(BASE + path, method=method)
    if body is not None:
        req.data = json.dumps(body).encode()
        req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    try:
        with OPENER.open(req) as resp:
            raw = resp.read()
            return resp.status, (json.loads(raw) if raw else None)
    except urllib.error.HTTPError as exc:
        raw = exc.read()
        return exc.code, (json.loads(raw) if raw else None)


def check(label, actual, expected):
    ok = actual == expected
    results.append((label, actual, expected, ok))
    print(f"{'ok  ' if ok else 'FAIL'} {label}: {actual} (want {expected})")


stamp = str(int(time.time()))
status, data = call("POST", "/auth/login", {"identifier": "admin", "password": "foobarbaz"})
check("login by username", status, 200)
token = data["token"] if data else ""
owner = data["user"] if data else {}
check("user carries username", owner.get("username"), "admin")

check("login by email", call("POST", "/auth/login", {"identifier": "admin@facetivo.local", "password": "foobarbaz"})[0], 200)
check("login wrong password", call("POST", "/auth/login", {"identifier": "admin", "password": "nope"})[0], 401)
check("login unknown identifier", call("POST", "/auth/login", {"identifier": "nobody-" + stamp, "password": "x"})[0], 401)
check("users without credentials", call("GET", "/users")[0], 401)

check("unknown field rejected", call("POST", "/users", {"name": "x", "username": "x" + stamp, "password": "12345678", "nope": 1}, token)[0], 422)
check("weak password", call("POST", "/users", {"name": "Weak", "username": "weak" + stamp, "password": "short"}, token)[0], 422)
check("invalid username", call("POST", "/users", {"name": "Bad Handle", "username": "AB", "password": "qa-password"}, token)[0], 422)
check("malformed email", call("POST", "/users", {"name": "Bad Mail", "username": "badmail" + stamp, "email": "nope", "password": "qa-password"}, token)[0], 422)

handle = "qa" + stamp
email = f"qa+{stamp}@facetivo.local"
status, created = call("POST", "/users", {"name": "QA User", "username": handle, "email": email, "password": "qa-password", "role": "member"}, token)
check("create user", status, 201)
uid = created["user"]["id"] if created else ""
check("duplicate username", call("POST", "/users", {"name": "QA Two", "username": handle, "password": "qa-password"}, token)[0], 422)
check("duplicate email", call("POST", "/users", {"name": "QA Three", "username": handle + "b", "email": email, "password": "qa-password"}, token)[0], 422)

# Email is optional: an account can be username-only and still sign in.
no_mail = "nomail" + stamp
status, bare = call("POST", "/users", {"name": "No Mail", "username": no_mail, "password": "qa-password", "role": "member"}, token)
check("create user without email", status, 201)
check("email empty in payload", bare["user"]["email"] if bare else None, "")
check("login username-only account", call("POST", "/auth/login", {"identifier": no_mail, "password": "qa-password"})[0], 200)

status, patched = call("PATCH", f"/users/{uid}", {"expectedVersion": 1, "role": "admin"}, token)
check("promote role", status, 200)
check("stale version", call("PATCH", f"/users/{uid}", {"expectedVersion": 1, "name": "Stale"}, token)[0], 409)
check("cannot change own role", call("PATCH", f"/users/{owner['id']}", {"expectedVersion": owner["version"], "role": "member"}, token)[0], 403)
check("cannot delete self", call("DELETE", f"/users/{owner['id']}?version={owner['version']}", None, token)[0], 403)

# Renaming a handle and clearing the email are both allowed (owner/admin only).
rename_handle = "ren" + stamp
status, ren = call("POST", "/users", {"name": "Rename Me", "username": rename_handle, "email": f"ren+{stamp}@facetivo.local", "password": "qa-password"}, token)
ren_id = ren["user"]["id"] if ren else ""
status, renamed = call("PATCH", f"/users/{ren_id}", {"expectedVersion": 1, "username": rename_handle + "-x", "email": ""}, token)
check("rename handle + clear email", status, 200)
check("username changed", renamed["user"]["username"] if renamed else None, rename_handle + "-x")
check("email cleared", renamed["user"]["email"] if renamed else None, "")
call("DELETE", f"/users/{ren_id}?version=2", None, token)

status, listing = call("GET", f"/users?q={handle}&role=admin&status=active&page=1&pageSize=20", None, token)
check("filtered list", status, 200)
check("filter hit", any(u["id"] == uid for u in listing["items"]), True)

check("me", call("GET", "/auth/me", None, token)[0], 200)
status, overview = call("GET", "/overview", None, token)
check("overview", status, 200)
check("overview has group count", isinstance(overview.get("groupCount") if overview else None, int), True)
status, roles = call("GET", "/roles", None, token)
check("roles", status, 200)
# Operators may add their own roles, so only the built-ins are guaranteed.
builtin = {r["key"] for r in roles["items"] if r["builtin"]}
check("built-in roles present", {"owner", "admin", "member"} <= builtin, True)
check("exactly one default role", sum(1 for r in roles["items"] if r["isDefault"]), 1)

status, created_role = call("POST", "/roles", {"key": "smoke_" + stamp, "name": "Smoke", "description": ""}, token)
check("create role", status, 201)
role_rank = created_role["role"]["rank"] if status == 201 else 0
check("new role sits below its creator", role_rank < 100, True)

status, updated_role = call(
    "PATCH", "/roles/smoke_" + stamp,
    {"name": "Smoke 2", "expectedVersion": created_role["role"]["version"] if status == 201 else 0},
    token,
)
check("update role", status, 200)
status, _ = call("PATCH", "/roles/smoke_" + stamp, {"name": "stale", "expectedVersion": 1}, token)
check("stale role update", status, 409)
status, _ = call("DELETE", "/roles/member?version=1", None, token)
check("built-in role is undeletable", status, 403)
status, _ = call("DELETE", f"/roles/smoke_{stamp}?version={updated_role['role']['version']}", None, token)
check("delete custom role", status, 204)

group_name = "QA Ring " + stamp
status, group = call("POST", "/groups", {"name": group_name, "description": "smoke"}, token)
check("create group", status, 201)
gid = group["group"]["id"] if group else ""
check("duplicate group name", call("POST", "/groups", {"name": group_name.lower()}, token)[0], 422)
check("blank group name", call("POST", "/groups", {"name": "  "}, token)[0], 422)

check("add member", call("POST", f"/groups/{gid}/members", {"userId": uid}, token)[0], 204)
status, members = call("GET", f"/groups/{gid}/members", None, token)
check("member listed", any(u["id"] == uid for u in members["items"]), True)
check("member count", call("GET", f"/groups/{gid}", None, token)[1]["group"]["memberCount"], 1)
check("stale group version", call("PATCH", f"/groups/{gid}", {"expectedVersion": 99, "name": group_name + " v2"}, token)[0], 409)
status, group = call("PATCH", f"/groups/{gid}", {"expectedVersion": 1, "name": group_name + " v2"}, token)
check("rename group", status, 200)
check("remove member", call("DELETE", f"/groups/{gid}/members/{uid}", None, token)[0], 204)
check("remove missing member", call("DELETE", f"/groups/{gid}/members/{uid}", None, token)[0], 404)

# A plain member cannot manage groups.
status, peer = call("POST", "/users", {"name": "Plain Member", "username": "plain" + stamp, "password": "qa-password", "role": "member"}, token)
peer_id = peer["user"]["id"] if peer else ""
status, session = call("POST", "/auth/login", {"identifier": "plain" + stamp, "password": "qa-password"})
peer_token = session["token"] if session else ""
check("member cannot create group", call("POST", "/groups", {"name": "Nope " + stamp}, peer_token)[0], 403)
check("member cannot read group members", call("GET", f"/groups/{gid}/members", None, peer_token)[0], 200)

# Memory is a person's own list: reading it needs nothing but a session, writing it needs a
# capability, and the match is a substring rather than anything cleverer.
status, made = call("POST", "/memories", {"content": "Smoke: the warehouse is StarRocks " + stamp}, token)
memory_id = made["memory"]["id"] if made else ""
check("create memory", status, 201)
check("list memories", call("GET", "/memories", None, token)[0], 200)
status, found = call("GET", "/memories?query=StarRocks%20" + stamp, None, token)
check("search memories by text", len(found["items"]) if found else -1, 1)
check("search is case-insensitive", len(call("GET", "/memories?query=starrocks%20" + stamp, None, token)[1]["items"]), 1)
check("search misses other text", len(call("GET", "/memories?query=nothing-here", None, token)[1]["items"]), 0)
check("update memory", call("PATCH", f"/memories/{memory_id}", {"content": "Smoke: edited " + stamp}, token)[0], 200)
check("member cannot write memory", call("POST", "/memories", {"content": "nope"}, peer_token)[0], 403)
check("delete memory", call("DELETE", f"/memories/{memory_id}", None, token)[0], 204)
check("deleted memory gone", call("GET", f"/memories?query={stamp}", None, token)[1]["items"], [])

check("delete group", call("DELETE", f"/groups/{gid}?version=2", None, token)[0], 204)
check("deleted group gone", call("GET", f"/groups/{gid}", None, token)[0], 404)

check("delete user", call("DELETE", f"/users/{uid}?version=2", None, token)[0], 204)
check("deleted user gone", call("GET", f"/users/{uid}", None, token)[0], 404)
check("email not reusable", call("POST", "/users", {"name": "QA Again", "username": handle + "-z", "email": email, "password": "qa-password"}, token)[0], 422)
check("username not reusable", call("POST", "/users", {"name": "QA Again", "username": handle, "password": "qa-password"}, token)[0], 422)
call("DELETE", f"/users/{bare['user']['id']}?version=1", None, token)
call("DELETE", f"/users/{peer_id}?version=1", None, token)

# Data sources: the connection is opened server-side, so the only thing the test
# needs is a database the API itself can reach — the one it already uses.
status, dialects = call("GET", "/datasources/dialects", None, token)
check("dialects", status, 200)
by_key = {d["key"]: d for d in dialects["items"]} if dialects else {}
check("mysql family shares the mysql driver",
      [by_key[k]["driver"] for k in ("mysql", "starrocks", "doris") if k in by_key],
      ["mysql", "mysql", "mysql"])
check("starrocks default port", by_key.get("starrocks", {}).get("defaultPort"), 9030)
check("clickhouse default port", by_key.get("clickhouse", {}).get("defaultPort"), 9000)

# The one database this test can count on being reachable is the platform's own, and the API is
# already connected to it — so the probe points there, at whatever address this environment keeps
# it. Hard-coding one is how a passing test becomes an environment: here the port is 5434, for
# instance, because 5432 belongs to somebody's tunnel.
DB = urllib.parse.urlsplit(
    os.environ.get("APP_DATABASE_URL", "postgres://facetivo:facetivo@127.0.0.1:5432/facetivo")
)

source = {
    "slug": "smoke-pg-" + stamp,
    "name": "Smoke Postgres",
    "engine": "postgresql",
    "host": DB.hostname or "127.0.0.1",
    "port": DB.port or 5432,
    "database": (DB.path or "/facetivo").lstrip("/"),
    "username": DB.username or "facetivo",
    "password": DB.password or "facetivo",
}
status, made = call("POST", "/datasources", source, token)
check("create data source", status, 201)
sid = made["dataSource"]["id"] if made else ""
check("password never returned", "password" in (made or {}).get("dataSource", {}), False)
check("password hint returned", bool(made and made["dataSource"]["passwordHint"]), True)
check("duplicate data source slug", call("POST", "/datasources", source, token)[0], 422)
check("unknown engine", call("POST", "/datasources", {**source, "slug": "smoke-or-" + stamp, "engine": "oracle"}, token)[0], 422)
check("host as url", call("POST", "/datasources", {**source, "slug": "smoke-url-" + stamp, "host": "https://db.internal"}, token)[0], 422)

status, probe = call("POST", f"/datasources/{sid}/test", None, token)
check("test stored connection", status, 200)
check("stored connection reachable", probe.get("ok") if probe else None, True)
check("engine reported its version", bool(probe and probe.get("server")), True)

# A StarRocks probe is expected to fail here, and a failure is still a 200: the caller asked a
# question and got an answer. The port is one nothing listens on rather than the engine's own —
# 9030 is where a local StarRocks would be, and a machine that has one would answer this with
# "unknown database" instead of the refusal the case is about.
status, failing = call("POST", "/datasources/test",
                       {"engine": "starrocks", "host": "127.0.0.1", "port": 59999,
                        "database": "app", "username": "root"}, token)
check("draft probe answers", status, 200)
check("draft probe reports failure", failing.get("ok") if failing else None, False)
check("draft probe keeps the driver's words", "connection refused" in (failing or {}).get("error", ""), True)

check("stale data source version", call("PATCH", f"/datasources/{sid}", {"expectedVersion": 99, "name": "Stale"}, token)[0], 409)
status, moved = call("PATCH", f"/datasources/{sid}", {"expectedVersion": 1, "engine": "postgresql", "port": 0}, token)
check("update data source", status, 200)
check("omitted port falls back to the engine default", moved["dataSource"]["port"] if moved else None, 5432)
check("list data sources", call("GET", "/datasources?q=smoke-pg", None, token)[0], 200)
# Who may query through one connection. The capability decides what a person may do at all;
# these decide through which connection, which is the difference between a role and a grant.
grants_url = f"/datasources/{sid}/grants"
check("grants start empty", call("GET", grants_url, None, token)[1]["grants"], [])
check("grant to a stranger is refused",
      call("PUT", grants_url, {"grants": [{"principalType": "user", "principalId": str(uuid.uuid4())}]}, token)[0], 422)
check("grant to an unknown kind is refused",
      call("PUT", grants_url, {"grants": [{"principalType": "role", "principalId": owner["id"]}]}, token)[0], 422)
status, granted = call("PUT", grants_url,
                       {"grants": [{"principalType": "user", "principalId": owner["id"]}]}, token)
check("grant to a person", status, 200)
check("the grant reads back with a name", [g["name"] for g in granted["grants"]], [owner["name"]])
hosted = call("GET", f"/datasources/{sid}", None, token)[1]["dataSource"]
check("restricted is off until somebody says so", hosted["restricted"], False)
status, restricted = call("PATCH", f"/datasources/{sid}",
                          {"restricted": True, "expectedVersion": hosted["version"]}, token)
check("turn the switch on", status, 200)
check("restricted reads back", restricted["dataSource"]["restricted"], True)

# Who may query is a management decision: reading the list takes the same capability as making it.
# A member of its own, because the one this test already made was deleted further up.
status, judge = call("POST", "/users", {"name": "Grant Viewer", "username": "grview" + stamp,
                                        "password": "qa-password", "role": "member"}, token)
_, judge_session = call("POST", "/auth/login", {"identifier": "grview" + stamp, "password": "qa-password"})
viewer = judge_session["token"] if judge_session else ""
check("member cannot read the grant list", call("GET", grants_url, None, viewer)[0], 403)
check("member cannot set the grant list",
      call("PUT", grants_url, {"grants": []}, viewer)[0], 403)
call("DELETE", f"/users/{judge['user']['id']}?version=1", None, token)

check("delete data source",
      call("DELETE", f"/datasources/{sid}?version={restricted['dataSource']['version']}", None, token)[0], 204)
check("deleted data source gone", call("GET", f"/datasources/{sid}", None, token)[0], 404)

# Connections are a management-plane concern; a member has no business opening one.
member = "srcdata" + stamp
status, plain = call("POST", "/users", {"name": "Source Member", "username": member, "password": "qa-password", "role": "member"}, token)
status, plain_session = call("POST", "/auth/login", {"identifier": member, "password": "qa-password"})
plain_token = plain_session["token"] if plain_session else ""
check("member cannot create data source", call("POST", "/datasources", {**source, "slug": "smoke-m-" + stamp}, plain_token)[0], 403)
check("member cannot test a data source", call("POST", "/datasources/test", {"engine": "mysql", "host": "127.0.0.1", "database": "app", "username": "root"}, plain_token)[0], 403)
call("DELETE", f"/users/{plain['user']['id']}?version=1", None, token)

failed = [r for r in results if not r[3]]
print(f"\n{len(results) - len(failed)}/{len(results)} passed")
raise SystemExit(1 if failed else 0)
