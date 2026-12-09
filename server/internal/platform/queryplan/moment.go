package queryplan

import (
	"encoding/json"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// Moment is how a column stores a point in time, which decides how it has to be read before it can
// be rounded. A datetime is one already; a text holds one written out; a number holds an instant.
type Moment struct {
	// DataType is the column's classification, and it is what says whether the value is an
	// `instant` — a moment every clock agrees on — or a `datetime`, a reading of some clock. No
	// other field repeats that: a second answer could disagree with the type.
	DataType string
	// Layout is the Go layout a text or number column writes its moments in, such as `2006010215`.
	Layout string
	// EpochUnit is what an epoch number counts: s, ms, us or ns.
	EpochUnit string
	// Zone is the IANA name of the zone whose clock a reading came from — what a person declared
	// because no type can say it. Empty means nobody has said, and the statement is written exactly
	// as it was before. An instant does not need it: its zone is already in the value.
	Zone string
	// Target is the zone this expression is being read in — a panel's timezone, or a zone a
	// statement asked for. Empty means no conversion.
	Target string
}

// MomentOf reads the time storage declared for a dataset field.
func MomentOf(column domain.DatasetColumn) Moment {
	at := Moment{DataType: column.DataType}
	if column.DataType == datasource.TypeDateTime {
		at.Zone = column.TimeZone()
	}
	var bag map[string]any
	if len(column.Format) > 0 {
		_ = json.Unmarshal(column.Format, &bag)
	}
	if layout, ok := bag["layout"].(string); ok {
		at.Layout = layout
		if column.DataType == datasource.TypeNumber && layout != "" {
			at.Zone = column.TimeZone()
			if at.Zone == "" {
				at.Zone = "UTC"
			}
		}
	}
	if unit, ok := bag["unit"].(string); ok {
		at.EpochUnit = unit
	}
	return at
}
