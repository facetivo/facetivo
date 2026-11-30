package datasource

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
)

// SQLResult describes one response in the order the engine reported it.
type SQLResult struct {
	Kind         string   `json:"kind"`
	Columns      []string `json:"columns,omitempty"`
	Rows         [][]any  `json:"rows,omitempty"`
	Truncated    bool     `json:"truncated"`
	Command      string   `json:"command,omitempty"`
	AffectedRows *int64   `json:"affectedRows,omitempty"`
}

func SupportsSQLScript(engine Engine) bool { return engine == PostgreSQL }

func StarRocksQueryTimedOut(err error) bool {
	var engineError *mysql.MySQLError
	return errors.As(err, &engineError) && engineError.Number == 5024
}

// RunSQL hands text to the engine on a dedicated session. Returning from a console run must not
// put a session with user-defined variables, temporary tables, or open transactions into the pool.
func RunSQL(ctx context.Context, db *sql.DB, engine Engine, statement string, script bool, maxRows int,
	emit func(SQLResult) error) error {
	if script && !SupportsSQLScript(engine) {
		return fmt.Errorf("this connection supports running one statement at a time")
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer func() { _ = conn.Raw(func(any) error { return driver.ErrBadConn }) }()
	if engine == StarRocks {
		stop, err := registerStarRocksQuery(ctx, db, conn)
		if err != nil {
			return err
		}
		defer stop()
	}
	if engine == PostgreSQL {
		var queryErr error
		err := conn.Raw(func(raw any) error {
			pg, ok := raw.(*stdlib.Conn)
			if !ok {
				return errors.New("PostgreSQL console requires a pgx connection")
			}
			queryErr = postgresSQL(ctx, pg, statement, maxRows, emit)
			return nil
		})
		return errors.Join(err, queryErr)
	}
	return driverSQL(ctx, conn, statement, maxRows, emit)
}

// Closing a MySQL wire connection can leave its StarRocks query active. Bind a unique
// query ID on the pinned session so cancellation can also reach the engine.
func registerStarRocksQuery(ctx context.Context, db *sql.DB, conn *sql.Conn) (func(), error) {
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		seconds := max(1, int((remaining+time.Second-1)/time.Second))
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET SESSION query_timeout = %d", seconds)); err != nil {
			return nil, err
		}
	}
	id := "facetivo-" + uuid.NewString()
	if _, err := conn.ExecContext(ctx, "SET SESSION custom_query_id = '"+id+"'"); err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1193 {
			// Older StarRocks releases do not implement engine-side query IDs.
			return func() {}, nil
		}
		return nil, err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		killCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if _, err := db.ExecContext(killCtx, "KILL QUERY '"+id+"'"); err != nil {
			slog.Warn("cancel StarRocks SQL at the engine", "query_id", id, "error", err)
		}
	})
	return func() {
		if !stop() {
			<-done
		}
	}, nil
}

const SQLResultBytes = 2 * 1024 * 1024

func keepSQLRow(result *SQLResult, row []any, maxRows int, size *int) error {
	if result.Truncated || len(result.Rows) >= maxRows {
		result.Truncated = true
		return nil
	}
	encoded, err := json.Marshal(row)
	if err != nil {
		return err
	}
	if *size+len(encoded)+1 > SQLResultBytes {
		result.Truncated = true
		return nil
	}
	*size += len(encoded) + 1
	result.Rows = append(result.Rows, row)
	return nil
}

func postgresSQL(ctx context.Context, pg *stdlib.Conn, statement string, maxRows int, emit func(SQLResult) error) error {
	ctx, cancel := context.WithCancel(ctx)
	results := pg.Conn().PgConn().Exec(ctx, statement)
	defer func() {
		cancel()
		_ = results.Close()
	}()
	for results.NextResult() {
		reader := results.ResultReader()
		fields := reader.FieldDescriptions()
		result := SQLResult{Kind: "command"}
		if len(fields) > 0 {
			result.Kind = "table"
			result.Columns = make([]string, len(fields))
			for index, field := range fields {
				result.Columns[index] = field.Name
			}
		}
		size := 0
		for reader.NextRow() {
			if result.Truncated {
				continue
			}
			values := make([]any, len(fields))
			for index, value := range reader.Values() {
				if value != nil {
					// The simple-query protocol emits text. Keep the exact engine spelling of
					// numeric, binary and temporal values, including precision beyond JavaScript.
					values[index] = string(value)
				}
			}
			if err := keepSQLRow(&result, values, maxRows, &size); err != nil {
				return err
			}
		}
		tag, err := reader.Close()
		if err != nil {
			return err
		}
		result.Command = tag.String()
		if tag.Insert() || tag.Update() || tag.Delete() || strings.HasPrefix(result.Command, "MERGE ") {
			count := tag.RowsAffected()
			result.AffectedRows = &count
		}
		if err := emit(result); err != nil {
			return err
		}
	}
	return results.Close()
}

func driverSQL(ctx context.Context, conn *sql.Conn, statement string, maxRows int, emit func(SQLResult) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	rows, err := conn.QueryContext(ctx, statement)
	if err != nil {
		return err
	}
	defer func() {
		cancel()
		_ = rows.Close()
	}()
	for {
		columns, err := rows.Columns()
		if err != nil {
			return err
		}
		result := SQLResult{Kind: "command", Columns: columns}
		if len(columns) > 0 {
			result.Kind = "table"
		}
		size := 0
		for rows.Next() {
			if result.Truncated {
				continue
			}
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for index := range values {
				pointers[index] = &values[index]
			}
			if err := rows.Scan(pointers...); err != nil {
				return err
			}
			for index, value := range values {
				values[index] = portable(value)
			}
			if err := keepSQLRow(&result, values, maxRows, &size); err != nil {
				return err
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := emit(result); err != nil {
			return err
		}
		if !rows.NextResultSet() {
			return rows.Err()
		}
	}
}
