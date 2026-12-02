package schema

import (
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/querylang"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// meaningOf is what a type suggests, before anybody says otherwise. Deliberately one-sided:
// a numeric column is offered as a quantity and not as a dimension, because an amount in a result
// is rarely the answer, and the flag is editable — the stored answer always wins.
//
// A time suggests all three: a point in time is filtered by, shown raw and aggregated (min, max)
// as a matter of course. The grain it is bucketed into is a query-time decision, not a property.
func meaningOf(dataType string) (temporal, dimension, aggregatable bool) {
	switch dataType {
	case datasource.TypeDate, datasource.TypeTime, datasource.TypeDateTime, datasource.TypeInstant:
		return true, true, true
	case datasource.TypeNumber:
		return false, false, true
	case datasource.TypeText, datasource.TypeBoolean:
		return false, true, false
	}
	// An aggregate state is not a value, and json/array are not things a group is made of: all of
	// them are listed and described, and none of them may be picked.
	return false, false, false
}

// mapFlagConflict keeps the value kind's decision from silently rewriting a form. A map's flags
// describe what a lookup releases, so the reader has no flag to set; saying so is better than
// ticking three boxes and finding them changed after a save.
func mapFlagConflict(column domain.DatasetColumn) string {
	shape, ok := datasource.MapShapeOf(column.DataType)
	if !ok {
		if column.AllowMapKeys {
			return fmt.Sprintf("%q is not a map, so it has no keys to list.", column.Name)
		}
		return ""
	}
	want := NormalizeLegacyFlags(domain.DatasetColumn{DataType: column.DataType})
	// A tick that the value kind would clear is a lost opinion; a flag it adds is only an implied
	// one, and filling those in is what lets a column read from the engine be saved unchanged.
	lost := (column.Temporal && !want.Temporal) ||
		(column.Dimension && !want.Dimension) || (column.Filterable && !want.Filterable) ||
		(column.Aggregatable && !want.Aggregatable)
	if lost {
		return fmt.Sprintf(
			"%q is a map of %s values: its flags follow that value kind (dimension=%t, filterable=%t, aggregatable=%t), not the form.",
			column.Name, shape.Value, want.Dimension, want.Filterable, want.Aggregatable)
	}
	return ""
}

// stateFlagConflict is what a form must be told when it asks an aggregate state to be a value.
// NormalizeLegacyFlags still clears those flags for a row read back from the engine; this is only about
// an opinion somebody actually sent, which must never be dropped without saying so.
func stateFlagConflict(column domain.DatasetColumn) string {
	if !querylang.IsAggregateState(column.DataType) {
		return ""
	}
	asked := make([]string, 0, 4)
	if column.Temporal {
		asked = append(asked, "temporal")
	}
	if column.Dimension {
		asked = append(asked, "dimension")
	}
	// A set's size is a statistic of its own: counting a bitmap column is what its authorization
	// means, so `aggregatable` is not a conflict for a bitmap. The other two states still are.
	if column.Aggregatable && !isSet(column.DataType) {
		asked = append(asked, "aggregatable")
	}
	if !isSet(column.DataType) && column.Filterable {
		asked = append(asked, "filterable")
	}
	if len(asked) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"%q is a %s; %s cannot be set on it. To count it, declare a measure that merges the state.",
		column.Name, column.DataType, strings.Join(asked, ", "))
}

// NormalizeLegacyFlags is what a column's flags end as, once its type has had its say. A form sends an
// opinion; two kinds of type overrule it, and both are overruled the same way every time so that a
// saved dataset cannot hold a column nobody can reason about.
//
// It is a function of the column alone, which is why it is here rather than inline: the rule is the
// interesting part, and the rules in this file are tested without a database.
func NormalizeLegacyFlags(column domain.DatasetColumn) domain.DatasetColumn {
	if HasChildren(column) || column.DataType == "struct" || column.DataType == "map" {
		return column
	}
	// A map's flags describe what a lookup releases, not the whole map: the map itself is opaque and
	// can never be shown, grouped or compared. Its value kind decides whether `element_at` yields
	// something that may be added up, or something that may be shown as a value.
	if shape, ok := datasource.MapShapeOf(column.DataType); ok {
		column.Temporal = false
		column.Dimension, column.Filterable, column.Aggregatable = false, false, false
		switch shape.Value {
		case datasource.TypeNumber:
			column.Filterable, column.Aggregatable = true, true
		case datasource.TypeText, datasource.TypeBoolean,
			datasource.TypeDate, datasource.TypeTime, datasource.TypeDateTime, datasource.TypeInstant:
			column.Filterable, column.Dimension = true, true
		}
		return column
	}
	// A time carries the other three with it: a temporal column with "aggregatable: false" is a
	// contradiction somebody would later have to reason about.
	if column.Temporal && !querylang.IsAggregateState(column.DataType) {
		column.Filterable, column.Dimension, column.Aggregatable = true, true, true
	}
	// A state is never a value, and the database refuses a row that says otherwise (see the
	// migration's CHECK). A bitmap keeps one thing: it may be compared, because membership is the
	// only question a set can answer — `contains` is how a cohort is asked about, and a column that
	// may not carry a condition is a column the platform stores and cannot ask about. Its size is
	// the second question, which is what `aggregatable` authorizes (`bitmap_count`, intersections).
	// An HLL and a percentile have neither: a measure merges them into a number, and that is all.
	if querylang.IsAggregateState(column.DataType) {
		// A state is never a value. A bitmap keeps one thing — it may be compared, because membership
		// is the only question a set answers; an hll and a percentile keep nothing.
		//
		// Of the three, only a bitmap may be aggregated: counting a set is a statistic of the set,
		// and one a condition may also use. An hll and a percentile are merged by a measure only.
		column.Temporal, column.Dimension = false, false
		column.Format = []byte("{}")
		// A bitmap is the one state with a statistic of its own — its size — so its `aggregatable`
		// is kept as declared. An hll and a percentile are only ever merged by a measure.
		if !isSet(column.DataType) {
			column.Aggregatable, column.Filterable = false, false
		}
	}
	// A dimension is a value a question may name: grouped by and shown — which reveals every value
	// it holds, and therefore reveals more than any predicate on it. So comparison follows: a column
	// that may be printed may be compared. Whether it may be joined is not this column's to say.
	if column.Dimension {
		column.Filterable = true
	}
	return column
}

// isSet is the one state that answers a question about itself: a bitmap may say whether a value
// belongs to it, which is what `contains` asks. The other two are only ever merged into a number.
func isSet(dataType string) bool {
	return dataType == datasource.TypeBitmap
}
