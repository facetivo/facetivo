package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// How a time is stored in a column whose type does not say. A layout is a Go layout — written the
// way the value looks, so `20060102` needs no vocabulary to read — and an epoch needs its unit.
const (
	timeKindLayout = "layout"
	timeKindEpoch  = "epoch"
)

var (
	epochUnits = map[string]bool{"s": true, "ms": true, "us": true, "ns": true}
	// Any of these makes a layout a layout rather than a piece of text: they are Go's reference
	// values, and one of them being present is what says "this describes a time".
	layoutParts = []string{"2006", "06", "01", "02", "15", "03", "04", "05", "Jan", "January",
		"Mon", "Monday", "PM", "pm", "Z07", "-0700", ".000", ".999"}
)

// hasLayoutPart says whether a string is a layout at all. Deliberately not a full parser: whether
// the fields run in time order is the editor's to warn about — out of order, a range filter returns
// the wrong rows, which is a correctness question and not one this check can settle — and the
// person may have a reason the platform does not know.
func hasLayoutPart(layout string) bool {
	for _, part := range layoutParts {
		if strings.Contains(layout, part) {
			return true
		}
	}
	return false
}

// isMoment is whether a column holds a point in time, by its classification rather than by the
// spelling of the engine's name for it. `timestamptz`, `DATETIME` and a Go layout on a varchar all
// answer yes; `int8` and `varchar` answer no until somebody says the value is one.
func isMoment(dataType string) bool {
	switch dataType {
	case datasource.TypeDate, datasource.TypeTime, datasource.TypeDateTime, datasource.TypeInstant:
		return true
	}
	return false
}

// ReadFormat is the bag, or an error when it is not an object at all.
func ReadFormat(raw json.RawMessage) (map[string]any, error) {
	format := map[string]any{}
	if len(raw) == 0 {
		return format, nil
	}
	if err := json.Unmarshal(raw, &format); err != nil {
		return nil, err
	}
	return format, nil
}

// checkTimeFormat is what a declared time has to say: how it is stored, and in which zone it is
// meant. The zone is optional — a warehouse often stores UTC and means UTC — but a layout or a
// unit is not, because that is the shape every filter on the column has to be written in.
func checkTimeFormat(column domain.DatasetColumn, format map[string]any) string {
	kind, _ := format["kind"].(string)
	switch kind {
	case timeKindLayout:
		layout, _ := format["layout"].(string)
		if !hasLayoutPart(layout) {
			return fmt.Sprintf(
				"%q is a time stored as %q: write the layout it is stored in, for instance 2006-01-02.",
				column.Name, column.NativeType)
		}
	case timeKindEpoch:
		unit, _ := format["unit"].(string)
		if !epochUnits[unit] {
			return fmt.Sprintf(
				"%q is an epoch: say whether it counts seconds, milliseconds, microseconds or nanoseconds.",
				column.Name)
		}
	default:
		return fmt.Sprintf(
			"%q is a time stored as %q: say whether it is a layout or an epoch.",
			column.Name, column.NativeType)
	}
	return ""
}

// checkZone is what a reading still has to answer once its type is known: which clock wrote it. A
// zone is a name — `Asia/Shanghai`, `UTC` — because that is what every engine is given and what the
// platform can look up. An offset is not a name: an engine reads `+08:00` as a POSIX zone and moves
// the value the other way, which is a wrong answer nobody sees.
func checkZone(column domain.DatasetColumn, format map[string]any) string {
	zone, _ := format["tz"].(string)
	if strings.TrimSpace(zone) == "" {
		return ""
	}
	if _, err := time.LoadLocation(strings.TrimSpace(zone)); err != nil {
		return fmt.Sprintf(
			"%q is a reading written by a clock: name that zone, for instance Asia/Shanghai.", column.Name)
	}
	return ""
}

// MissingFormat reads absent and the literal null the same way. A value that said nothing about its
// format comes back from JSON as `null`, and a schema that refuses that would refuse its own output.
func MissingFormat(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}
