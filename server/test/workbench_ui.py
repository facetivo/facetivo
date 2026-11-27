#!/usr/bin/env python3
import collections
import http.cookiejar
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

BASE = os.environ.get("API_BASE", "http://127.0.0.1:8099/api").rstrip("/")
DATABASE = "facetivo_opt_1125"
CONTAINER = "facetivo-db-1"
PASSWORD = "smoke-password-1"
PREFIX = "wb" + str(int(time.time())) + uuid.uuid4().hex[:4]
RESULTS = []
FIXTURES = collections.Counter()


def sql(statement):
    result = subprocess.run(
        ["docker", "exec", CONTAINER, "psql", "-U", "facetivo", "-d", DATABASE,
         "-X", "-v", "ON_ERROR_STOP=1", "-Atc", statement],
        capture_output=True, text=True, check=False,
    )
    if result.returncode:
        raise RuntimeError("Validation database operation failed")
    return result.stdout.strip()


def safe_response(data):
    if not isinstance(data, dict):
        return {"type": type(data).__name__}
    error = data.get("error", {})
    if isinstance(error, dict):
        return {"code": error.get("code"), "message": error.get("message"),
                "fields": error.get("fields")}
    return {"keys": sorted(data), "total": data.get("total")}


def check(label, actual, expected, response=None):
    ok = actual == expected
    RESULTS.append((label, ok))
    print(f"{'PASS' if ok else 'FAIL'} {label}: {actual!r} expected {expected!r}", flush=True)
    if not ok and response is not None:
        print("Response summary " + json.dumps(safe_response(response), ensure_ascii=False), flush=True)
    return ok


class Client:
    def __init__(self):
        self.cookies = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(
            urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(self.cookies),
        )

    def call(self, method, path, body=None):
        data = json.dumps(body).encode() if body is not None else None
        headers = {"Content-Type": "application/json"} if data is not None else {}
        request = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
        try:
            response = self.opener.open(request, timeout=20)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            raw = response.read()
            try:
                parsed = json.loads(raw) if raw else None
            except json.JSONDecodeError:
                parsed = {"error": {"code": "non_json_response"}}
            return response.status, parsed

    def expect(self, label, method, path, expected=200, body=None):
        status, response = self.call(method, path, body)
        check(label + " " + method + " " + path, status, expected, response)
        return response or {}

    def create(self, path, key, body):
        status, response = self.call("POST", path, body)
        check("Create fixture " + path, status, 201, response)
        if status != 201 or key not in (response or {}):
            raise RuntimeError("Fixture creation failed " + path)
        FIXTURES[key] += 1
        return response[key]

    def login(self, username, password):
        status, response = self.call("POST", "/auth/login", {
            "identifier": username, "password": password,
        })
        check("Login " + username, status, 200)
        if status != 200:
            raise RuntimeError("Validation account login failed")
        check("Login returns a session cookie", bool(self.cookies), True)
        return response["user"]


def listing(client, endpoint, **query):
    query.setdefault("q", PREFIX)
    query.setdefault("page", 1)
    query.setdefault("pageSize", 100)
    path = endpoint + "?" + urllib.parse.urlencode(query)
    return client.expect("Read list", "GET", path)


def exact_ids(label, response, expected):
    check(label + " total", response.get("total"), len(expected))
    check(label + " items", sorted(item["id"] for item in response.get("items", [])),
          sorted(item["id"] for item in expected))


