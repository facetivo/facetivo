package data

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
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
