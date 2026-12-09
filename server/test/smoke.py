#!/usr/bin/env python3
"""End-to-end smoke test against a running API.

    python3 server/test/smoke.py
    APP_AUTH_MODE=external API_BASE=http://localhost:9090/api python3 server/test/smoke.py

It runs against either door, and the mode decides how it becomes somebody: a
standalone deployment is signed into with APP_BOOTSTRAP_USERNAME and
APP_BOOTSTRAP_PASSWORD, an external one is given a token minted with the same
APP_EXTERNAL_HMAC_SECRET the process checks. Pass APP_AUTH_MODE when the values
in the environment do not already say which one it is.
"""

import base64
from datetime import datetime
import hashlib
import hmac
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

MODE = os.environ.get("APP_AUTH_MODE", "standalone")
COOKIE = os.environ.get("APP_SESSION_COOKIE", "facetivo_session")
ADMIN_USER = os.environ.get("APP_BOOTSTRAP_USERNAME", "admin")
ADMIN_PASSWORD = os.environ.get("APP_BOOTSTRAP_PASSWORD", "facetivo-admin")
ROTATED = "smoke-rotated-password"
# What every account this script creates signs in with, in standalone mode.
PASSWORD = "smoke-password-1"

ISSUER = os.environ.get("APP_EXTERNAL_ISSUER", "https://sso.test")
AUDIENCE = os.environ.get("APP_EXTERNAL_AUDIENCE", "facetivo")
SECRET = os.environ.get("APP_EXTERNAL_HMAC_SECRET", "")
OWNER_SUBJECT = os.environ.get("APP_BOOTSTRAP_SUBJECT", "smoke-owner")


def mint(subject, secret=None, **claims):
    """Headers carrying a token the API will accept, signed the way the issuer does.

    `secret` overrides the key, which is how an "almost right" token is built: the
    same shape, signed by somebody who is not this deployment.
    """
    key = secret or SECRET
    if not key:
        raise SystemExit("APP_EXTERNAL_HMAC_SECRET is needed to mint a token")
    header = {"alg": "HS256", "typ": "JWT"}
    payload = {"iss": ISSUER, "sub": subject, "aud": AUDIENCE, "exp": int(time.time()) + 3600}
    payload.update(claims)

    def segment(value):
        raw = json.dumps(value, separators=(",", ":")).encode()
        return base64.urlsafe_b64encode(raw).rstrip(b"=")

    signing = segment(header) + b"." + segment(payload)
    signature = base64.urlsafe_b64encode(
        hmac.new(key.encode(), signing, hashlib.sha256).digest()
    ).rstrip(b"=")
    return {"Authorization": "Bearer " + (signing + b"." + signature).decode()}


def sign_in(identifier, password):
    """The standalone door. It answers with a cookie, and that cookie is the session."""
    req = urllib.request.Request(
        BASE + "/auth/login",
        method="POST",
        data=json.dumps({"identifier": identifier, "password": password}).encode(),
    )
    req.add_header("Content-Type", "application/json")
    try:
        with OPENER.open(req) as resp:
            status, cookies, raw = resp.status, resp.headers.get_all("Set-Cookie") or [], resp.read()
    except urllib.error.HTTPError as exc:
        raw = exc.read()
        return exc.code, {}, (json.loads(raw) if raw.strip() else None)
    for value in cookies:
        pair = value.split(";", 1)[0]
        if pair.startswith(COOKIE + "="):
            return status, {"Cookie": pair}, (json.loads(raw) if raw.strip() else None)
    return status, {}, (json.loads(raw) if raw.strip() else None)


def auth_as(username, subj="", **claims):
    """Headers that make the request as somebody else, whichever door this is."""
    if MODE == "external":
        return mint(subj or username, **claims)
    _, headers, _ = sign_in(username, PASSWORD)
    return headers


def way_in(subj):
    """The field a new account needs here: a first password, or a directory subject."""
    return {"password": PASSWORD} if MODE != "external" else {"subject": subj}


def settle(username, password=PASSWORD):
    """Takes an account past the first-password bar.

    A password an administrator typed opens the account and nothing else, so this
    replaces it before the account is used for anything. The session it already
    holds keeps working afterwards: what cleared was the mark on the account, not
    the cookie.
    """
    headers = sign_in(username, password)[1]
    status, _ = call(
        "PATCH", "/auth/me/password",
        {"currentPassword": password, "newPassword": password + "-own"}, headers,
    )
    check(f"{username} replaces the password it was handed", status, 204)
    return headers


def enter(username, subj="", password=PASSWORD):
    """Headers for an account that has to be usable, not merely reachable."""
    if MODE == "external":
        return auth_as(username, subj)
    return settle(username, password)


def call(method, path, body=None, token=None, *, form=False, base=BASE):
    req = urllib.request.Request(base + path, method=method)
    if body is not None:
        req.data = (urllib.parse.urlencode(body) if form else json.dumps(body)).encode()
        req.add_header("Content-Type", "application/x-www-form-urlencoded" if form else "application/json")
    for key, value in (token or {}).items():
        req.add_header(key, value)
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


def subject(tag):
    return f"smoke-{stamp}-{tag}"


if MODE == "external":
    token = mint(OWNER_SUBJECT, email="admin@facetivo.local", name="Platform Owner")
else:
    status, token, _ = sign_in(ADMIN_USER, ADMIN_PASSWORD)
    check("sign in with the seeded password", status, 200)
    check("the sign-in answers with a session cookie", bool(token), True)

status, data = call("GET", "/auth/me", None, token)
check("the caller names an account", status, 200)
owner = data["user"] if data else {}
check("user carries username", owner.get("username"), OWNER_SUBJECT if MODE == "external" else "admin")
check("the account shows its identity", owner.get("subject"), OWNER_SUBJECT if MODE == "external" else "")
check("the account says how it signs in", owner.get("hasPassword"), MODE != "external")

if MODE == "external":
    # No login route: a token comes from the issuer, and holding one already is the
    # sign-in. No logout route either: a process that never set a session has none.
    check("no login route exists", call("POST", "/auth/login", {"identifier": "admin", "password": "x"})[0], 404)
    check("no logout route exists", call("POST", "/auth/logout")[0], 404)
    check("no password route exists", call("PATCH", "/auth/me/password", {"currentPassword": "x", "newPassword": "yyyyyyyy"})[0], 404)
    check("a tampered token is refused",
          call("GET", "/auth/me", None, {"Authorization": "Bearer " + token["Authorization"][7:-3] + "abc"})[0], 401)
    check("a token from another issuer is refused",
          call("GET", "/auth/me", None, mint(OWNER_SUBJECT, iss="https://elsewhere.example.com"))[0], 401)
