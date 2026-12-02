package schema

import (
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func Suggest(columns []datasource.Column) ([]domain.DatasetColumn, error) {
	if len(columns) > MaxColumnNodes {
		return nil, fmt.Errorf("Column schemas may contain at most %d nodes.", MaxColumnNodes)
	}
	suggested := make([]domain.DatasetColumn, 0, len(columns))
	nodes := 0
	for position, column := range columns {
		shape := column.Shape
		if shape == nil {
			shape = &datasource.TypeShape{Kind: column.DataType, NativeType: column.Type}
		}
		suggestion, err := suggestTypeShape(*shape, false, 1, &nodes)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", column.Name, err)
		}
		suggestion.Name, suggestion.NativeType, suggestion.Position = column.Name, column.Type, position
		suggested = append(suggested, suggestion)
	}
	return suggested, nil
}

// Saving must preserve the user's declarations rather than reapply type-based suggestions.
func suggestTypeShape(shape datasource.TypeShape, key bool, depth int, nodes *int) (domain.DatasetColumn, error) {
	if depth > maxDatasetColumnDepth || *nodes >= MaxColumnNodes {
		return domain.DatasetColumn{}, fmt.Errorf("Column schema exceeds %d levels or %d nodes.", maxDatasetColumnDepth, MaxColumnNodes)
	}
	*nodes++
	column := domain.DatasetColumn{NativeType: shape.NativeType, DataType: shape.Kind, Format: []byte("{}")}
	if key {
		return column, nil
	}
	column.Temporal, column.Dimension, column.Aggregatable = meaningOf(shape.Kind)
	column.Filterable = column.Temporal || column.Dimension || column.Aggregatable || isSet(shape.Kind)
	if shape.Fields != nil {
		if len(shape.Fields) > MaxColumnNodes-*nodes {
			return column, fmt.Errorf("Column schemas may contain at most %d nodes.", MaxColumnNodes)
		}
		column.Fields = make([]domain.DatasetColumn, 0, len(shape.Fields))
		for position, field := range shape.Fields {
			child, err := suggestTypeShape(field.Type, false, depth+1, nodes)
			if err != nil {
				return column, err
			}
			child.Name, child.Position = field.Name, position
			column.Fields = append(column.Fields, child)
		}
	}
	for _, child := range []struct {
		source *datasource.TypeShape
		dest   **domain.DatasetColumn
		key    bool
	}{
		{shape.Element, &column.Element, false}, {shape.Key, &column.Key, true}, {shape.Value, &column.Value, false},
	} {
		if child.source == nil {
			continue
		}
		nested, err := suggestTypeShape(*child.source, child.key, depth+1, nodes)
		if err != nil {
			return column, err
		}
		*child.dest = &nested
	}
	return column, nil
}
