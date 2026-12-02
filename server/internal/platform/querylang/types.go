package querylang

import (
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// IsScalar reports whether this value can be carried as a scalar between query levels.
func IsScalar(kind string) bool {
	switch kind {
	case domain.TypeNull, datasource.TypeText, datasource.TypeNumber, datasource.TypeBoolean, datasource.TypeDate, datasource.TypeDateTime, datasource.TypeTime, datasource.TypeInstant:
		return true
	default:
		return false
	}
}

// IsAggregateState reports whether a logical type stores an intermediate aggregate state.
func IsAggregateState(dataType string) bool {
	switch dataType {
	case datasource.TypeBitmap, datasource.TypeHLL, datasource.TypePercentile:
		return true
	}
	return false
}
