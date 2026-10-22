package dialect

import "github.com/facetivo/facetivo/server/internal/datasource"

// postgres is the reference dialect, and it is a peer rather than a base: the round, the literal and
// the comparisons it uses are the standard ones in this file, and what is left here is only what
// Postgres alone says.
var postgres = Dialect{
	Name: "postgresql",
	// An instant becomes a time with `to_timestamp`, which is Postgres' own word for it.
	Round:   standardRound(func(fraction string) string { return "to_timestamp(" + fraction + ")" }),
	Literal: standardLiteral,
	Compare: standardCompare,
	Quote:   quoteDouble,
	Call:    pgCall,
}

// pgCall writes the one name Postgres spells its own way. `percentile_cont` is an ordered-set
// aggregate — the fraction is a parameter of the aggregate, and the value comes after `ORDER BY`
// inside `WITHIN GROUP`, which is why this cannot be templated into a name and a comma.
func pgCall(name string, args, types []string) (string, bool) {
	switch name {
	case "percentile":
		return "percentile_cont(" + args[1] + ") WITHIN GROUP (ORDER BY " + args[0] + ")", true
	case "contains":
		if len(types) > 0 && types[0] == datasource.TypeArray {
			return args[1] + " = ANY(" + args[0] + ")", true
		}
		// Postgres has no bitmap: a set that is not an array is a table, and a table is `exists`.
		return "", false
	}
	return standardCall(name, args)
}
