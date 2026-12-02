package datasource

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// DefaultQueryTimeout is the wall-clock budget for a source query without an explicit timeout.
const DefaultQueryTimeout = 5 * time.Minute

// Limits is what one statement is allowed to cost. Both halves are policy rather than
// capability: the connection can do more, and this is where a platform decides it should not.
type Limits struct {
	// MaxRows is how many rows are read, and zero means every one of them. What bounds a read is the
	// statement's own limit and the clock below; a cap here would be a second answer to a question the
	// caller already answered.
	MaxRows int
	// MaxBytes limits the JSON size of the rows retained by the caller. Zero leaves it unrestricted.
	MaxBytes int
	// Timeout is the wall clock. It travels as a context deadline rather than as a statement
	// timeout because the drivers agree on cancelling a context and disagree on everything else.
	Timeout time.Duration
	// CancelStarRocks uses StarRocks query IDs to stop a cancelled console query at the engine.
	CancelStarRocks bool
}

// Result is what one statement produced.
type Result struct {
	Columns   []string
	Rows      [][]any
	Truncated bool
	Elapsed   time.Duration
}

// Query runs one statement and reads what it returned, up to limits.MaxRows when the caller names
// one.
//
// The statement goes to the engine as it was written. What it may do is settled by the
// connection's own credentials, and a refusal comes back in the engine's words — "permission
// denied for table orders" is already the right answer. What this function owns is one statement,
// a row cap, a wall clock, and a record of what was asked: policy about cost, not about intent.
func Query(ctx context.Context, db *sql.DB, statement string, limits Limits) (Result, error) {
	// A trailing semicolon is ordinary — people copy one from a client — and it is dropped only
	// because the drivers differ on whether they accept it.
	prepared := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(statement), ";"))
	if prepared == "" {
		return Result{}, fmt.Errorf("a statement is required")
	}
	if limits.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limits.Timeout)
		defer cancel()
	}

	start := time.Now()
	query := db.QueryContext
	if limits.CancelStarRocks {
		conn, err := db.Conn(ctx)
		if err != nil {
			return Result{}, err
		}
		defer conn.Close()
		defer func() { _ = conn.Raw(func(any) error { return driver.ErrBadConn }) }()
		stop, err := registerStarRocksQuery(ctx, db, conn)
		if err != nil {
			return Result{}, err
		}
		defer stop()
		query = conn.QueryContext
	}
	rows, err := query(ctx, prepared)
	if err != nil {
		return Result{}, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return Result{}, err
	}

	result := Result{Columns: columns, Rows: make([][]any, 0, 64)}
	size := 2
	for rows.Next() {
		if limits.MaxRows > 0 && len(result.Rows) == limits.MaxRows {
			// One row past the cap: the answer had more in it, and reading the rest to find out
			// how much more is the query nobody asked for.
			result.Truncated = true
			break
		}
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for index := range values {
			pointers[index] = &values[index]
		}
		if err := rows.Scan(pointers...); err != nil {
			return Result{}, err
		}
		for index, value := range values {
			values[index] = portable(value)
		}
		if limits.MaxBytes > 0 {
			encoded, err := json.Marshal(values)
			if err != nil {
				return Result{}, err
			}
			size += len(encoded) + 1
			if size > limits.MaxBytes {
				result.Truncated = true
				break
			}
		}
		result.Rows = append(result.Rows, values)
	}
	if err := rows.Err(); err != nil {
		return Result{}, err
	}
	result.Elapsed = time.Since(start)
	return result, nil
}

// portable turns what a driver hands back into what JSON can carry, without inventing anything.
//
// Bytes become text because a driver's []byte for a varchar is an encoding detail, not a fact
// about the data; times become RFC 3339 because a JSON number for a timestamp loses the only
// thing a reader needs to know about it — what zone it is in. Everything else (numbers, booleans,
// nil) is already its own honest answer.
func portable(value any) any {
	switch typed := value.(type) {
	case []byte:
		return string(typed)
	case time.Time:
		return typed.Format(time.RFC3339Nano)
	default:
		return value
	}
}
