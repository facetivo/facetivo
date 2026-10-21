package datasource

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Column is what a statement or a table says it has: a name and whatever the engine calls its
// type. The type is the engine's word, not a classification — turning `Nullable(Int32)` into
// "number" is the semantic layer's job, not this package's.
type Column struct {
	Name string
	Type string
}

// Describe runs a statement as a subquery and reports the columns it would return, without
// reading rows: `SELECT * FROM (<statement>) AS t LIMIT 0` is the one shape every engine in the
// registry answers, and the driver's column types come back from it without a second round trip
// to the catalogue.
//
// This is how a virtual dataset gets its columns. A physical one asks the catalogue instead —
// that is the difference between "what does this query return" and "what does this table have",
// and only the first question needs the query to be run.
func Describe(ctx context.Context, db *sql.DB, statement string, timeout time.Duration) ([]Column, error) {
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(statement), ";"))
	if inner == "" {
		return nil, fmt.Errorf("a statement is required")
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	rows, err := db.QueryContext(ctx, `SELECT * FROM (`+inner+`) AS described_row LIMIT 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	columns := make([]Column, 0, len(types))
	for _, column := range types {
		// Postgres spells its type names in lower case; the driver shouts them, and a column that
		// changes case when the source is read again looks like a different column.
		columns = append(columns, Column{
			Name: column.Name(),
			Type: strings.ToLower(column.DatabaseTypeName()),
		})
	}
	return columns, nil
}