def main():
    if BASE != "http://127.0.0.1:8099/api":
        raise RuntimeError("This script only allows the isolated validation service at 127.0.0.1:8099")
    print("Validation database " + DATABASE + "; fixture prefix " + PREFIX, flush=True)
    admin = Client()
    seeded = admin.login("admin", os.environ.get("APP_BOOTSTRAP_PASSWORD", "facetivo-admin"))
    db_admin = sql("SELECT id FROM users WHERE username='admin' AND deleted_at IS NULL")
    if not check("Service administrator belongs to the isolated validation database", seeded["id"], db_admin):
        raise RuntimeError("Service and validation database identities differ; stopping writes")
    status, response = admin.call("GET", "/groups/00000000-0000-0000-0000-000000000000/access")
    if not check("Group access route returns a structured not-found response",
                 (status, (response or {}).get("error", {}).get("code")), (404, "not_found"), response):
        raise RuntimeError("The process may use an old binary and requires an owner restart; no other processes will be terminated")

    users = {}
    clients = {}
    accounts = [("owner", "Owner", "member"), ("member", "Member", "member"),
                ("outsider", "Outsider", "member"), ("manager", "ZZZZ Manager", "member")]
    accounts += [(f"filler{i:02}", f"AAA Filler {i:02}", "member") for i in range(22)]
    for tag, name, role in accounts:
        users[tag] = admin.create("/users", "user", {
            "username": PREFIX + "-" + tag, "name": name,
            "password": PASSWORD, "role": role, "status": "active",
        })
    ids = ",".join("'" + str(uuid.UUID(user["id"])) + "'" for user in users.values())
    changed = sql("UPDATE users SET must_change_password=false WHERE id IN (" + ids + ") RETURNING id")
    check("Clear first-login flags only for accounts created in this run", len(changed.splitlines()) - 1, len(users))
    for tag in ("owner", "member", "outsider", "manager"):
        clients[tag] = Client()
        clients[tag].login(users[tag]["username"], PASSWORD)
    owner, member, outsider, manager = [clients[tag] for tag in ("owner", "member", "outsider", "manager")]
    groups = [owner.create("/groups", "group", {
        "name": PREFIX + " Space " + tag, "description": "Backend API validation space", "everyone": False,
    }) for tag in ("A", "B")]
    ga, gb = [group["id"] for group in groups]
    for tag in ("member", "manager") + tuple(f"filler{i:02}" for i in range(22)):
        owner.expect("Join space A", "POST", f"/groups/{ga}/members", 204, {"userId": users[tag]["id"]})
    owner.expect("Join space B", "POST", f"/groups/{gb}/members", 204, {"userId": users["member"]["id"]})
    owner.expect("Set space A manager", "PATCH", f"/groups/{ga}/members/{users['manager']['id']}",
                 204, {"role": "manager"})
    roster = manager.expect("Members first page", "GET", f"/groups/{ga}/members?page=1&pageSize=20")
    check("Space A total members", roster.get("total"), 25)
    roster_ids = [item.get("user", item).get("id", item.get("userId")) for item in roster.get("items", [])]
    check("Manager is not on the first members page", users["manager"]["id"] not in roster_ids, True)
    page2 = manager.expect("Members second page", "GET", f"/groups/{ga}/members?page=2&pageSize=20")
    page2_ids = [item.get("user", item).get("id", item.get("userId")) for item in page2.get("items", [])]
    check("Manager is on the second page", users["manager"]["id"] in page2_ids, True)
    for client, manages in ((owner, True), (manager, True), (member, False)):
        access = client.expect("Independent access contract", "GET", f"/groups/{ga}/access?page=1&pageSize=1")
        check("canManage is independent of pagination", access.get("canManage"), manages)
        check("canEnter", access.get("canEnter"), True)
    outsider.expect("Outsiders cannot read access", "GET", f"/groups/{ga}/access", 404)
    manager.expect("Second-page manager can update the space description", "PATCH", f"/groups/{ga}", 200,
                   {"description": "Pagination-independent management validation", "expectedVersion": groups[0]["version"]})
    member.expect("Regular members cannot update the space description", "PATCH", f"/groups/{ga}", 403, {"description": "Write not allowed"})

    preset_key = PREFIX + "-same"
    presets = [member.create("/presets", "preset", {
        "key": preset_key, "kind": "guideline", "title": PREFIX + " Preset " + tag,
        "body": "Verify authorization before displaying results.", "groupId": group,
    }) for tag, group in (("Personal", ""), ("A", ga), ("B", gb))]
    for expected, home in zip(presets, ("", ga, gb)):
        named = member.expect("Read the same key by namespace, ignoring search and pagination", "GET",
                              f"/presets/by-key/{preset_key}?home={home}&q=not-a-match&page=99&pageSize=1")
        check("Named preset exact ID", named.get("preset", {}).get("id"), expected["id"])
        exact_ids("Filter presets by home", listing(member, "/presets", home=home), [expected])
    member.expect("Reject duplicate keys within the same namespace", "POST", "/presets", 422,
                  {"key": preset_key, "kind": "guideline", "title": "Duplicate", "body": "Duplicate", "groupId": ga})
    outsider.expect("Cannot read another space by key", "GET", f"/presets/by-key/{preset_key}?home={ga}", 404)
    check("Unmatched preset search is empty", listing(member, "/presets", q=PREFIX + "-absent").get("total"), 0)
    for i in range(22):
        member.create("/presets", "preset", {
            "key": PREFIX + f"-filler{i:02}", "kind": "guideline",
            "title": PREFIX + f" AAA Preset {i:02}", "body": "Pagination filler guideline", "groupId": "",
        })
    preset_page = listing(member, "/presets", home="", pageSize=20)
    check("Named target is not on the first presets page", presets[0]["id"] not in [item["id"] for item in preset_page.get("items", [])], True)
    named = member.expect("Cross-page named lookup does not depend on list search", "GET",
                          f"/presets/by-key/{preset_key}?home=&q=unrelated&page=1&pageSize=20")
    check("Cross-page named ID is correct", named.get("preset", {}).get("id"), presets[0]["id"])

    folders = [owner.create("/dashboard-folders", "folder", {"name": PREFIX + " Folder " + tag,
               "groupId": home}) for tag, home in (("Personal", ""), ("A", ga), ("B", gb))]
    dashboards = [owner.create("/dashboards", "dashboard", {"name": PREFIX + " Dashboard " + tag,
                  "groupId": home, "body": {}}) for tag, home in (("Personal", ""), ("A", ga), ("B", gb))]
    for home, expected in (("", [dashboards[0]]), (ga, [dashboards[1]]), (gb, [dashboards[2]])):
        exact_ids("Dashboard group filter", listing(owner, "/dashboards", group=home), expected)
    exact_ids("Members can read dashboard A", listing(member, "/dashboards", group=ga), [dashboards[1]])
    exact_ids("Dashboard q backend filter", listing(owner, "/dashboards", q=PREFIX + " Dashboard B"), [dashboards[2]])
    exact_ids("Outsiders cannot list dashboard A", listing(outsider, "/dashboards", group=ga), [])
    outsider.expect("Reject outsider creation of dashboard A", "POST", "/dashboards", 404,
                    {"name": PREFIX + " Unauthorized", "groupId": ga, "body": {}})
    member_board = member.create("/dashboards", "dashboard", {
        "name": PREFIX + " Member Dashboard", "groupId": ga, "body": {}, "folderId": folders[1]["id"],
    })
    moved = owner.expect("Same-home move succeeds", "POST", f"/dashboards/{dashboards[1]['id']}/move", 200,
                         {"folderId": folders[1]["id"]})
    check("Same-home folderId", moved.get("dashboard", {}).get("folderId"), folders[1]["id"])
    for folder in (folders[0], folders[2]):
        owner.expect("Reject crosshome move", "POST", f"/dashboards/{dashboards[1]['id']}/move", 422,
                     {"folderId": folder["id"]})
        owner.expect("Reject crosshome create", "POST", "/dashboards", 422,
                     {"name": PREFIX + " Crosshome", "groupId": ga, "folderId": folder["id"], "body": {}})
    owner.expect("Reject crosshome child folder", "POST", "/dashboard-folders", 422,
                 {"name": PREFIX + " Crossfolder", "groupId": ga, "parentId": folders[2]["id"]})
    exact_ids("Space A folder list", listing(owner, "/dashboard-folders", group=ga), [folders[1]])
    check("Failed move leaves the folder unchanged", owner.expect("Read dashboard", "GET", f"/dashboards/{dashboards[1]['id']}")
          .get("dashboard", {}).get("folderId"), folders[1]["id"])

    datasets = {}
    column = {"name": "label", "nativeType": "text", "dataType": "text", "dimension": True,
              "filterable": True, "labels": {"en": "Label"}, "format": {}, "position": 0}
    dataset_cases = [("open", "", False, True), ("hidden", "", True, True),
                     ("grant-a", "", True, True), ("grant-b", "", True, True), ("origin-a", ga, True, True),
                     ("origin-b", gb, True, True), ("crossgrant-b", gb, True, True),
                     ("direct-b", gb, True, True), ("disabled", "", False, False)]
    dataset_cases += [(f"filler{i:02}", gb, True, True) for i in range(22)]
    for tag, home, restricted, enabled in dataset_cases:
        datasets[tag] = admin.create("/datasets", "dataset", {
            "slug": PREFIX + "-" + tag, "name": PREFIX + " Dataset " + tag,
            "kind": "table", "groupId": home, "restricted": restricted, "enabled": enabled,
            "columns": [column], "rows": [["fixture-" + tag]], "defaultLocale": "en",
        })
    for tag, kind, target in (("grant-a", "group", ga), ("grant-b", "group", gb), ("crossgrant-b", "group", ga),
                              ("direct-b", "user", users["member"]["id"])):
        admin.expect("Set validation grant", "PUT", f"/datasets/{datasets[tag]['id']}/grants", 200,
                     {"grants": [{"principalType": kind, "principalId": target}]})
    for tag in ("hidden", "grant-a", "origin-a"):
        outsider.expect("Reject unauthorized metadata access", "GET", f"/datasets/{datasets[tag]['id']}", 403)
        outsider.expect("Reject unauthorized management access", "GET", f"/datasets/{datasets[tag]['id']}?management=1", 403)
    for client, tag, query in ((admin, "hidden", ""), (member, "grant-a", "?group=" + ga),
                              (member, "open", ""), (outsider, "open", "")):
        metadata = client.expect("Metadata is readable", "GET", f"/datasets/{datasets[tag]['id']}" + query)
        check("Metadata excludes rows", bool(metadata.get("dataset", {}).get("rows")), False)
    management = admin.expect("management=1 reads stored rows", "GET", f"/datasets/{datasets['hidden']['id']}?management=1")
    check("Management rows are correct", management.get("dataset", {}).get("rows"), [["fixture-hidden"]])
    member.expect("Regular members cannot read management rows even with a grant", "GET",
                  f"/datasets/{datasets['grant-a']['id']}?management=1&group={ga}", 403)
    for client in (admin, member, outsider):
        response = listing(client, "/datasets")
        check("Dataset list excludes rows", any(item.get("rows") for item in response.get("items", [])), False)
    expected_a = [datasets[tag] for tag in ("open", "grant-a", "origin-a", "crossgrant-b")]
    page_a = listing(member, "/datasets", home=ga, pageSize=20)
    exact_ids("Home A first page is filtered in the database", page_a, expected_a)
    check("Home A first page includes all matches", len(page_a.get("items", [])), 4)
    expected_b = [datasets["open"], datasets["grant-b"], datasets["origin-b"], datasets["crossgrant-b"], datasets["direct-b"]]
    expected_b += [datasets[f"filler{i:02}"] for i in range(22)]
    exact_ids("Grant A does not expand space B", listing(member, "/datasets", home=gb), expected_b)
    exact_ids("Personal home does not borrow group A grants", listing(member, "/datasets", home=""),
              [datasets["open"], datasets["direct-b"]])
    exact_ids("Outsiders only see public datasets", listing(outsider, "/datasets"), [datasets["open"]])
    shape = member.expect("Shape accepts a queryable group", "GET", f"/datasets/{datasets['grant-a']['slug']}/shape?group={ga}")
    check("Shape exact slug", shape.get("dataset", {}).get("slug"), datasets["grant-a"]["slug"])
    check("Shape excludes rows", bool(shape.get("dataset", {}).get("rows")), False)
    member.expect("Shape does not borrow another group grant", "GET", f"/datasets/{datasets['grant-a']['slug']}/shape?group={gb}", 403)
    member.expect("Personal shape does not borrow group grants", "GET", f"/datasets/{datasets['grant-a']['slug']}/shape", 403)
    outsider.expect("Cannot read shape through a group without membership", "GET", f"/datasets/{datasets['grant-a']['slug']}/shape?group={ga}", 403)
    member.expect("Group B exclusive grant allows shape access in B", "GET", f"/datasets/{datasets['grant-b']['slug']}/shape?group={gb}")
    member.expect("Group B exclusive grant does not allow shape access in A", "GET", f"/datasets/{datasets['grant-b']['slug']}/shape?group={ga}", 403)

    provider = admin.create("/providers", "provider", {
        "slug": PREFIX + "-provider", "name": PREFIX + " Provider", "kind": "bedrock", "region": "us-east-1",
        "models": [{"id": "smoke-model", "displayName": "Smoke Model", "enabled": True,
                    "contextWindows": [{"label": "8K", "value": 8192}], "maxOutputTokens": 1024, "tools": True}],
    })
    agents = []
    for tag, home, visibility in (("Personal", "", "private"), ("Platform", "", "platform"),
                                  ("A", ga, "private"), ("B", gb, "private")):
        agents.append(owner.create("/agents", "agent", {
            "name": {"en": PREFIX + " Agent " + tag}, "description": {"en": "Smoke fixture"},
            "defaultLocale": "en", "providerId": provider["id"], "modelId": "smoke-model",
            "groupId": home, "visibility": visibility, "tools": [],
        }))
    exact_ids("Members can list public and shared agents", listing(member, "/agents"), agents[1:])
    exact_ids("Agent q server-side filter", listing(member, "/agents", q=PREFIX + " Agent B"), [agents[3]])
    exact_ids("Agent home server-side filter", listing(member, "/agents", home=ga), [agents[2]])
    exact_ids("Outsiders only see platform agents", listing(outsider, "/agents"), [agents[1]])

    documents = []
    for client, tag, home, visibility in ((member, "Personal", "", "private"), (owner, "A", ga, "private"),
                                         (owner, "B", gb, "private"), (outsider, "Public", "", "public"),
                                         (outsider, "Private", "", "private")):
        documents.append(client.create("/documents", "document", {
            "title": PREFIX + " Document " + tag, "slug": PREFIX + "-doc-" + tag.lower(),
            "body": "Test content returned only by the body endpoint", "groupId": home, "visibility": visibility,
        }))
    for home, expected in (("", documents[0]), (ga, documents[1]), (gb, documents[2])):
        response = member.expect("Read documents in one home", "GET", f"/documents?group={home}&page=1&pageSize=100")
        exact_ids("Document group filter", response, [expected])
        check("Document list excludes body", any("body" in item or "draftBody" in item for item in response.get("items", [])), False)
    restricted = outsider.expect("Read documents without space membership", "GET", f"/documents?group={ga}&pageSize=100")
    exact_ids("Document list excludes spaces without membership", restricted, [])
    public = member.expect("Public document is readable by ID", "GET", f"/documents/{documents[3]['id']}")
    check("Public document metadata excludes body", "body" in public.get("document", {}) or "draftBody" in public.get("document", {}), False)
    member.expect("Private document is not readable by another user", "GET", f"/documents/{documents[4]['id']}", 404)
    outsider.expect("Space document is not readable without membership", "GET", f"/documents/{documents[1]['id']}", 404)
    page = member.expect("Read document tree pagination", "GET", f"/documents?group={ga}&page=1&pageSize=1")
    check("Document tree pagination total", page.get("total"), 1)
    check("Document tree pagination rows", len(page.get("items", [])), 1)
    updated = member.expect("Personal profile update is allowed", "PATCH", "/auth/me", 200, {"name": PREFIX + " Updated Member"})
    check("Personal profile update changes the name", updated.get("user", {}).get("name"), PREFIX + " Updated Member")
    check("Personal profile update does not change the role", updated.get("user", {}).get("role"), "member")
    me = member.expect("Personal profile update persists", "GET", "/auth/me")
    check("Personal profile returns the updated name", me.get("user", {}).get("name"), PREFIX + " Updated Member")
    member.expect("Personal profile cannot submit role escalation fields", "PATCH", "/auth/me", 422, {"name": "Blocked", "role": "owner"})
    print("Fixtures " + json.dumps(dict(FIXTURES), ensure_ascii=False), flush=True)
    print("Space A " + ga + "; space B " + gb, flush=True)
    print("Visual acceptance accounts " + users["owner"]["username"] + " / " + users["member"]["username"], flush=True)
    print("Fixtures retained; no business code changed, no commits or pushes.", flush=True)


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, urllib.error.URLError, TimeoutError, KeyError) as error:
        print("BLOCKED " + str(error), flush=True)
        RESULTS.append(("Execution integrity", False))
    passed = sum(ok for _, ok in RESULTS)
    print(f"Summary total={len(RESULTS)} passed={passed} failed={len(RESULTS) - passed}", flush=True)
    sys.exit(0 if passed == len(RESULTS) else 1)