else:
    # The two failures a password form can produce are one answer, on purpose.
    check("a wrong password is refused", sign_in(ADMIN_USER, "not-the-password")[0], 401)
    check("an unknown account is refused", sign_in("nobody-" + stamp, PASSWORD)[0], 401)
    check("a token this process did not sign is refused",
          call("GET", "/auth/me", None, mint(OWNER_SUBJECT, secret="not-this-processs-key"))[0], 401)
    check("a tampered session is refused",
          call("GET", "/auth/me", None, {"Cookie": token["Cookie"][:-4] + "zzzz"})[0], 401)
    check("users without a session", call("GET", "/users")[0], 401)

    check("change own password",
          call("PATCH", "/auth/me/password", {"currentPassword": ADMIN_PASSWORD, "newPassword": ROTATED}, token)[0], 204)
    check("the old password stops working", sign_in(ADMIN_USER, ADMIN_PASSWORD)[0], 401)
    check("the new password works", sign_in(ADMIN_USER, ROTATED)[0], 200)
    check("a wrong current password is refused",
          call("PATCH", "/auth/me/password", {"currentPassword": "nope", "newPassword": ROTATED}, token)[0], 422)
    # Put it back, so the rest of this run (and a rerun) keeps its credentials.
    check("change it back",
          call("PATCH", "/auth/me/password", {"currentPassword": ROTATED, "newPassword": ADMIN_PASSWORD}, token)[0], 204)

if MODE == "external":
    # First sight of a verified subject is the row. A second visit must reuse it
    # rather than create a neighbour: the identity is the pair, not the token.
    first_sight = subject("newcomer")
    status, made_self = call("GET", "/auth/me", None, mint(first_sight, email=f"{first_sight}@corp.test", name="New Comer"))
    check("first sight creates an account", status, 200)
    status, again = call("GET", "/auth/me", None, mint(first_sight))
    check("the new account signs in again", status, 200)
    check("the second visit reuses the row",
          again["user"]["id"] if again else "", made_self["user"]["id"] if made_self else "-")
    newcomer_id = made_self["user"]["id"] if made_self else ""
    call("DELETE", f"/users/{newcomer_id}?version=1", None, token)

check("unknown field rejected", call("POST", "/users", {"name": "x", "username": "x" + stamp, "nope": 1}, token)[0], 422)
check("an account needs a way in", call("POST", "/users", {"name": "Weak", "username": "weak" + stamp}, token)[0], 422)
check("a handle the schema would refuse is ignored by the directory door",
      call("POST", "/users", {"name": "Bad Handle", "username": "AB", **way_in(subject("bad"))}, token)[0],
      201 if MODE == "external" else 422)
check("malformed email", call("POST", "/users", {"name": "Bad Mail", "username": "badmail" + stamp, "email": "nope", **way_in(subject("badmail"))}, token)[0], 422)

handle = "qa" + stamp
email = f"qa+{stamp}@facetivo.local"
status, created = call("POST", "/users", {"name": "QA User", "username": handle, "email": email, **way_in(subject("qa")), "role": "member"}, token)
check("create user", status, 201)
uid = created["user"]["id"] if created else ""
check("the subject is the handle, so a second one is a second account",
      call("POST", "/users", {"name": "QA Two", "username": handle, **way_in(subject("qa2"))}, token)[0],
      201 if MODE == "external" else 422)
check("duplicate email", call("POST", "/users", {"name": "QA Three", "username": handle + "b", "email": email, **way_in(subject("qa3"))}, token)[0], 422)
if MODE == "external":
    check("duplicate identity",
          call("POST", "/users", {"name": "QA Four", "username": handle + "c", **way_in(subject("qa"))}, token)[0], 422)

# Email is optional: the account is opened by its password or by its subject.
no_mail = "nomail" + stamp
status, bare = call("POST", "/users", {"name": "No Mail", "username": no_mail, **way_in(subject("nomail")), "role": "member"}, token)
check("create user without email", status, 201)
check("email empty in payload", bare["user"]["email"] if bare else None, "")
handed_over = auth_as(no_mail, subject("nomail"))
check("a created account signs in", call("GET", "/auth/me", None, handed_over)[0], 200)
if MODE != "external":
    # The password an administrator typed opens the account and then only the page
    # that replaces it. The API says so, so a client that ignores the console is
    # stopped at the same door rather than politely asked.
    check("the account says its password is somebody else's",
          bare["user"]["mustChangePassword"] if bare else None, True)
    status, refused = call("GET", "/memories", None, handed_over)
    check("a typed password reaches nothing else", status, 403)
    check("the refusal names itself",
          refused["error"]["code"] if refused else None, "password_change_required")

status, patched = call("PATCH", f"/users/{uid}", {"expectedVersion": 1, "role": "admin"}, token)
check("promote role", status, 200)
check("stale version", call("PATCH", f"/users/{uid}", {"expectedVersion": 1, "name": "Stale"}, token)[0], 409)
check("cannot change own role", call("PATCH", f"/users/{owner['id']}", {"expectedVersion": owner["version"], "role": "member"}, token)[0], 403)
check("cannot delete self", call("DELETE", f"/users/{owner['id']}?version={owner['version']}", None, token)[0], 403)

# Renaming a handle and clearing the email are both allowed (owner/admin only).
rename_handle = "ren" + stamp
status, ren = call("POST", "/users", {"name": "Rename Me", "username": rename_handle, "email": f"ren+{stamp}@facetivo.local", **way_in(subject("ren"))}, token)
ren_id = ren["user"]["id"] if ren else ""
if MODE == "external":
    check("a directory handle cannot be renamed",
          call("PATCH", f"/users/{ren_id}", {"expectedVersion": 1, "username": rename_handle + "-x"}, token)[0], 422)
    rename_body = {"expectedVersion": 1, "subject": subject("ren") + "-x", "email": ""}
else:
    rename_body = {"expectedVersion": 1, "username": rename_handle + "-x", "email": ""}
status, renamed = call("PATCH", f"/users/{ren_id}", rename_body, token)
check("rename handle + clear email", status, 200)
check("username changed", renamed["user"]["username"] if renamed else None,
      subject("ren") + "-x" if MODE == "external" else rename_handle + "-x")
check("email cleared", renamed["user"]["email"] if renamed else None, "")
call("DELETE", f"/users/{ren_id}?version=2", None, token)

query = subject("qa") if MODE == "external" else handle
status, listing = call("GET", f"/users?q={query}&role=admin&status=active&page=1&pageSize=20", None, token)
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
check("member count counts the creator too", call("GET", f"/groups/{gid}", None, token)[1]["group"]["memberCount"], 2)
check("stale group version", call("PATCH", f"/groups/{gid}", {"expectedVersion": 99, "name": group_name + " v2"}, token)[0], 409)
status, group = call("PATCH", f"/groups/{gid}", {"expectedVersion": 1, "name": group_name + " v2"}, token)
check("rename group", status, 200)
check("remove member", call("DELETE", f"/groups/{gid}/members/{uid}", None, token)[0], 204)
check("remove missing member", call("DELETE", f"/groups/{gid}/members/{uid}", None, token)[0], 404)

