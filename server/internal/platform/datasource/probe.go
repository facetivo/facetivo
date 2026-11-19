package datasource

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Column is what a statement or a table says it has: a name, whatever the engine calls its type,
// and the platform's classification of that word. The classification lives here because this is
// the only place that knows which engine answered — see datatype.go for why it is derived rather
// than guessed at each reader.
type Column struct {
	Name string
	// Type is the engine's own word for it, kept as it was said: it is what a person sees beside
	// the column and what a dialect needs to know when it writes one.
	Type string
	// DataType is the platform's classification of that word (see datatype.go), derived once here
	// so that nothing downstream has to guess from a string.
	DataType string
	// Missing driver metadata must not imply a known subtype.
	Shape *TypeShape
}

// Describe runs a statement as a subquery and reports the columns it would return, without
// reading rows: `SELECT * FROM (<statement>) AS t LIMIT 0` is the one shape every engine in the
// registry answers, and the driver's column types come back from it without a second round trip
// to the catalogue.
//
// This is how a virtual dataset gets its columns. A physical one asks the catalogue instead —
// that is the difference between "what does this query return" and "what does this table have",
// and only the first question needs the query to be run.
func Describe(ctx context.Context, engine Engine, db *sql.DB, statement string,
	timeout time.Duration) ([]Column, error) {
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
		native := column.DatabaseTypeName()
		shape, err := ParseType(engine, native)
		if err != nil {
			return nil, fmt.Errorf("column %q: %w", column.Name(), err)
		}
		// Keep legacy PostgreSQL casing without rewriting container or unknown type metadata.
		if engine == PostgreSQL && shape.Kind != TypeArray && shape.Kind != TypeOther {
			native = strings.ToLower(native)
			shape.NativeType = strings.TrimSpace(native)
		}
		columns = append(columns, Column{
			Name:     column.Name(),
			Type:     native,
			DataType: legacyType(shape),
			Shape:    &shape,
		})
	}
	return columns, nil
}
