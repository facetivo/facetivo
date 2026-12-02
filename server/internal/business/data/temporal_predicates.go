package data

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
)

func temporalLiteralLayout(literal domain.Expr) (string, bool) {
	if literal.Kind != domain.ExprLiteral {
		return "", false
	}
	switch literal.Type {
	case datasource.TypeDate:
		return time.DateOnly, true
	case datasource.TypeDateTime:
		if strings.Contains(literal.Value, "T") {
			return time.RFC3339Nano, true
		}
		return time.DateTime, true
	case datasource.TypeTime:
		if strings.Count(literal.Value, ":") == 1 {
			return "15:04", true
		}
		return time.TimeOnly, true
	}
	return "", false
}

func orderedComparison(op string) bool {
	return op == domain.OpGt || op == domain.OpGte || op == domain.OpLt || op == domain.OpLte
}

// Only fixed-width numeric calendar components in chronological order make their stored order
// usable as time order. Require a contiguous prefix, so e.g. YYYYDD cannot stand in for a date.
func sortableMoment(moment dialect.Moment) bool {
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

// encodeTimeBoundary encodes only a constant. A physical time or partition column stays bare.
func encodeTimeBoundary(literal domain.Expr, at dialect.Moment, fallbackZone string) (domain.Expr, bool, error) {
	layout, ok := temporalLiteralLayout(literal)
	if !ok {
		return literal, false, nil
	}
	if at.Layout == "" && at.EpochUnit == "" {
		if at.DataType == datasource.TypeText {
			literal.Type = datasource.TypeText
			return literal, true, nil
		}
		return literal, false, nil
	}
	if literal.Type == datasource.TypeTime {
		return literal, true, fmt.Errorf("a time-of-day literal cannot identify a date in a stored time column")
	}
	zone := at.Zone
	if zone == "" {
		zone = fallbackZone
	}
	loc := time.UTC
	if zone != "" {
		var err error
		loc, err = time.LoadLocation(zone)
		if err != nil {
			return literal, true, fmt.Errorf("the stored time column has an invalid timezone")
		}
	}
	value, err := time.ParseInLocation(layout, literal.Value, loc)
	if err != nil {
		return literal, true, fmt.Errorf("the time comparison has an invalid literal")
	}
	literal.Type = at.DataType
	if at.Layout != "" {
		encoded := value.In(loc).Format(at.Layout)
		roundTrip, err := time.ParseInLocation(at.Layout, encoded, loc)
		if err != nil || !roundTrip.Equal(value) {
			return literal, true, fmt.Errorf("the time boundary cannot be represented in the column's storage format")
		}
		literal.Value = encoded
		return literal, true, nil
	}
	var precision int
	var epoch int64
	switch at.EpochUnit {
	case "s":
		precision, epoch = int(time.Second), value.Unix()
	case "ms":
		precision, epoch = int(time.Millisecond), value.UnixMilli()
	case "us":
		precision, epoch = int(time.Microsecond), value.UnixMicro()
	case "ns":
		precision, epoch = 1, value.UnixNano()
		if !time.Unix(0, epoch).Equal(value) {
			precision = 0
		}
	}
	if precision == 0 || value.Nanosecond()%precision != 0 {
		return literal, true, fmt.Errorf("the time boundary cannot be represented in the column's epoch precision")
	}
	literal.Value = strconv.FormatInt(epoch, 10)
	return literal, true, nil
}

func (r *resolver) timeBoundary(literal domain.Expr, column expression) (sql string, matched bool, message string) {
	zone := ""
	if column.field != nil {
		zone = column.field.column.TimeZone()
	}
	at := column.moment
	if at.DataType == "" {
		at.DataType = column.returns
	}
	encoded, matched, err := encodeTimeBoundary(literal, at, zone)
	if err != nil {
		return "", matched, err.Error()
	}
	if !matched {
		return "", false, ""
	}
	sql, ok := r.dialect.Literal(encoded.Type, encoded.Value)
	if !ok {
		return "", true, "the time boundary cannot be represented in the column's storage format"
	}
	return sql, true, ""
}