# A member may create their own group. Existing groups keep their own permissions.
status, peer = call("POST", "/users", {"name": "Plain Member", "username": "plain" + stamp, **way_in(subject("plain")), "role": "member"}, token)
peer_id = peer["user"]["id"] if peer else ""
peer_token = enter("plain" + stamp, subject("plain"))
status, owned_group = call("POST", "/groups", {"name": "Member group " + stamp}, peer_token)
check("member can create a group", status, 201)
if status == 201:
    owned_id = owned_group["group"]["id"]
    check("member can delete their group", call("DELETE", f"/groups/{owned_id}?version=1", None, peer_token)[0], 204)
check("member cannot rename another group",
      call("PATCH", f"/groups/{gid}", {"name": "Other group " + stamp, "expectedVersion": 2}, peer_token)[0], 403)
check("member can read group members", call("GET", f"/groups/{gid}/members", None, peer_token)[0], 200)

if MODE != "external":
    # Somebody else's secret can be replaced by whoever may edit them.
    check("reset another account's password",
          call("POST", f"/users/{peer_id}/password", {"password": "reset-by-admin"}, token)[0], 204)
    status, handed_back, _ = sign_in("plain" + stamp, "reset-by-admin")
    check("the reset password works", status, 200)
    check("the old password stops working", sign_in("plain" + stamp, PASSWORD)[0], 401)
    # A replacement is no more the person's own than the first one was, so it is
    # a first password again and has to be replaced once more.
    check("a reset password is a first password too",
          call("GET", "/memories", None, handed_back)[0], 403)
    peer_token = enter("plain" + stamp, subject("plain"), "reset-by-admin")

# Memory reads and writes are scoped to the signed-in account.
status, made = call("POST", "/memories", {"content": "Smoke: the warehouse is StarRocks " + stamp}, token)
memory_id = made["memory"]["id"] if made else ""
check("create memory", status, 201)
check("list memories", call("GET", "/memories", None, token)[0], 200)
status, found = call("GET", "/memories?query=StarRocks%20" + stamp, None, token)
check("search memories by text", len(found["items"]) if found else -1, 1)
check("search is case-insensitive", len(call("GET", "/memories?query=starrocks%20" + stamp, None, token)[1]["items"]), 1)
check("search misses other text", len(call("GET", "/memories?query=nothing-here", None, token)[1]["items"]), 0)
check("update memory", call("PATCH", f"/memories/{memory_id}", {"content": "Smoke: edited " + stamp}, token)[0], 200)
status, peer_memory = call("POST", "/memories", {"content": "Member memory " + stamp}, peer_token)
check("member can write their own memory", status, 201)
check("member cannot edit another person's memory",
      call("PATCH", f"/memories/{memory_id}", {"content": "Other account"}, peer_token)[0], 404)
if status == 201:
    peer_memory_id = peer_memory["memory"]["id"]
    check("delete member memory", call("DELETE", f"/memories/{peer_memory_id}", None, peer_token)[0], 204)
check("delete memory", call("DELETE", f"/memories/{memory_id}", None, token)[0], 204)
check("deleted memory gone", call("GET", f"/memories?query={stamp}", None, token)[1]["items"], [])

check("delete group", call("DELETE", f"/groups/{gid}?version=2", None, token)[0], 204)
check("deleted group gone", call("GET", f"/groups/{gid}", None, token)[0], 404)

check("delete user", call("DELETE", f"/users/{uid}?version=2", None, token)[0], 204)
check("deleted user gone", call("GET", f"/users/{uid}", None, token)[0], 404)
check("email not reusable", call("POST", "/users", {"name": "QA Again", "username": handle + "-z", "email": email, **way_in(subject("again"))}, token)[0], 422)
check("the handle follows the subject, so this one is free",
      call("POST", "/users", {"name": "QA Again", "username": handle, **way_in(subject("again2"))}, token)[0],
      201 if MODE == "external" else 422)
if MODE == "external":
    check("the identity of a deleted account is not reusable",
          call("POST", "/users", {"name": "QA Again", "username": handle + "-y", **way_in(subject("qa"))}, token)[0], 422)
    # Deletion is final for whoever it was: the row keeps the pair, so the next
    # request carrying that subject cannot quietly bring a new account into being.
    check("a deleted account does not come back by itself",
          call("GET", "/auth/me", None, mint(subject("qa")))[0], 409)
else:
    # The password is no longer a way in either: the row is gone, so the seed is too.
    check("a deleted account cannot sign in", sign_in(handle, PASSWORD)[0], 401)
call("DELETE", f"/users/{bare['user']['id']}?version=1", None, token)
call("DELETE", f"/users/{peer_id}?version=1", None, token)

# Data sources: the connection is opened server-side, so the only thing the test
# needs is a database the API itself can reach — the one it already uses.
status, dialects = call("GET", "/datasources/dialects", None, token)
check("dialects", status, 200)
by_key = {d["key"]: d for d in dialects["items"]} if dialects else {}
check("supported data source engines", sorted(by_key), ["clickhouse", "mysql", "postgresql", "starrocks"])
check("mysql family shares the mysql driver",
      [by_key[k]["driver"] for k in ("mysql", "starrocks") if k in by_key], ["mysql", "mysql"])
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
                                        **way_in(subject("grview")), "role": "member"}, token)
viewer = enter("grview" + stamp, subject("grview"))
check("member cannot read the grant list", call("GET", grants_url, None, viewer)[0], 403)
check("member cannot set the grant list",
      call("PUT", grants_url, {"grants": []}, viewer)[0], 403)
call("DELETE", f"/users/{judge['user']['id']}?version=1", None, token)

check("delete data source",
      call("DELETE", f"/datasources/{sid}?version={restricted['dataSource']['version']}", None, token)[0], 204)
check("deleted data source gone", call("GET", f"/datasources/{sid}", None, token)[0], 404)

# Connections are a management-plane concern; a member has no business opening one.
member = "srcdata" + stamp
status, plain = call("POST", "/users", {"name": "Source Member", "username": member, **way_in(subject("srcdata")), "role": "member"}, token)
plain_token = enter(member, subject("srcdata"))
check("member cannot create data source", call("POST", "/datasources", {**source, "slug": "smoke-m-" + stamp}, plain_token)[0], 403)
check("member cannot test a data source", call("POST", "/datasources/test", {"engine": "mysql", "host": "127.0.0.1", "database": "app", "username": "root"}, plain_token)[0], 403)
call("DELETE", f"/users/{plain['user']['id']}?version=1", None, token)

