package compiler

import (
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

func orderedComparison(op string) bool {
	return op == domain.OpGt || op == domain.OpGte || op == domain.OpLt || op == domain.OpLte
}

// Only fixed-width numeric calendar components in chronological order make their stored order
// usable as time order. Require a contiguous prefix, so e.g. YYYYDD cannot stand in for a date.
func sortableMoment(moment queryplan.Moment) bool {
	if moment.Layout == "" {
		return true
	}
	layout := moment.Layout
	components := []string{"2006", "01", "02", "15", "04", "05"}
	for i, part := range components {
		layout = strings.TrimLeft(layout, "-_/ :.T")
		if layout == "" {
			return i != 0
		}
		if !strings.HasPrefix(layout, part) {
			return false
		}
		layout = layout[len(part):]
	}
	return layout == "" || (strings.HasPrefix(layout, ".") && len(layout) <= 10 && strings.Trim(layout[1:], "0") == "")
}

// bindTimeBoundary converts a comparison literal before shard routing reads the predicate.
func bindTimeBoundary(literal domain.Expr, value *expression, column expression) error {
	if literal.Kind != domain.ExprLiteral {
		return nil
	}
	at := column.moment
	if at.DataType == "" {
		at.DataType = column.returns
	}
	_, typedTime := queryplan.TemporalLiteralLayout(literal.Type, literal.Value)
	storedNumber := literal.Type == datasource.TypeText && at.DataType == datasource.TypeNumber && at.Layout != ""
	if !typedTime && !storedNumber {
		return nil
	}
	if at.Layout == "" && at.EpochUnit == "" && at.DataType != datasource.TypeText {
		return nil
	}
	if at.Zone == "" && column.field != nil {
		at.Zone = column.field.column.TimeZone()
	}
	boundary, err := queryplan.EncodeTimeBoundary(*value.plan, at)
	if err != nil {
		return err
	}
	value.plan, value.returns = &boundary, boundary.Type
	return nil
}
