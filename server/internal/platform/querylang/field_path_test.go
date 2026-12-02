package querylang

import (
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestResolveDatasetFieldMapValuesUseDeclaredTypesAndPermissions(t *testing.T) {
	dataset := &domain.Dataset{Columns: []domain.DatasetColumn{
		{Name: "attrs", DataType: "map", AllowMapKeys: true, Key: &domain.DatasetColumn{DataType: "text"},
			Value: &domain.DatasetColumn{DataType: "struct", Fields: []domain.DatasetColumn{
				{Name: "units", DataType: "number", Aggregatable: true},
				{Name: "scores", DataType: "map", Key: &domain.DatasetColumn{DataType: "number"}, Value: &domain.DatasetColumn{DataType: "number", Filterable: true}},
			}}},
		{Name: "items", DataType: "array", Element: &domain.DatasetColumn{DataType: "number"}},
	}}
	column, expr, ok := ResolveDatasetField(dataset, `attrs["a\u003ab\u0040x.[]\"雪"].units`)
	if !ok || !column.Aggregatable || column.Filterable || column.AllowMapKeys || expr.Kind != domain.ExprField || expr.Args[0].Kind != domain.ExprIndex || expr.Args[0].Args[1].Value != `a:b@x.[]"雪` {
		t.Fatalf("unexpected field or permission: %#v %#v", column, expr)
	}
	column, expr, ok = ResolveDatasetField(dataset, `attrs[""].scores[number "9007199254740993"]`)
	if !ok || !column.Filterable || column.AllowMapKeys || expr.Args[1].Value != "9007199254740993" {
		t.Fatalf("nested map key was changed: %#v %#v", column, expr)
	}
	for _, path := range []string{`attrs[number "1"].units`, `attrs["x"].scores[number "1+2"]`, `attrs["x"].missing`, `attrs["x"].units["x"]`, `items[number "1"]`} {
		if _, _, ok := ResolveDatasetField(dataset, path); ok {
			t.Errorf("resolved undeclared or mistyped path %s", path)
		}
	}
}
