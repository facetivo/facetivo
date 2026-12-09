package dialect

import "strings"

// starRocks and doris speak the MySQL protocol and their own date vocabulary: `date_trunc` for the
// bucket, which MySQL has not, and `from_unixtime` for an instant, which it has. A flag on MySQL
// could not say that, which is why they are a dialect of their own.
func starRocksDialect(name string) Dialect {
	written := Dialect{
		Name:    name,
		Round:   standardRound(name),
		Literal: binaryStringLiteral,
		Compare: standardCompare,
		Zone:    mysqlZone,

		Quote: quoteBacktick,
		Call:  starRocksCall,
	}
	if name == "starrocks" {
		written.Unnest = func(array, alias, element string) (string, string) {
			return "CROSS JOIN LATERAL UNNEST(" + array + ") AS " + quoteBacktick(alias) + "(" + quoteBacktick(element) + ")", quoteBacktick(alias) + "." + quoteBacktick(element)
		}
		written.Field = func(base, field string) (string, bool) {
			return "(" + base + ")." + written.Quote(field), true
		}
		written.Index = func(base, selector, kind string) (string, bool) {
			if kind != "array" && kind != "map" {
				return "", false
			}
			return "element_at(" + base + ", " + selector + ")", true
		}
	} else if name == "doris" {
		written.Unnest = func(array, alias, element string) (string, string) {
			table, column := quoteBacktick(alias), quoteBacktick(element)
			return "LATERAL VIEW EXPLODE(" + array + ") " + table + " AS " + column, table + "." + column
		}
	}
	return written
}

// starRocksCall translates platform percentile, bitmap/HLL and array membership functions.
func starRocksCall(name string, args, types []string) (string, bool) {
	switch name {
	case "length":
		if len(args) != 1 {
			return "", false
		}
		return "char_length(" + args[0] + ")", true
	case "percentile":
		if len(args) != 2 {
			return "", false
		}
		// `percentile_approx` is this family's name for it: `approx_percentile` belongs to Spark and
		// Trino, and asking for it here matches no signature for any first argument at all — which
		// reads like a type error and is not one.
		//
		// The share goes as written — `percentile_approx(cost_time, 0.99)` is the documented call —
		// and it is a constant, which the compiler has already insisted on.
		return "percentile_approx(" + args[0] + ", " + args[1] + ")", true
	case "bitmap_union", "bitmap_count", "hll_union", "hll_cardinality":
		if len(args) != 1 {
			return "", false
		}
		return name + "(" + args[0] + ")", true
	case "trunc":
		// This family has no one-argument trunc: `truncate(x, 0)` is the same question.
		switch len(args) {
		case 1:
			return "truncate(" + args[0] + ", 0)", true
		case 2:
			return "truncate(" + args[0] + ", " + args[1] + ")", true
		}
		return "", false
	case "bitmap_intersects", "bitmap_intersect_count":
		if len(args) != 2 {
			return "", false
		}
		intersection := "bitmap_count(bitmap_and(" + args[0] + ", " + args[1] + "))"
		if name == "bitmap_intersects" {
			return intersection + " > 0", true
		}
		return intersection, true
	case "bitmap_and", "bitmap_or", "bitmap_andnot", "bitmap_xor", "bitmap_contains", "array_contains":
		if len(args) != 2 {
			return "", false
		}
		return name + "(" + strings.Join(args, ", ") + ")", true
	case "element_at":
		// A lookup by key. The platform only offers this and the size of a map, so there is nothing
		// to specialise: StarRocks spells both the way the question does.
		if len(args) != 2 {
			return "", false
		}
		return "element_at(" + strings.Join(args, ", ") + ")", true
	case "map_size", "map_keys":
		if len(args) != 1 {
			return "", false
		}
		return name + "(" + args[0] + ")", true
	}
	if sql, ok := mysqlTimeCall(name, args); ok {
		return sql, true
	}
	return standardCall(name, args)
}

var (
	starRocks = starRocksDialect("starrocks")
	doris     = starRocksDialect("doris")
)