# An agent is a conversation somebody saved the settings of. Starting one copies the settings
# into the conversation and records where they came from; the copy is what keeps a transcript
# honest after the agent is edited or deleted.
status, catalogue = call("GET", "/tools", None, token)
check("the catalogue offers the builtin context tool",
      any(tool["name"] == "context" for tool in catalogue["items"]), True)

status, made_provider = call("POST", "/providers", {
    "slug": "smoke-agent-" + stamp,
    "name": "Smoke Agent Provider",
    "baseUrl": "http://127.0.0.1:9/v1",
    "apiKey": "smoke-key",
    "enabled": True,
    "models": [{
        "id": "smoke-model",
        "displayName": "Smoke Model",
        "contextWindows": [{"label": "8K", "value": 8192}],
        "maxOutputTokens": 256,
        "reasoningEfforts": ["low"],
        "tools": True,
        "vision": False,
        "enabled": True,
    }],
}, token)
check("create a provider for an agent", status, 201)
smoke_provider = made_provider["provider"]

smoke_name_en = "Smoke Agent EN " + stamp
smoke_name_zh = "冒烟 Agent " + stamp
smoke_starters = {
    "en": ["What changed this week?"],
    "zh": ["本周有什么变化？"],
}
status, made_agent = call("POST", "/agents", {
    "name": {"en": smoke_name_en, "zh": smoke_name_zh},
    "description": {
        "en": "an agent the smoke test made",
        "zh": "冒烟测试创建的 Agent",
    },
    "systemPrompt": "Answer briefly in the reader's language.",
    "defaultLocale": "en",
    "icon": "robot",
    "providerId": smoke_provider["id"],
    "modelId": "smoke-model",
    "contextWindow": 8192,
    "reasoningEffort": "low",
    "tools": ["dataset_list", "context"],
    "asks": False,
    "starters": smoke_starters,
    "visibility": "private",
}, token)
check("create an agent", status, 201)
smoke_agent = made_agent["agent"]
check("the agent keeps its allowlist", smoke_agent["tools"], ["context", "dataset_list"])
check("the agent may not ask", smoke_agent["asks"], False)
check("the agent keeps its default locale", smoke_agent["defaultLocale"], "en")
check("the agent keeps its name translations", smoke_agent["name"],
      {"en": smoke_name_en, "zh": smoke_name_zh})
check("the agent keeps its description translations", smoke_agent["description"],
      {"en": "an agent the smoke test made", "zh": "冒烟测试创建的 Agent"})
check("the agent keeps one language-neutral prompt", smoke_agent["systemPrompt"],
      "Answer briefly in the reader's language.")

status, started = call("POST", f"/agents/{smoke_agent['id']}/conversations", None, token)
check("start a thread from an agent", status, 201)
thread = started["conversation"]
check("the thread is titled by the agent", thread["title"], smoke_name_en)
check("the thread records the agent", thread["agentName"], smoke_name_en)
check("the thread copies the allowlist", thread["tools"], ["context", "dataset_list"])
check("the thread copies the asking decision", thread["asks"], False)
check("the thread copies the starters", thread["starters"], smoke_starters)
check("the thread copies the default locale", thread["agentDefaultLocale"], "en")
check("the thread copies the one prompt", thread["systemPrompt"],
      "Answer briefly in the reader's language.")

# The title is chosen when the thread is created, with the reader's language. It is a string on the
# conversation, so editing the agent's translations later cannot rewrite an existing transcript.
chinese = {**token, "Accept-Language": "zh"}
status, localized_thread = call("POST", f"/agents/{smoke_agent['id']}/conversations", None,
                                chinese)
check("the thread title uses the reader's language", status, 201)
check("the localized title is the translated name",
      localized_thread["conversation"]["title"], smoke_name_zh)
check("the thread snapshot is translated too",
      localized_thread["conversation"]["agentName"], smoke_name_zh)
check("the localized prompt is the same one",
      localized_thread["conversation"]["systemPrompt"], "Answer briefly in the reader's language.")

# Narrowing to nothing is not the same as narrowing nothing: nil is every tool, [] is none.
status, narrowed = call("PATCH", f"/agents/{smoke_agent['id']}", {
    "name": smoke_agent["name"],
    "description": smoke_agent["description"],
    "systemPrompt": smoke_agent["systemPrompt"],
    "defaultLocale": "en",
    "providerId": smoke_provider["id"],
    "modelId": "smoke-model",
    "contextWindow": 8192,
    "reasoningEffort": "low",
    "tools": [],
    "asks": True,
    "starters": smoke_starters,
    "expectedVersion": smoke_agent["version"],
}, token)
check("an agent may allow no tools", status, 200)
check("no tools is an empty list, not every tool", narrowed["agent"]["tools"], [])

# A grant is use, not edit. The guest is an admin so the only thing stopping them from editing is
# the agent's own ownership rule; a member would be stopped by their role before reaching it.
status, guest = call("POST", "/users", {
    "name": "Agent Guest", "username": "agentguest" + stamp,
    **way_in(subject("agentguest")), "role": "admin",
}, token)
check("create a guest for sharing", status, 201)
guest_id = guest["user"]["id"] if guest else ""
guest_token = enter("agentguest" + stamp, subject("agentguest"))

status, sharing_group = call("POST", "/groups", {"name": "Agent Ring " + stamp}, token)
check("create a group for sharing", status, 201)
sharing_gid = sharing_group["group"]["id"] if sharing_group else ""
check("add the guest to the group",
      call("POST", f"/groups/{sharing_gid}/members", {"userId": guest_id}, token)[0], 204)

status, grants = call("PUT", f"/agents/{smoke_agent['id']}/grants", {
    "grants": [{"principalType": "group", "principalId": sharing_gid}],
}, token)
check("grant the agent to a group", status, 200)
check("the owner reads the grant with a name",
      grants["grants"][0]["name"] if grants and grants["grants"] else "", "Agent Ring " + stamp)

status, guest_agents = call("GET", "/agents", None, guest_token)
guest_row = next((item for item in guest_agents["items"]
                  if item["id"] == smoke_agent["id"]), {}) if guest_agents else {}
check("the group grant appears in the guest's list", guest_row.get("access"), "shared")
check("the guest may read the agent",
      call("GET", f"/agents/{smoke_agent['id']}", None, guest_token)[0], 200)
check("the guest may not edit it",
      call("PATCH", f"/agents/{smoke_agent['id']}",
           {"expectedVersion": narrowed["agent"]["version"]}, guest_token)[0], 403)
check("the guest may not read the grant list",
      call("GET", f"/agents/{smoke_agent['id']}/grants", None, guest_token)[0], 403)
status, guest_started = call("POST", f"/agents/{smoke_agent['id']}/conversations", None, guest_token)
check("the guest may start a thread from it", status, 201)

