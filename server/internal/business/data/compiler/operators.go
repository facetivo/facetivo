package compiler

import (
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

const (
	askDefaultLimit = 1000
	// MaxRows caps the outer result of a governed question.
	MaxRows = 20000
)

// Grains depend on the declared temporal representation. Text can be sliced by calendar prefix.
func grainsFor(column domain.DatasetColumn) []string {
	if !column.Temporal {
		return nil
	}
	switch column.DataType {
	case datasource.TypeDate:
		return []string{domain.GrainDay, domain.GrainWeek, domain.GrainMonth, domain.GrainQuarter, domain.GrainYear}
	case datasource.TypeTime:
		return []string{domain.GrainSecond, domain.GrainMinute, domain.GrainHour}
	case datasource.TypeDateTime, datasource.TypeInstant, datasource.TypeNumber:
		return domain.Grains()
	case datasource.TypeText:
		return []string{domain.GrainDay, domain.GrainMonth, domain.GrainYear}
	}
	return nil
}
func grainFits(column domain.DatasetColumn, grain string) bool {
	for _, one := range grainsFor(column) {
		if one == grain {
			return true
		}
	}
	return false
}
func knownOp(op string) bool {
	for _, one := range domain.Ops() {
		if one == op {
			return true
		}
	}
	return false
}
func oneSided(op string) bool {
	return op == domain.OpNot || op == domain.OpIsNull || op == domain.OpIsNotNull
}

func prefixedFields(prefix string, fields map[string]string) map[string]string {
	out := make(map[string]string, len(fields))
	for path, message := range fields {
		if path != "" {
			path = "." + path
		}
		out[prefix+path] = message
	}
	return out
}

func clampLimit(asked int) int {
	if asked <= 0 {
		return askDefaultLimit
	}
	if asked > MaxRows {
		return MaxRows
	}
	return asked
}

func clampOffset(asked int) int {
	if asked < 0 {
		return 0
	}
	return asked
}

func selectionKey(one domain.Select) string {
	if key := strings.TrimSpace(one.Key); key != "" {
		return key
	}
	if key := strings.TrimSpace(one.As); key != "" {
		return key
	}
	return strings.TrimSpace(one.Expr.OutputName())
}
