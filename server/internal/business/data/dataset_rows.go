package data

import (
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// What a table dataset may hold. These are the limits the whole design rests on: the rows are
// inlined into the statement a question sends, so a large table would be a large statement. A
// table that needs more than this is a table a connection should hold, not a form.
const (
	maxTableRows    = 5000
	maxTableColumns = 200
	maxCellLength   = 4096
)

// checkTableRows is everything wrong with the content of a table dataset, keyed by field so a form
// can mark it. Values are checked against the type the column declares: a number column that holds
// "n/a" is a table that will fail at the engine rather than here, which is worse.
func checkTableRows(columns []domain.DatasetColumn, rows [][]any) map[string]string {
	fields := map[string]string{}
	if len(columns) > maxTableColumns {
		fields["columns"] = fmt.Sprintf("A table dataset holds at most %d columns.", maxTableColumns)
	}
	if len(rows) > maxTableRows {
		fields["rows"] = fmt.Sprintf("A table dataset holds at most %d rows.", maxTableRows)
	}
	for index, row := range rows {
		if len(row) != len(columns) {
			fields["rows"] = fmt.Sprintf("Row %d has %d values but the table has %d columns.", index+1, len(row), len(columns))
			return fields
		}
		for column, value := range row {
			if problem := checkCell(columns[column], value); problem != "" {
				fields["rows"] = fmt.Sprintf("Row %d, column %q: %s", index+1, columns[column].Name, problem)
				return fields
			}
		}
	}
	return fields
}

// checkCell is one value against the type its column declares, in the words a form can show.
func checkCell(column domain.DatasetColumn, value any) string {
	if value == nil {
		return ""
	}
	switch column.DataType {
	case datasource.TypeNumber:
		switch typed := value.(type) {
		case float64:
			return ""
		case int, int64:
			return ""
		case string:
			if strings.TrimSpace(typed) == "" {
				return "a number column cannot hold an empty string; use an empty cell"
			}
			return "this column holds numbers, and this value is text"
		}
		return "this column holds numbers"
	case datasource.TypeBoolean:
		if _, ok := value.(bool); !ok {
			return "this column holds true or false"
		}
		return ""
	case datasource.TypeDate, datasource.TypeTime, datasource.TypeInstant:
		text, ok := value.(string)
		if !ok {
			return "this column holds a date and time written as text"
		}
		if len(text) > maxCellLength {
			return "this value is longer than a cell may be"
		}
		return ""
	case datasource.TypeText:
		text, ok := value.(string)
		if !ok {
			return "this column holds text"
		}
		if len(text) > maxCellLength {
			return fmt.Sprintf("a cell holds at most %d characters", maxCellLength)
		}
		return ""
	default:
		// A structured column cannot be typed into a cell, so it cannot be authored here either.
		return "this column's type cannot be edited in a cell"
	}
}
