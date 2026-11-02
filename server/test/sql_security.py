"""Run SQL authorization checks against the existing PG and StarRocks demo sources.

Creates only uniquely named test datasets, removes them by their returned IDs, and
never changes an existing declaration, password, role or source table.
"""
import argparse
import http.cookiejar
import json
import os
import sys
import urllib.error
import urllib.request
import uuid
from pathlib import Path


class Client:
    def __init__(self, base):
        self.base = base.rstrip("/")
        self.opener = urllib.request.build_opener(
            urllib.request.ProxyHandler({}),
            urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
        )

    def call(self, method, path, body=None):
        data = None if body is None else json.dumps(body).encode()
        request = urllib.request.Request(self.base + path, data=data, method=method)
        if data is not None:
            request.add_header("Content-Type", "application/json")
        try:
            with self.opener.open(request, timeout=90) as response:
                return response.status, json.loads(response.read() or b"null")
        except urllib.error.HTTPError as error:
            raw = error.read()
            try:
                return error.code, json.loads(raw)
            except ValueError:
                return error.code, {"body": raw.decode(errors="replace")}

    def login(self, identifier, password):
        status, body = self.call("POST", "/auth/login", {"identifier": identifier, "password": password})
        if status != 200:
            raise RuntimeError(f"Login failed ({identifier}): {status}, {body}")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--base", default="http://127.0.0.1:8080/api")
    parser.add_argument("--output")
    args = parser.parse_args()
    admin, reader = Client(args.base), Client(args.base)
    admin.login(os.environ.get("SQL_TEST_ADMIN", "admin"), os.environ.get("SQL_TEST_ADMIN_PASSWORD", "foobarbaz"))
    reader.login(os.environ.get("SQL_TEST_READER", "member1"), os.environ.get("SQL_TEST_READER_PASSWORD", "foobarbaz"))
    checks, created = [], []
    prefix = "test-sql-security-" + uuid.uuid4().hex[:10]

    def check(name, client, method, path, request, status, rows=None, cached=None, field=None):
        actual, body = client.call(method, path, request)
        errors = []
        if actual != status:
            errors.append(f"HTTP {actual}, expected {status}")
        if rows is not None and body.get("rows") != rows:
            errors.append(f"rows={body.get('rows')!r}, expected {rows!r}")
        if cached is not None and body.get("cached") is not cached:
            errors.append(f"cached={body.get('cached')!r}, expected {cached!r}")
        fields = body.get("error", {}).get("fields", {})
        if field is not None and not any(key == field or key.startswith(field + ".") for key in fields):
            errors.append(f"expected error field {field!r}, got {list(fields)!r}")
        entry = {"name": name, "passed": not errors, "status": actual, "errors": errors,
                 "sql": body.get("sql"), "rows": body.get("rows"), "cached": body.get("cached"), "fields": fields}
        checks.append(entry)
        print(("PASS " if not errors else "FAIL ") + name + (" | " + "; ".join(errors) if errors else ""), file=sys.stderr)
        return body

    def ask(name, sql, status=200, rows=None, cached=None, field=None):
        return check(name, reader, "POST", "/datasets/ask", {"sql": sql}, status, rows, cached, field)

    def create(suffix, source, columns, statement="", table="", measures=None):
        slug = prefix + "-" + suffix
        body = {"slug": slug, "name": "[test] SQL security " + suffix,
                "origin": "admin", "dataSourceId": source,
                "kind": "virtual" if statement else "physical", "statement": statement,
                "schema": "analytics" if table else "", "table": table,
                "columns": columns, "measures": measures or [], "answerTtlSeconds": 60}
        status, response = admin.call("POST", "/datasets", body)
        if status != 201:
            raise RuntimeError(f"Test dataset creation failed: {status}, {response}")
        dataset = response["dataset"]
        created.append({"id": dataset["id"], "version": dataset["version"], "slug": slug})
        return slug, dataset

    try:
        status, result = admin.call("GET", "/datasets")
        if status != 200:
            raise RuntimeError(f"Dataset catalogue unavailable: {status}")
        items = {item["slug"]: item for item in result["items"]}
        pg_status, pg = admin.call("GET", "/datasets/" + items["shop-orders-pg"]["id"])
        sr_status, sr = admin.call("GET", "/datasets/" + items["user-cohorts-sr"]["id"])
        if pg_status != 200 or sr_status != 200:
            raise RuntimeError("Demo dataset metadata unavailable")
        pg_id, sr_id = pg["dataset"]["dataSourceId"], sr["dataset"]["dataSourceId"]
        bits, _ = create("bits", sr_id, [
            {"name": "cohort", "dataType": "text", "dimension": True, "filterable": True},
            {"name": "users", "dataType": "bitmap", "filterable": True, "joinable": True},
        ], table="user_cohorts", measures=[{"name": "approved_count", "expression": "bitmap_count(bitmap_union(users))"}])
        denied_bits, _ = create("blocked", sr_id, [
            {"name": "cohort", "dataType": "text", "dimension": True, "filterable": True},
            {"name": "users", "dataType": "bitmap", "filterable": True, "joinable": False},
        ], table="user_cohorts")
        uid, _ = create("uid", sr_id, [{"name": "uid", "dataType": "number", "joinable": True}], statement="select 42 as uid")
        duplicate_sql = "select 1 as k, 10 as amount union all select 1 as k, 20 as amount"
        lhs, _ = create("lhs", pg_id, [
            {"name": "k", "dataType": "number", "joinable": True},
            {"name": "amount", "dataType": "number", "aggregatable": True},
        ], statement=duplicate_sql)
        rhs, _ = create("rhs", pg_id, [{"name": "k", "dataType": "number", "joinable": True}],
                        statement="select 1 as k union all select 1 as k")

        ask("PG grouped count", 'select region, count(*) as n from "shop-orders-pg" group by 1 order by 1', rows=[["ap-south", 200], ["eu-west", 200], ["us-east", 200]])
        ask("SR approved bitmap measure", f'select cohort, approved_count from "{bits}" group by 1 order by 1', rows=[["regular", 200], ["trial", 200], ["vip", 200]])
        ask("HLL approved measure", 'select k, distinct_h from "hll-demo" group by 1 order by 1', rows=[[1, 2], [2, 1]])
        ask("Array membership", 'select count(*) as n from "shop-orders-pg" where array_contains(tags, \'tag-3\')')
        ask("Internal-only ID cannot be displayed", 'select x.k from (select order_id as k from "shop-orders-pg") x', 422, field="select[0]")
        ask("Internal group cannot enumerate IDs", 'select count(*) as n from (select order_id from "shop-orders-pg" group by 1) x', 422, field="from.query.select[0]")
        ask("Internal unrestricted transport", 'select count(*) as n from (select internal_note from "shop-orders-pg") x', rows=[[600]])
        ask("Transport cannot authorize filtering", 'select count(*) as n from (select internal_note as secret from "shop-orders-pg") x where x.secret = \'foobarbaz\'', 422, field="where[0]")
        ask("Aggregate cannot waive sibling", 'select sum(quantity) + length(internal_note) as n from "shop-orders-pg"', 422, field="select[0]")
        ask("Count cannot waive secret CASE", 'select count(case when internal_note = \'foobarbaz\' then 1 end) as n from "shop-orders-pg"', 422)
        bitmap_join = f'select count(*) as matched from "{uid}" u join (select bitmap_union(users) as bm from "{bits}" where cohort = \'vip\') b on bitmap_contains(b.bm, u.uid)'
        ask("Bitmap UNION retains allowed joinable", bitmap_join, rows=[[1]])
        ask("Bitmap UNION retains denied joinable", bitmap_join.replace(bits, denied_bits), 422)
        ask("Two bitmap sources must both allow ON", f'select count(*) as matched from "{uid}" u join (select bitmap_and(a.users, b.users) as bm from "{bits}" a cross join "{denied_bits}" b) v on bitmap_contains(v.bm, u.uid)', 422)
        ask("Direct bitmap ON", f'select count(*) as matched from "{uid}" u join "{bits}" b on bitmap_contains(b.users, u.uid)', rows=[[1]])
        ask("Bitmap cannot be final output", f'select b.bm from (select bitmap_union(users) as bm from "{bits}") b', 422, field="select[0]")
        ask("CASE cannot disguise bitmap", f'select case when true then bitmap_union(users) else bitmap_union(users) end as bm from "{bits}"', 422, field="select[0]")
        ask("COALESCE cannot disguise bitmap", f'select coalesce(bitmap_union(users), bitmap_union(users)) as bm from "{bits}"', 422, field="select[0]")
        ask("Row multiplicity preserved", f'select sum(a.amount) as total from "{lhs}" a join "{rhs}" b on a.k = b.k', rows=[[60]])
        ask("Two raw joins preserve multiplicity", f'select sum(a.amount) as total from "{lhs}" a join "{rhs}" b on a.k = b.k join "{rhs}" c on b.k = c.k', rows=[[120]])
        ask("Arithmetic parentheses preserved", f'select sum((amount + 1) * 2) as total from "{lhs}"', rows=[[64]])
        ask("Statistical CASE requires filtering permission", f'select sum(case when amount > 0 then amount else 0 end) as total from "{lhs}"', 422)
        ask("Nested CASE cannot hide filtering obligation", f'select sum(x.value) as total from (select case when amount > 0 then amount else 0 end as value from "{lhs}") x', 422)
        ask("Three nested CASE aliases cannot hide obligation", f'select sum(z.value) as total from (select y.value from (select x.value from (select case when amount > 0 then amount else 0 end as value from "{lhs}") x) y) z', 422)
        ask("Authorized CASE remains usable", 'select sum(case when amount > 0 then amount else 0 end) as total from "shop-orders-pg"')
        ask("EXISTS refused", 'select region from "shop-orders-pg" where exists (select 1 from "paid-orders-pg")', 422, field="sql")
        ask("IN subquery refused", 'select region from "shop-orders-pg" where order_id in (select order_id from "paid-orders-pg")', 422, field="sql")
        ask("Unknown function refused", 'select foobarbaz(region) as value from "shop-orders-pg"', 422)
        ask("Wrong bitmap argument refused", 'select bitmap_union(region) as bm from "shop-orders-pg"', 422)
        ask("COUNT extra arguments refused", 'select count(region, channel) as n from "shop-orders-pg"', 422)
        ask("LIMIT zero cannot expand into 1000", 'select region from "shop-orders-pg" limit 0', 422, field="sql")
        check("Old tree says use SQL", reader, "POST", "/datasets/ask", {"from": {"dataset": "shop-orders-pg"}, "select": []}, 422, field="sql")
        check("Member cannot create declaration", reader, "POST", "/datasets", {"slug": prefix + "-not-created", "origin": "workbench"}, 403)
        check("Member cannot edit declaration", reader, "PATCH", "/datasets/" + created[0]["id"], {"expectedVersion": created[0]["version"]}, 403)
        check("Member cannot preview arbitrary table", reader, "POST", "/datasets/preview", {"dataSourceId": pg_id, "kind": "physical", "table": "shop_orders", "schema": "analytics"}, 403)
        check("Member cannot introspect arbitrary source", reader, "POST", "/datasets/suggest", {"dataSourceId": pg_id, "kind": "physical", "table": "shop_orders", "schema": "analytics"}, 403)
        cache_sql = f'select sum(amount) as total from "{lhs}"'
        ask("Cache first checked query", cache_sql, rows=[[30]], cached=False)
        ask("Cache normalizes spelling", f' SELECT SUM( `amount` ) AS `total` FROM `{lhs}` ', rows=[[30]], cached=True)
        current = next(entry for entry in created if entry["slug"] == lhs)
        status, response = admin.call("PATCH", "/datasets/" + current["id"], {"slug": lhs, "name": "[test] SQL security changed", "origin": "admin", "dataSourceId": pg_id,
            "kind": "virtual", "statement": "select 1 as k, 40 as amount", "expectedVersion": current["version"]})
        if status != 200:
            raise RuntimeError(f"Test definition update failed: {status}, {response}")
        current["version"] = response["dataset"]["version"]
        ask("Cache separates definition versions", cache_sql, rows=[[40]], cached=False)
    finally:
        for item in reversed(created):
            status, body = admin.call("DELETE", "/datasets/" + item["id"] + "?version=" + str(item["version"]))
            # Deletion is exact-ID only; verify the endpoint's result instead of hiding failures.
            passed = status in (200, 204)
            checks.append({"name": "Cleanup " + item["slug"], "passed": passed, "status": status, "id": item["id"], "errors": [] if passed else [body]})
            print(("PASS " if passed else "FAIL ") + "cleanup " + item["id"], file=sys.stderr)
        report = {"passed": all(entry["passed"] for entry in checks), "checks": checks,
                  "scope": "field-use authorization; excludes anonymity, differencing and side channels"}
        if args.output:
            Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
        print(json.dumps({"passed": report["passed"], "total": len(checks), "failed": sum(not entry["passed"] for entry in checks)}, ensure_ascii=False))
    return 0 if report["passed"] else 1


if __name__ == "__main__":
    sys.exit(main())
