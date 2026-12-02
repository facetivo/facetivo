package dialect

import (
	"fmt"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// SetNullSQL gives a NULL-only branch the set's resolved type. PostgreSQL resolves pairs of
// branches left to right and treats an all-unknown pair as text before it sees the other branches.
func (d Dialect) SetNullSQL(sql, kind string) string {
	if d.Name != "postgresql" {
		return sql
	}
	native := map[string]string{
		datasource.TypeText: "TEXT", datasource.TypeNumber: "NUMERIC", datasource.TypeBoolean: "BOOLEAN",
		datasource.TypeDate: "DATE", datasource.TypeDateTime: "TIMESTAMP",
		datasource.TypeTime: "TIME", datasource.TypeInstant: "TIMESTAMPTZ",
	}[kind]
	if native == "" {
		return sql
	}
	return "CAST(" + sql + " AS " + native + ")"
}

func (d Dialect) CastSQL(sql, target string, precision, scale int) (string, string, bool) {
	var native, kind string
	switch target {
	case "decimal":
		if precision < 1 || precision > 38 || scale < 0 || scale > precision {
			return "", "", false
		}
		native, kind = fmt.Sprintf("DECIMAL(%d, %d)", precision, scale), datasource.TypeNumber
	case "integer":
		native, kind = "BIGINT", datasource.TypeNumber
		if d.Name == "mysql" {
			native = "SIGNED"
		} else if d.Name == "clickhouse" {
			native = "Int64"
		}
	case "number":
		native, kind = "DOUBLE", datasource.TypeNumber
		if d.Name == "postgresql" {
			native = "DOUBLE PRECISION"
		} else if d.Name == "clickhouse" {
			native = "Float64"
		}
	case "text":
		native, kind = "VARCHAR", datasource.TypeText
		if d.Name == "mysql" {
			native = "CHAR"
		} else if d.Name == "clickhouse" {
			native = "String"
		}
	case "boolean":
		native, kind = "BOOLEAN", datasource.TypeBoolean
		if d.Name == "mysql" {
			return "", "", false
		}
	case "date":
		native, kind = "DATE", datasource.TypeDate
	case "datetime":
		native, kind = "DATETIME", datasource.TypeDateTime
		if d.Name == "postgresql" {
			native = "TIMESTAMP"
		} else if d.Name == "clickhouse" {
			native = "DateTime64(6)"
		}
	default:
		return "", "", false
	}
	if d.Name == "clickhouse" {
		native = "Nullable(" + native + ")"
	}
	return "CAST(" + sql + " AS " + native + ")", kind, true
}

func (d Dialect) ArgExtremum(value, key string, maximum bool) (string, bool) {
	switch d.Name {
	case "starrocks", "doris":
		name := "min_by"
		if maximum {
			name = "max_by"
		}
		return name + "(" + value + ", CASE WHEN (" + value + ") IS NOT NULL THEN " + key + " ELSE NULL END)", true
	case "clickhouse":
		name := "argMinOrNull"
		if maximum {
			name = "argMaxOrNull"
		}
		return name + "(" + value + ", " + key + ")", true
	case "postgresql":
		direction := "ASC"
		if maximum {
			direction = "DESC"
		}
		return "(array_agg(" + value + " ORDER BY " + key + " " + direction + ") FILTER (WHERE (" + value + ") IS NOT NULL AND (" + key + ") IS NOT NULL))[1]", true
	}
	return "", false
}
