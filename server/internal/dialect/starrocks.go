package dialect

import "github.com/facetivo/facetivo/server/internal/datasource"

// starRocks and doris speak the MySQL protocol and their own date vocabulary: `date_trunc` for the
// bucket, which MySQL has not, and `from_unixtime` for an instant, which it has. A flag on MySQL
// could not say that, which is why they are a dialect of their own.
func starRocksDialect(name string) Dialect {
	return Dialect{
		Name: name,
		// `date_trunc` is the standard round and both engines have it; an instant is read with
		// `from_unixtime`, which is the vocabulary they share with MySQL rather than Postgres'.
		Round:   standardRound(func(fraction string) string { return "from_unixtime(" + fraction + ")" }),
		Literal: standardLiteral,
		Compare: standardCompare,
		Quote:   quoteBacktick,
		Call:    starRocksCall,
	}
}

// starRocksCall: an approximate percentile, and a membership that is a bitmap in one column and an
// array in another — which is why the argument types are handed to it.
func starRocksCall(name string, args, types []string) (string, bool) {
	switch name {
	case "percentile":
		return "approx_percentile(" + args[0] + ", " + args[1] + ")", true
	case "contains":
		if len(types) == 0 {
			return "", false
		}
		switch types[0] {
		case datasource.TypeBitmap:
			return "bitmap_contains(" + args[0] + ", " + args[1] + ")", true
		case datasource.TypeArray:
			return "array_contains(" + args[0] + ", " + args[1] + ")", true
		}
		return "", false
	}
	return standardCall(name, args)
}

var (
	starRocks = starRocksDialect("starrocks")
	doris     = starRocksDialect("doris")
)
