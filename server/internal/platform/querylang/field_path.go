package querylang

import (
	"encoding/json"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// ResolveDatasetField resolves a panel reference against the published schema. The reference can
// traverse structs and select map values by a typed literal. The compiler checks how it is used.
func ResolveDatasetField(dataset *domain.Dataset, path string) (domain.DatasetColumn, domain.Expr, bool) {
	return ResolveDatasetFieldWithArrays(dataset, path, nil)
}

// ResolveDatasetFieldWithArrays also follows [] into array elements registered by the caller.
// The map keys are array paths, without their final [].
func ResolveDatasetFieldWithArrays(dataset *domain.Dataset, path string, arrays map[string]domain.Expr) (domain.DatasetColumn, domain.Expr, bool) {
	name, rest := fieldName(path)
	column, ok := namedField(dataset.Columns, name)
	expr := domain.Expr{Kind: domain.ExprColumn, Name: name}
	for ok && rest != "" {
		switch rest[0] {
		case '.':
			if column.DataType != datasource.TypeStruct {
				return domain.DatasetColumn{}, domain.Expr{}, false
			}
			name, rest = fieldName(rest[1:])
			column, ok = namedField(column.Fields, name)
			expr = domain.Expr{Kind: domain.ExprField, Field: name, Args: []domain.Expr{expr}}
		case '[':
			if after, element := strings.CutPrefix(rest, "[]"); element {
				var binding domain.Expr
				binding, ok = arrays[path[:len(path)-len(rest)]]
				if !ok || column.DataType != datasource.TypeArray || column.Element == nil {
					return domain.DatasetColumn{}, domain.Expr{}, false
				}
				column, expr, rest = *column.Element, binding, after
				continue
			}
			var key domain.Expr
			key, rest, ok = mapSelector(rest[1:])
			if ok {
				column, ok = mapValue(column, key.Type)
				expr = domain.Expr{Kind: domain.ExprIndex, Args: []domain.Expr{expr, key}}
			}
		default:
			ok = false
		}
	}
	return column, expr, ok
}

func fieldName(path string) (string, string) {
	if at := strings.IndexAny(path, ".[]"); at >= 0 {
		return path[:at], path[at:]
	}
	return path, ""
}

func namedField(columns []domain.DatasetColumn, name string) (domain.DatasetColumn, bool) {
	for _, column := range columns {
		if column.Name == name {
			return column, true
		}
	}
	return domain.DatasetColumn{}, false
}

func mapSelector(path string) (domain.Expr, string, bool) {
	kind := datasource.TypeText
	if !strings.HasPrefix(path, `"`) {
		var ok bool
		kind, path, ok = strings.Cut(path, " ")
		if !ok || !IsScalar(kind) || kind == domain.TypeNull || !strings.HasPrefix(path, `"`) {
			return domain.Expr{}, "", false
		}
	}
	var value string
	reader := json.NewDecoder(strings.NewReader(path))
	if err := reader.Decode(&value); err != nil || !ValidLiteral(kind, value) {
		return domain.Expr{}, "", false
	}
	rest, ok := strings.CutPrefix(path[reader.InputOffset():], "]")
	return domain.Expr{Kind: domain.ExprLiteral, Type: kind, Value: value}, rest, ok
}

func mapValue(column domain.DatasetColumn, keyType string) (domain.DatasetColumn, bool) {
	if column.DataType == datasource.TypeMap && column.Key != nil && column.Value != nil && column.Key.DataType == keyType {
		return *column.Value, true
	}
	if shape, ok := datasource.MapShapeOf(column.DataType); ok && shape.Key == keyType {
		column.DataType = shape.Value
		column.AllowMapKeys = false
		return column, true
	}
	return domain.DatasetColumn{}, false
}
