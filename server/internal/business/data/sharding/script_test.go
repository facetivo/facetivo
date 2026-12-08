package sharding

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestRouteResolvesAnExactAllowlistEntry(t *testing.T) {
	var scripts Scripts
	const code = `def route(table, keys):
    region = str(hash(keys["region"]) % 2)
    bucket = str(keys["tenant_id"] % 2)
    return {"datasource": "orders-" + bucket, "catalog": "catalog-" + region,
            "database": "sales", "table": "orders_" + keys["month"].replace("-", "")}
`
	route, err := scripts.Compile(code)
	if err != nil {
		t.Fatal(err)
	}
	if reused, err := scripts.Compile(code); err != nil || reused != route {
		t.Fatalf("compiled route was not reused: %v", err)
	}
	keys := []string{"region", "tenant_id", "month"}
	values := map[string]Value{"region": {"text", "a"}, "tenant_id": {"number", "9007199254740993"}, "month": {"text", "2026-12"}}
	allowed := domain.ShardTable{DataSourceID: "stable-id", ShardCoordinate: domain.ShardCoordinate{
		DataSource: "orders-1", Catalog: "catalog-1", Database: "sales", Table: "orders_202612",
	}}
	wrongCatalog := allowed
	wrongCatalog.Catalog = "catalog-0"
	if _, err := Resolve(t.Context(), route, "orders", keys, values, []domain.ShardTable{wrongCatalog}); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("wrong catalog was accepted: %v", err)
	}
	selected, err := Resolve(t.Context(), route, "orders", keys, values, []domain.ShardTable{wrongCatalog, allowed})
	if err != nil || selected != allowed {
		t.Fatalf("wrong route selected: %+v, %v", selected, err)
	}
}

func TestRouteRejectsImportsWrongReturnAndExcessSteps(t *testing.T) {
	var scripts Scripts
	for _, code := range []string{
		"load('os.star', 'read')\ndef route(keys): return read('config')",
		"def route(table, keys, extra): return None",
		"def route(keys): return crc32(keys['region'])",
	} {
		if _, err := scripts.Compile(code); err == nil {
			t.Fatalf("invalid script compiled: %s", code)
		}
	}
	for _, sample := range []struct{ code, message string }{
		{"def route(keys): return [{'datasource': 'orders'}]", "one table"},
		{"def route(keys): return {'datasource': 'orders', 'table': 'orders'}", "database"},
		{"def route(keys):\n    for i in range(100000):\n        continue\n    return {}", "too many steps"},
	} {
		route, err := scripts.Compile(sample.code)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Resolve(t.Context(), route, "orders", nil, nil, nil); err == nil || !strings.Contains(err.Error(), sample.message) {
			t.Fatalf("expected %q, got %v", sample.message, err)
		}
	}
}
