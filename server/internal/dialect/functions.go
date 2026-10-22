package dialect

import "github.com/facetivo/facetivo/server/internal/datasource"

// Function is what the platform knows about one operation a question may name: whether it folds
// many rows into one, what it answers with, and how many arguments it takes.
//
// The *meaning* is shared and lives here; the *spelling* is each dialect's. That split is what lets
// a question say `percentile(x, 0.9)` and have it write three different things without the question
// knowing any of them — and it is also how the platform decides whether a selection is a number or a
// value without a list of aggregate names of its own.
type Function struct {
	// Aggregates is whether this folds many rows into one. It is the whole of what makes a
	// selection a measure rather than a dimension.
	Aggregates bool
	// Counts is whether that fold only counts presence. Counting needs a name — any column will do,
	// including a label or a key — while summing, averaging and taking a percentile need a quantity.
	Counts bool
	// Returns is the classification of the result, so a caller can tell a label from a number
	// without running anything.
	Returns string
	// Arity is how many arguments; -1 is any number, for the variadic concat.
	Arity int
}

// functions is every platform function, whichever dialect is asked. A dialect that cannot write one
// of these says so at render time rather than making the question illegal: the question is
// well-formed, the database is the thing without a percentile.
var functions = map[string]Function{
	// Text.
	"substr":   {Returns: datasource.TypeText, Arity: 3},
	"upper":    {Returns: datasource.TypeText, Arity: 1},
	"lower":    {Returns: datasource.TypeText, Arity: 1},
	"trim":     {Returns: datasource.TypeText, Arity: 1},
	"length":   {Returns: datasource.TypeNumber, Arity: 1},
	"concat":   {Returns: datasource.TypeText, Arity: -1},
	"coalesce": {Returns: datasource.TypeText, Arity: -1},
	// Numbers.
	"abs":   {Returns: datasource.TypeNumber, Arity: 1},
	"round": {Returns: datasource.TypeNumber, Arity: 2},
	// Aggregates.
	"sum":            {Aggregates: true, Returns: datasource.TypeNumber, Arity: 1},
	"avg":            {Aggregates: true, Returns: datasource.TypeNumber, Arity: 1},
	"min":            {Aggregates: true, Returns: datasource.TypeOther, Arity: 1},
	"max":            {Aggregates: true, Returns: datasource.TypeOther, Arity: 1},
	"count":          {Aggregates: true, Counts: true, Returns: datasource.TypeNumber, Arity: -1},
	"count_distinct": {Aggregates: true, Counts: true, Returns: datasource.TypeNumber, Arity: 1},
	"percentile":     {Aggregates: true, Returns: datasource.TypeNumber, Arity: 2},
	// Membership. A set that is a column — a bitmap, an array — is asked about this way; a set that
	// is rows is asked with `exists`, which needs no function at all.
	"contains": {Returns: datasource.TypeBoolean, Arity: 2},
}

// Lookup is what the platform knows about a function, and whether it knows it at all. A name the
// platform does not know is refused before any dialect is asked to spell it.
func Lookup(name string) (Function, bool) {
	found, ok := functions[name]
	return found, ok
}

// Functions is every name, for a validator to check against.
func Functions() []string {
	names := make([]string, 0, len(functions))
	for name := range functions {
		names = append(names, name)
	}
	return names
}