# Platform visibility is the agent's column, not another grant: one decision for everybody.
status, opened = call("PATCH", f"/agents/{smoke_agent['id']}", {
    "name": narrowed["agent"]["name"],
    "description": narrowed["agent"]["description"],
    "systemPrompt": narrowed["agent"]["systemPrompt"],
    "defaultLocale": "en",
    "icon": narrowed["agent"]["icon"],
    "providerId": smoke_provider["id"],
    "modelId": "smoke-model",
    "contextWindow": 8192,
    "reasoningEffort": "low",
    "tools": [],
    "asks": narrowed["agent"]["asks"],
    "starters": narrowed["agent"]["starters"],
    "visibility": "platform",
    "expectedVersion": narrowed["agent"]["version"],
}, token)
check("open the agent to the platform", status, 200)
check("the agent records platform visibility", opened["agent"]["visibility"], "platform")
check("the platform is another way in",
      call("GET", f"/agents/{smoke_agent['id']}", None, guest_token)[1]["agent"]["access"],
      "platform")
check("the guest's list says platform",
      next((item["access"] for item in call("GET", "/agents", None, guest_token)[1]["items"]
            if item["id"] == smoke_agent["id"]), ""), "platform")

# The MCP resource is shared. OAuth consent authorizes workspace and tool pairs for one account.
mcp_grant_path = "/workbench/mcp/grants"
mcp_path = "/workbench/mcp"
mcp_oauth = mcp_path + "/oauth"
api_origin = BASE.removesuffix("/api")
status, access = call("GET", mcp_grant_path, token=guest_token)
check("the account can find the shared MCP address", status, 200)
mcp_resource = access["serverUrl"]
check("MCP address names the shared endpoint", urllib.parse.urlsplit(mcp_resource).path, "/api" + mcp_path)
status, protected_resource = call("GET", "/.well-known/oauth-protected-resource/api" + mcp_path, base=api_origin)
check("MCP resource metadata identifies the shared URL", (status, protected_resource.get("resource")),
      (200, mcp_resource))
mcp_issuer = protected_resource["authorization_servers"][0]
status, oauth_metadata = call("GET", "/.well-known/oauth-authorization-server/api" + mcp_oauth, base=api_origin)
check("MCP issuer metadata identifies the token endpoint", (status, oauth_metadata.get("issuer"), oauth_metadata.get("token_endpoint")),
      (200, mcp_issuer, mcp_issuer + "/token"))

