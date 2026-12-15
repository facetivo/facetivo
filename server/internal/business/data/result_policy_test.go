package data

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestAgentDatasetToolsApplyPublishedResultPolicy(t *testing.T) {
	service, state := newDatasetGroupService(t)
	dataset := state.items["orders"]
	dataset.ResultMode = domain.DatasetResultAggregate
	ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{
		Actor: &domain.User{ID: "reader", Role: domain.RoleMember}, GroupID: "team",
	})
	described, err := NewDatasetDescribeTool(service).Invoke(ctx, json.RawMessage(`{"dataset":"orders"}`))
	if err != nil {
		t.Fatal(err)
	}
	shape := described.(datasetShape)
	if shape.ResultMode != dataset.ResultMode {
		t.Fatalf("agent shape omitted the result policy: %+v", shape)
	}
	_, err = NewDatasetAskTool(service).Invoke(ctx, json.RawMessage(`{"sql":"SELECT id FROM orders"}`))
	if err == nil || state.reads["cache"] != 0 {
		t.Fatalf("agent detail request reached the result cache: %v %v", err, state.reads)
	}
}

func TestValueEnumerationUsesExistingFieldPermissions(t *testing.T) {
	region := domain.DatasetColumn{Name: "region", DataType: datasource.TypeText, Dimension: true, Filterable: true}
	if !enumerableColumn(region) {
		t.Fatal("a filterable dimension must be enumerable")
	}
	region.Dimension = false
	if enumerableColumn(region) {
		t.Fatal("filter permission must not expose values of a hidden field")
	}
	region.Dimension, region.Filterable = true, false
	if enumerableColumn(region) {
		t.Fatal("a dimension still needs filter permission to be enumerated")
	}
}

func TestValueSearchChecksTheFieldBeforeMatching(t *testing.T) {
	service, store := newDatasetGroupService(t)
	actor := &domain.User{ID: "reader", Role: domain.RoleMember}
	orders := store.items["orders"]
	orders.Columns = append(orders.Columns,
		domain.DatasetColumn{Name: "hidden", DataType: "text", Filterable: true},
		domain.DatasetColumn{Name: "sku", DataType: "text", Dimension: true, Filterable: true})
	for _, tc := range []struct{ field, search, problem string }{
		{"hidden", "x", "field"},
		{"id", "123", "q"},
		{"sku", "a\x00b", "q"},
	} {
		_, err := service.columnValues(context.Background(), actor, orders.Slug, "team", "", tc.field, tc.search, 0)
		var failure *httpx.Error
		if !errors.As(err, &failure) || failure.Fields[tc.problem] == "" {
			t.Errorf("%s: expected invalid %s, got %v", tc.field, tc.problem, err)
		}
	}
	for _, text := range []string{"100%_off", "100xoff", "100% off"} {
		got, err := querylang.EvalLocal("text_contains", []any{text, "%_"})
		if err != nil || got != (text == "100%_off") {
			t.Errorf("literal search on %q = %v, %v", text, got, err)
		}
	}
}
