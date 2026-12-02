package dialect

// postgres is the reference dialect, and it is a peer rather than a base: the round, the literal and
// the comparisons it uses are the standard ones in this file, and what is left here is only what
// Postgres alone says.
var postgres = Dialect{
	Name: "postgresql",
	// An instant becomes a time with `to_timestamp`, which is Postgres' own word for it.
	Round:   standardRound("postgresql", func(fraction string) string { return "to_timestamp(" + fraction + ")" }),
	Literal: standardLiteral,
	Compare: standardCompare,
	Zone:    pgZone,

	Quote: quoteDouble,
	Call:  pgCall,
	Divide: func(left, right string) string {
		return "CAST(" + left + " AS numeric) / " + right
	},
	Unnest: func(array, alias, element string) (string, string) {
		// Selecting the function result keeps a composite element in one column.
		return "LATERAL (SELECT unnest(" + array + ") AS " + quoteDouble(element) + ") AS " + quoteDouble(alias), quoteDouble(alias) + "." + quoteDouble(element)
	},
	Field: func(base, field string) (string, bool) {
		return "(" + base + ")." + quoteDouble(field), true
	},
	Index: func(base, selector, kind string) (string, bool) {
		if kind != "array" {
			return "", false
		}
		return "(" + base + ")[" + selector + "]", true
	},
}

// pgCall writes the one name Postgres spells its own way. `percentile_cont` is an ordered-set
// aggregate — the fraction is a parameter of the aggregate, and the value comes after `ORDER BY`
// inside `WITHIN GROUP`, which is why this cannot be templated into a name and a comma.
func pgCall(name string, args, types []string) (string, bool) {
	switch name {
	case "round":
		if len(args) != 2 {
			return "", false
		}
		return "round(CAST(" + args[0] + " AS numeric), CAST(" + args[1] + " AS integer))", true
	case "percentile":
		if len(args) != 2 {
			return "", false
		}
		return "percentile_cont(" + args[1] + ") WITHIN GROUP (ORDER BY " + args[0] + ")", true
	case "array_contains":
		if len(args) != 2 {
			return "", false
		}
		// An array is a list, and membership in one is a comparison against every element.
		return args[1] + " = ANY(" + args[0] + ")", true
	case "date_add", "date_sub":
		if len(args) != 3 {
			return "", false
		}
		span, ok := pgSpan(args[0])
		if !ok {
			return "", false
		}
		sign := "+"
		if name == "date_sub" {
			sign = "-"
		}
		return args[2] + " " + sign + " (" + args[1] + ") * interval '" + span + "'", true
	case "date_diff":
		if len(args) != 3 {
			return "", false
		}
		// A day is a calendar day, not 24 hours: 23:00 to 01:00 the next day is one day apart, and
		// every engine here says so except one that counts seconds. Weeks are whole days over seven,
		// so a week means the same thing everywhere; hours and finer are elapsed time.
		if args[0] == "day" {
			return "((" + args[2] + ")::date - (" + args[1] + ")::date)", true
		}
		if args[0] == "week" {
			return "floor(((" + args[2] + ")::date - (" + args[1] + ")::date) / 7)", true
		}
		seconds, ok := fixedSeconds(args[0])
		if !ok {
			return "", false
		}
		return "floor(extract(epoch from (" + args[2] + " - " + args[1] + ")) / " + seconds + ")", true
	case "to_date":
		if len(args) != 1 {
			return "", false
		}
		return "(" + args[0] + ")::date", true
	case "bitmap_union", "bitmap_and", "bitmap_or", "bitmap_andnot", "bitmap_xor",
		"bitmap_count", "bitmap_contains", "bitmap_intersects", "bitmap_intersect_count",
		"hll_union", "hll_cardinality":
		// Postgres has neither type: a set here is an array or a table, and both are asked differently.
		return "", false
	}
	return standardCall(name, args)
}

// pgSpan is how Postgres spells one of a grain: an interval literal, which has no word for a
// quarter, so a quarter is three months.
func pgSpan(grain string) (string, bool) {
	switch grain {
	case "second":
		return "1 second", true
	case "minute":
		return "1 minute", true
	case "hour":
		return "1 hour", true
	case "day":
		return "1 day", true
	case "week":
		return "1 week", true
	case "month":
		return "1 month", true
	case "quarter":
		return "3 month", true
	case "year":
		return "1 year", true
	}
	return "", false
}

// fixedSeconds is the size of a grain that is the same length everywhere. A month and a year are not,
// which is why a difference in them is refused rather than approximated.
func fixedSeconds(grain string) (string, bool) {
	switch grain {
	case "second":
		return "1", true
	case "minute":
		return "60", true
	case "hour":
		return "3600", true
	case "day":
		return "86400", true
	case "week":
		return "604800", true
	}
	return "", false
}