mcp_accept = {"Accept": "application/json, text/event-stream", "Mcp-Protocol-Version": "2025-11-25"}
mcp_list = {"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
check("MCP requires a dedicated credential", call("POST", mcp_path, mcp_list, {**token, **mcp_accept})[0], 401)
check("legacy MCP Bearer credentials are rejected", call("POST", mcp_path, mcp_list,
      {**mcp_accept, "Authorization": "Bearer fct_mcp_OLDTOKEN"})[0], 401)
client_name = "Smoke MCP client " + stamp
mcp_callback = "http://127.0.0.1:9876/callback"
status, mcp_client = call("POST", mcp_oauth + "/register", {
    "client_name": client_name, "redirect_uris": [mcp_callback], "token_endpoint_auth_method": "none",
})
check("register an OAuth MCP client", status, 201)
mcp_verifier = "smoke-verifier-" + uuid.uuid4().hex
mcp_challenge = base64.urlsafe_b64encode(hashlib.sha256(mcp_verifier.encode()).digest()).rstrip(b"=").decode()
mcp_request = urllib.parse.urlencode({
    "client_id": mcp_client["client_id"], "response_type": "code", "resource": mcp_resource,
    "redirect_uri": mcp_callback, "state": "smoke-state", "scope": "mcp:tools",
    "code_challenge": mcp_challenge, "code_challenge_method": "S256",
})
status, reviewed = call("GET", mcp_oauth + "/consent?" + mcp_request, token=guest_token)
check("review the OAuth client before approval", (status, reviewed.get("clientName")), (200, client_name))
offers = {
    item["id"]: {tool["name"]: tool.get("requiresConversation", False) for tool in item["tools"]}
    for item in reviewed["workspaces"]
}
check("consent offers personal and member workspaces", {"personal", sharing_gid} <= offers.keys(), True)
check("consent marks conversation-dependent tools",
      (offers["personal"].get("dataset_list"), offers[sharing_gid].get("note_search")), (False, True))
selection = [
    {"id": "personal", "tools": ["channel_send", "context", "dataset_ask", "dataset_list", "note_search"]},
    {"id": sharing_gid, "tools": ["context", "note_search"]},
]
approval_request = {"request": mcp_request, "approve": True, "workspaces": selection}
check("an unsigned browser cannot approve", call("POST", mcp_oauth + "/consent", approval_request)[0], 401)
check("consent rejects an empty selection",
      call("POST", mcp_oauth + "/consent", {**approval_request, "workspaces": []}, guest_token)[0] // 100, 4)
check("consent rejects tools outside the offer", call("POST", mcp_oauth + "/consent", {
    **approval_request, "workspaces": [{"id": sharing_gid, "tools": ["tool-that-does-not-exist"]}],
}, guest_token)[0] // 100, 4)
check("consent rejects a workspace outside the offer", call("POST", mcp_oauth + "/consent", {
    **approval_request, "workspaces": [{"id": str(uuid.uuid4()), "tools": ["context"]}],
}, guest_token)[0] // 100, 4)
status, invalid_duration = call("POST", mcp_oauth + "/consent", {
    **approval_request, "duration": "2d",
}, guest_token)
duration_error = invalid_duration.get("error", {})
check("consent rejects an unsupported duration",
      (status, duration_error.get("code"), "duration" in duration_error.get("fields", {})),
      (422, "validation_failed", True))
status, refusal = call("POST", mcp_oauth + "/consent", {"request": mcp_request, "approve": False}, guest_token)
refusal_params = urllib.parse.parse_qs(urllib.parse.urlsplit(refusal["redirectUrl"]).query)
check("declining consent returns an OAuth error without a code",
      (status, refusal_params.get("error"), "code" in refusal_params), (200, ["access_denied"], False))


def authorize_mcp(**changes):
    status, approval = call("POST", mcp_oauth + "/consent", {**approval_request, **changes}, guest_token)
    check("approve workspace and tool pairs in Workbench", status, 200)
    return urllib.parse.parse_qs(urllib.parse.urlsplit(approval["redirectUrl"]).query)


def mcp_headers(tokens):
    return {**mcp_accept, "Authorization": "Bearer " + tokens["access_token"]}


def call_mcp_tool(credentials, name, arguments):
    status, response = call("POST", mcp_path, {
        "jsonrpc": "2.0", "id": 2, "method": "tools/call",
        "params": {"name": name, "arguments": arguments},
    }, mcp_headers(credentials))
    return status, (response or {}).get("result", {})


codes = authorize_mcp()
check("the callback preserves OAuth state and issuer", (codes["state"], codes["iss"]), (["smoke-state"], [mcp_issuer]))
exchange = {
    "grant_type": "authorization_code", "client_id": mcp_client["client_id"], "resource": mcp_resource,
    "code": codes["code"][0], "code_verifier": mcp_verifier, "redirect_uri": mcp_callback,
}
check("PKCE rejects the wrong verifier", call("POST", mcp_oauth + "/token", {**exchange, "code_verifier": "x" * 43}, form=True)[0], 400)
status, invalid_target = call("POST", mcp_oauth + "/token", {**exchange, "resource": mcp_resource + "/other"}, form=True)
check("the authorization code is bound to the shared MCP resource", (status, invalid_target.get("error")), (400, "invalid_target"))
status, mcp_token = call("POST", mcp_oauth + "/token", exchange, form=True)
check("redeem the code for short-lived access and a refresh token",
      (status, mcp_token.get("expires_in"), bool(mcp_token.get("refresh_token"))), (200, 600, True))
check("the authorization code cannot be redeemed twice", call("POST", mcp_oauth + "/token", exchange, form=True)[0], 400)
status, tools = call("POST", mcp_path, mcp_list, mcp_headers(mcp_token))
check("MCP can discover the allowed tools", status, 200)
schemas = {tool["name"]: tool["inputSchema"] for tool in tools["result"]["tools"]}
check("MCP discovery only exposes allowed tools", sorted(schemas),
      ["channel_send", "context", "dataset_ask", "dataset_list", "note_search"])
check("the MCP client can see when workspace and conversation arguments are required",
      ("workspaceId" in schemas["context"]["required"], "conversationId" in schemas["note_search"]["required"],
       "conversationId" in schemas["channel_send"]["required"]), (True, True, True))
check("MCP discovery hides the query storage option without object write permission",
      "put" in schemas["dataset_ask"]["properties"], False)
status, world = call_mcp_tool(mcp_token, "context", {"workspaceId": sharing_gid})
check("call a team tool without a conversation", (status, bool(world.get("structuredContent", {}).get("timeZone"))),
      (200, True))
status, dataset_result = call_mcp_tool(mcp_token, "dataset_list", {})
check("MCP infers a tool's sole authorized workspace", (status, "datasets" in dataset_result.get("structuredContent", {})),
      (200, True))
check("MCP requires a choice when the tool is allowed in multiple workspaces",
      call_mcp_tool(mcp_token, "context", {})[1].get("isError"), True)
check("MCP refuses a tool that is only authorized in another workspace",
      call_mcp_tool(mcp_token, "dataset_list", {"workspaceId": sharing_gid})[1].get("isError"), True)
status, storage_denial = call_mcp_tool(mcp_token, "dataset_ask", {
    "sql": "SELECT * FROM mcp_smoke_missing_dataset", "put": {"prefix": "mcp-smoke/"},
})
check("the query tool cannot store results without object write permission",
      (status, storage_denial.get("isError"), storage_denial.get("structuredContent", {}).get("code")),
      (200, True, "forbidden"))
check("MCP rejects cross-origin browser calls", call("POST", mcp_path, mcp_list,
      {**mcp_headers(mcp_token), "Origin": "https://unrelated.example"})[0], 403)
check("the MCP token cannot access the Workbench API", call("GET", mcp_grant_path, token=mcp_headers(mcp_token))[0], 401)

# Conversation inputs are evaluated separately from the workspace grant.
status, made_thread = call("POST", "/workbench/conversations", {
    "title": "Smoke MCP notes", "providerId": smoke_provider["id"], "modelId": "smoke-model",
    "contextWindow": 8192, "reasoningEffort": "low",
}, guest_token)
check("create a conversation for the conversation-dependent tool", status, 201)
mcp_thread_id = made_thread["conversation"]["id"]
note_text = "Note visible through workspace OAuth " + stamp
check("write a note as the conversation owner",
      call("POST", f"/workbench/conversations/{mcp_thread_id}/notes", {"content": note_text}, guest_token)[0], 201)
note_args = {"query": note_text, "workspaceId": "personal", "conversationId": mcp_thread_id}
status, notes = call_mcp_tool(mcp_token, "note_search", note_args)
check("an owned conversation in the chosen workspace supplies the tool's notes",
      (status, [item["content"] for item in notes.get("structuredContent", {}).get("notes", [])]), (200, [note_text]))
check("MCP requires an explicit conversation for note search",
      call_mcp_tool(mcp_token, "note_search", {"query": note_text, "workspaceId": "personal"})[1].get("isError"), True)
check("MCP refuses a conversation in another workspace",
      call_mcp_tool(mcp_token, "note_search", {**note_args, "workspaceId": sharing_gid})[1].get("isError"), True)
check("MCP refuses a conversation owned by somebody else",
      call_mcp_tool(mcp_token, "note_search", {**note_args, "conversationId": thread["id"]})[1].get("isError"), True)
check("a selected Agent conversation can further restrict its tools",
      call_mcp_tool(mcp_token, "note_search", {
          **note_args, "conversationId": guest_started["conversation"]["id"],
      })[1].get("isError"), True)
status, destinations = call_mcp_tool(mcp_token, "channel_send", {"conversationId": mcp_thread_id})
check("MCP discovers outbound destinations configured for the conversation",
      (status, destinations.get("structuredContent", {}).get("destinations")), (200, {}))
status, delivery_denial = call_mcp_tool(mcp_token, "channel_send", {
    "conversationId": mcp_thread_id, "channelId": str(uuid.uuid4()),
    "requestId": str(uuid.uuid4()), "content": "A channel outside the conversation",
})
check("MCP cannot send to an outbound channel outside the conversation",
      (status, delivery_denial.get("isError"), delivery_denial.get("structuredContent", {}).get("code")),
      (200, True, "forbidden"))

refresh = {
    "grant_type": "refresh_token", "client_id": mcp_client["client_id"],
    "resource": mcp_resource, "refresh_token": mcp_token["refresh_token"],
}
_, before_refresh = call("GET", mcp_grant_path, token=guest_token)
renewable_grant = next(item for item in before_refresh["items"] if item["name"] == client_name)
check("omitting the consent duration still creates a renewable grant", renewable_grant.get("fixedExpiration"), False)
status, rotated = call("POST", mcp_oauth + "/token", refresh, form=True)
check("refresh rotates the token", (status, rotated.get("refresh_token") != mcp_token["refresh_token"]), (200, True))
_, after_refresh = call("GET", mcp_grant_path, token=guest_token)
renewed_grant = next(item for item in after_refresh["items"] if item["id"] == renewable_grant["id"])
check("refresh extends a renewable grant's deadline",
      datetime.fromisoformat(renewed_grant["expiresAt"]) > datetime.fromisoformat(renewable_grant["expiresAt"]), True)
check("the refreshed access token can call MCP", call("POST", mcp_path, mcp_list, mcp_headers(rotated))[0], 200)
check("refresh preserves restrictions between workspaces",
      call_mcp_tool(rotated, "dataset_list", {"workspaceId": sharing_gid})[1].get("isError"), True)
check("refresh token replay is refused", call("POST", mcp_oauth + "/token", refresh, form=True)[0], 400)
check("refresh token replay revokes access for the grant", call("POST", mcp_path, mcp_list, mcp_headers(rotated))[0], 401)
initial_selection = [{"id": "personal", "tools": ["context", "dataset_list"]}]
code = authorize_mcp(workspaces=initial_selection)["code"][0]
_, mcp_token = call("POST", mcp_oauth + "/token", {**exchange, "code": code}, form=True)
status, grants = call("GET", mcp_grant_path, token=guest_token)
check("the account can list its OAuth authorizations", (status, grants.get("serverUrl")), (200, mcp_resource))
grant = next(item for item in grants["items"] if item["name"] == client_name)
check("grant listing exposes metadata only", sorted(grant),
      ["createdAt", "expiresAt", "fixedExpiration", "id", "name", "workspaces"])
permissions_path = f"{mcp_grant_path}/{grant['id']}/permissions"
status, permissions = call("GET", permissions_path, token=guest_token)
available_workspaces = {item["id"] for item in permissions.get("workspaces", [])}
check("the owner can review current and available MCP permissions",
      (status, permissions.get("selection"), {"personal", sharing_gid} <= available_workspaces),
      (200, initial_selection, True))
check("another account cannot view these MCP permissions", call("GET", permissions_path, token=token)[0], 404)
check("another account cannot change these MCP permissions",
      call("PUT", permissions_path, {"workspaces": selection}, token)[0], 404)
check("an MCP access token cannot edit its own permissions",
      call("PUT", permissions_path, {"workspaces": selection}, mcp_headers(mcp_token))[0], 401)
check("MCP permission editing rejects an empty selection",
      call("PUT", permissions_path, {"workspaces": []}, guest_token)[0], 422)
check("MCP permission editing rejects a tool outside the offer", call("PUT", permissions_path, {
    "workspaces": [{"id": "personal", "tools": ["tool-that-does-not-exist"]}],
}, guest_token)[0], 403)
check("MCP permission editing rejects an inaccessible workspace", call("PUT", permissions_path, {
    "workspaces": [{"id": gid, "tools": ["context"]}],
}, guest_token)[0], 403)
check("the authorization cannot call team tools before editing",
      call_mcp_tool(mcp_token, "context", {"workspaceId": sharing_gid})[1].get("isError"), True)
check("the owner can add a workspace and tools to the existing grant",
      call("PUT", permissions_path, {"workspaces": selection}, guest_token)[0], 204)
status, tools = call("POST", mcp_path, mcp_list, mcp_headers(mcp_token))
check("the original access token discovers the tools added by editing",
      (status, sorted(tool["name"] for tool in tools["result"]["tools"])), (200, sorted(schemas)))
status, world = call_mcp_tool(mcp_token, "context", {"workspaceId": sharing_gid})
check("the original access token can call the newly authorized workspace immediately",
      (status, bool(world.get("structuredContent", {}).get("timeZone"))), (200, True))
_, updated_grants = call("GET", mcp_grant_path, token=guest_token)
edited_grant = next(item for item in updated_grants["items"] if item["id"] == grant["id"])
check("editing preserves the grant's creation time and expiry",
      (edited_grant["createdAt"], edited_grant["expiresAt"], edited_grant["fixedExpiration"]),
      (grant["createdAt"], grant["expiresAt"], grant["fixedExpiration"]))
check("grant listing preserves workspace and tool pairs",
      {item["id"]: sorted(tool["name"] for tool in item["tools"]) for item in edited_grant["workspaces"]},
      {item["id"]: sorted(item["tools"]) for item in selection})
restricted_selection = [{"id": "personal", "tools": ["context"]}]
check("the owner can remove a workspace and tools from the grant",
      call("PUT", permissions_path, {"workspaces": restricted_selection}, guest_token)[0], 204)
status, tools = call("POST", mcp_path, mcp_list, mcp_headers(mcp_token))
check("the original access token immediately stops discovering the removed tools",
      (status, [tool["name"] for tool in tools["result"]["tools"]]), (200, ["context"]))
check("the original access token immediately loses access to the removed workspace",
      call_mcp_tool(mcp_token, "context", {"workspaceId": sharing_gid})[1].get("isError"), True)
removed_tool = {"jsonrpc": "2.0", "id": 3, "method": "tools/call",
                "params": {"name": "dataset_list", "arguments": {"workspaceId": "personal"}}}
_, response = call("POST", mcp_path, removed_tool, mcp_headers(mcp_token))
check("the original access token cannot call a removed tool",
      bool(response.get("error") or response.get("result", {}).get("isError")), True)
status, mcp_token = call("POST", mcp_oauth + "/token", {**refresh, "refresh_token": mcp_token["refresh_token"]}, form=True)
check("the original refresh token works after scope editing", status, 200)
check("the refreshed access token still cannot call the removed workspace",
      call_mcp_tool(mcp_token, "context", {"workspaceId": sharing_gid})[1].get("isError"), True)
check("the owner can restore both sets of permissions",
      call("PUT", permissions_path, {"workspaces": selection}, guest_token)[0], 204)
_, owner_grants = call("GET", mcp_grant_path, token=token)
check("another account cannot see this authorization", any(item["id"] == grant["id"] for item in owner_grants["items"]), False)
call("DELETE", f"{mcp_grant_path}/{grant['id']}", token=token)
check("another account cannot revoke this authorization", call("POST", mcp_path, mcp_list, mcp_headers(mcp_token))[0], 200)

status, public_group = call("PATCH", f"/groups/{sharing_gid}", {
    "everyone": True, "expectedVersion": sharing_group["group"]["version"],
}, token)
check("open the team to everyone for the MCP check", status, 200)
check("remove the guest's team membership", call("DELETE", f"/groups/{sharing_gid}/members/{guest_id}", None, token)[0], 204)
check("the former member can still see the open workspace in Workbench",
      call("GET", f"/workbench/groups/{sharing_gid}/access", None, guest_token)[1].get("canEnter"), True)
status, world = call_mcp_tool(mcp_token, "context", {"workspaceId": sharing_gid})
check("the existing MCP grant still works for the open workspace after membership removal",
      (status, bool(world.get("structuredContent", {}).get("timeZone"))), (200, True))
status, reviewed = call("GET", mcp_oauth + "/consent?" + mcp_request, token=guest_token)
check("consent offers the open workspace to a nonmember",
      (status, any(item["id"] == sharing_gid for item in reviewed["workspaces"])), (200, True))
open_code = authorize_mcp(workspaces=[{"id": sharing_gid, "tools": ["context", "dashboard_list"]}])["code"][0]
status, open_token = call("POST", mcp_oauth + "/token", {**exchange, "code": open_code}, form=True)
check("the nonmember can authorize the open workspace", status, 200)
status, world = call_mcp_tool(open_token, "context", {"workspaceId": sharing_gid})
check("the new MCP grant can call tools in the open workspace",
      (status, bool(world.get("structuredContent", {}).get("timeZone"))), (200, True))
status, dashboards = call_mcp_tool(open_token, "dashboard_list", {"workspaceId": sharing_gid})
check("a nonmember can list dashboards in the authorized open workspace",
      (status, "dashboards" in dashboards.get("structuredContent", {})), (200, True))
_, grants = call("GET", mcp_grant_path, token=guest_token)
open_grant = next(item for item in grants["items"] if item["name"] == client_name and item["id"] != grant["id"])
check("the new grant contains only the open workspace", [item["id"] for item in open_grant["workspaces"]], [sharing_gid])

status, closed_group = call("PATCH", f"/groups/{sharing_gid}", {
    "everyone": False, "expectedVersion": public_group["group"]["version"],
}, token)
check("close the open workspace while the guest is a nonmember", status, 200)
status, reviewed = call("GET", mcp_oauth + "/consent?" + mcp_request, token=guest_token)
check("consent no longer offers the closed workspace to a nonmember",
      (status, any(item["id"] == sharing_gid for item in reviewed["workspaces"])), (200, False))
check("MCP denies calls to the closed workspace immediately",
      call_mcp_tool(mcp_token, "context", {"workspaceId": sharing_gid})[1].get("isError"), True)
status, tools = call("POST", mcp_path, mcp_list, mcp_headers(open_token))
check("the open-workspace-only grant discovers no tools after the workspace closes",
      (status, tools["result"]["tools"]), (200, []))
check("the new grant can be revoked after the workspace closes",
      call("DELETE", f"{mcp_grant_path}/{open_grant['id']}", token=guest_token)[0], 204)
status, tools = call("POST", mcp_path, mcp_list, mcp_headers(mcp_token))
context_schema = next(tool["inputSchema"] for tool in tools["result"]["tools"] if tool["name"] == "context")
check("MCP discovery drops the closed workspace from the original grant",
      (status, context_schema["properties"]["workspaceId"]["enum"]), (200, ["personal"]))
status, world = call_mcp_tool(mcp_token, "context", {})
check("the remaining workspace is still usable", (status, bool(world.get("structuredContent", {}).get("timeZone"))), (200, True))
status, rotated = call("POST", mcp_oauth + "/token", {**refresh, "refresh_token": mcp_token["refresh_token"]}, form=True)
check("refresh still works for the remaining workspace", status, 200)
check("refresh cannot restore access to the closed workspace",
      call_mcp_tool(rotated, "context", {"workspaceId": sharing_gid})[1].get("isError"), True)
check("revoke the MCP authorization", call("DELETE", f"{mcp_grant_path}/{grant['id']}", token=guest_token)[0], 204)
check("a revoked grant can no longer be edited", call("PUT", permissions_path, {"workspaces": selection}, guest_token)[0], 404)
check("revocation applies to the next MCP call", call("POST", mcp_path, mcp_list, mcp_headers(rotated))[0], 401)
check("revocation stops refresh", call("POST", mcp_oauth + "/token", {**refresh, "refresh_token": rotated["refresh_token"]}, form=True)[0], 400)

fixed_code = authorize_mcp(duration="1d", workspaces=[selection[0]])["code"][0]
status, fixed_token = call("POST", mcp_oauth + "/token", {**exchange, "code": fixed_code}, form=True)
check("redeem a one-day authorization for access and refresh tokens",
      (status, fixed_token.get("expires_in"), bool(fixed_token.get("refresh_token"))), (200, 600, True))
_, fixed_grants = call("GET", mcp_grant_path, token=guest_token)
fixed_grant = next(item for item in fixed_grants["items"] if item["name"] == client_name)
deadline = datetime.fromisoformat(fixed_grant["expiresAt"])
created = datetime.fromisoformat(fixed_grant["createdAt"])
check("grant listing shows a fixed one-day deadline",
      (fixed_grant.get("fixedExpiration"), abs((deadline - created).total_seconds() - 86400) < 60), (True, True))
status, fixed_rotated = call("POST", mcp_oauth + "/token", {**refresh, "refresh_token": fixed_token["refresh_token"]}, form=True)
check("a fixed authorization can refresh before its deadline",
      (status, fixed_rotated.get("refresh_token") != fixed_token["refresh_token"]), (200, True))
check("the refreshed fixed token can call MCP", call("POST", mcp_path, mcp_list, mcp_headers(fixed_rotated))[0], 200)
_, fixed_grants = call("GET", mcp_grant_path, token=guest_token)
fixed_renewed = next(item for item in fixed_grants["items"] if item["id"] == fixed_grant["id"])
check("refresh retains a fixed authorization's exact deadline",
      (fixed_renewed.get("fixedExpiration"), fixed_renewed["expiresAt"]), (True, fixed_grant["expiresAt"]))
check("revoke the fixed authorization", call("DELETE", f"{mcp_grant_path}/{fixed_grant['id']}", token=guest_token)[0], 204)
call("DELETE", f"/workbench/conversations/{mcp_thread_id}", token=guest_token)

check("delete the agent", call("DELETE", f"/agents/{smoke_agent['id']}?version={opened['agent']['version']}",
                              None, token)[0], 204)
check("delete the sharing group",
      call("DELETE", f"/groups/{sharing_gid}?version={closed_group['group']['version']}", None, token)[0], 204)
status, orphaned = call("GET", f"/conversations/{thread['id']}", None, token)
check("the thread survives its agent", status, 200)
check("the thread keeps the name it was made from", orphaned["conversation"]["agentName"], smoke_name_en)
check("the thread no longer points at a deleted agent", "agentId" in orphaned["conversation"], False)

call("DELETE", f"/providers/{smoke_provider['id']}?version={smoke_provider['version']}", None, token)

if MODE != "external":
    # Logging out clears the cookie this process set. It runs last because the
    # session header this script keeps still works afterwards — the token is
    # stateless, and only the browser stops carrying it.
    check("logout clears the session", call("POST", "/auth/logout", None, token)[0], 204)

failed = [r for r in results if not r[3]]
print(f"\n{len(results) - len(failed)}/{len(results)} passed")
raise SystemExit(1 if failed else 0)
