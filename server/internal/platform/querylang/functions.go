// Package querylang declares the checked Dataset query language.
package querylang

import (
	"fmt"
	"math"
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// FunctionSpec defines one checked call and the capability exposed to clients.
type FunctionSpec struct {
	Name       string
	Signature  string
	Min, Max   int // Max < 0 means variadic.
	Aggregate  bool
	Access     Lineage
	Rule       Rule
	Parameters []string // The final type repeats for additional arguments.
	Result     string
	Filter     bool
	Distinct   bool
	Window     WindowKind
	Local      func([]any) (any, error)
	Standard   bool
	engines    string
}

type Lineage uint8

const (
	Preserve    Lineage = iota
	Statistical         // Check aggregate access before discharging references.
	Presence            // Count direct fields or check filter access for a computed input.
	Cardinality         // The result exposes only a size.
	Keys                // Requires the field's explicit map key permission.
)

type Rule uint8

const (
	Fixed Rule = iota
	CommonType
	SameType
	CollectionLookup
	ArrayContains
	Percentile
	Clock
	Grain
	DateShift
	DateDifference
	ToDate
	AtZone
	Grouping
	Extremum
)

type WindowKind uint8

const (
	NoWindow WindowKind = iota
	AggregateWindow
	RankingWindow
	OffsetWindow
)

const (
	number   = datasource.TypeNumber
	text     = datasource.TypeText
	dateTime = datasource.TypeDateTime
	boolean  = datasource.TypeBoolean
	bitmap   = datasource.TypeBitmap
	hll      = datasource.TypeHLL
	array    = datasource.TypeArray
	scalar   = "scalar"
	mapType  = "map_type"
	first    = "first"
)

var functions = []FunctionSpec{
	{Name: "count", Signature: "count([value])", Min: 0, Max: 1, Aggregate: true, Access: Presence, Distinct: true, Filter: true, Window: AggregateWindow, Standard: true},
	{Name: "sum", Signature: "sum(number)", Min: 1, Max: 1, Aggregate: true, Access: Statistical, Filter: true, Window: AggregateWindow, Parameters: []string{number}, Standard: true, engines: "!local"},
	{Name: "avg", Signature: "avg(number)", Min: 1, Max: 1, Aggregate: true, Access: Statistical, Filter: true, Window: AggregateWindow, Parameters: []string{number}, Standard: true, engines: "!local"},
	{Name: "min", Signature: "min(value)", Min: 1, Max: 1, Aggregate: true, Access: Statistical, Filter: true, Window: AggregateWindow, Parameters: []string{scalar}, Result: first, Standard: true, engines: "!local"},
	{Name: "max", Signature: "max(value)", Min: 1, Max: 1, Aggregate: true, Access: Statistical, Filter: true, Window: AggregateWindow, Parameters: []string{scalar}, Result: first, Standard: true, engines: "!local"},
	{Name: "percentile", Signature: "percentile(number, probability)", Min: 2, Max: 2, Aggregate: true, Access: Statistical, Rule: Percentile, Filter: true, Parameters: []string{number}, engines: "postgresql starrocks clickhouse"},
	{Name: "arg_min", Signature: "arg_min(value, sort_key)", Min: 2, Max: 2, Aggregate: true, Rule: Extremum, engines: "postgresql starrocks clickhouse"},
	{Name: "arg_max", Signature: "arg_max(value, sort_key)", Min: 2, Max: 2, Aggregate: true, Rule: Extremum, engines: "postgresql starrocks clickhouse"},
	{Name: "grouping", Signature: "grouping(grouping_key)", Min: 1, Max: 1, Aggregate: true, Rule: Grouping, engines: "!local"},
	{Name: "abs", Local: numberLocal(math.Abs), Signature: "abs(number)", Min: 1, Max: 1, Parameters: []string{number}, Standard: true},
	{Name: "round", Local: scaledLocal(math.Round), Signature: "round(number, digits)", Min: 2, Max: 2, Parameters: []string{number}, Standard: true},
	{Name: "floor", Local: numberLocal(math.Floor), Signature: "floor(number)", Min: 1, Max: 1, Parameters: []string{number}, Standard: true},
	{Name: "ceil", Local: numberLocal(math.Ceil), Signature: "ceil(number)", Min: 1, Max: 1, Parameters: []string{number}, Standard: true},
	{Name: "trunc", Local: scaledLocal(math.Trunc), Signature: "trunc(number[, digits])", Min: 1, Max: 2, Parameters: []string{number}, Standard: true},
	{Name: "coalesce", Local: coalesceLocal, Signature: "coalesce(value, value, ...)", Min: 2, Max: -1, Rule: CommonType, Standard: true},
	{Name: "nullif", Local: nullIfLocal, Signature: "nullif(value, value)", Min: 2, Max: 2, Rule: SameType, Standard: true},
	{Name: "upper", Local: textLocal(strings.ToUpper), Signature: "upper(text)", Min: 1, Max: 1, Parameters: []string{text}, Result: text, Standard: true},
	{Name: "lower", Local: textLocal(strings.ToLower), Signature: "lower(text)", Min: 1, Max: 1, Parameters: []string{text}, Result: text, Standard: true},
	{Name: "trim", Local: textLocal(strings.TrimSpace), Signature: "trim(text)", Min: 1, Max: 1, Parameters: []string{text}, Result: text, Standard: true},
	{Name: "text_contains", Local: textContainsLocal, Signature: "text_contains(text, substring)", Min: 2, Max: 2, Parameters: []string{text}, Result: boolean},
	{Name: "length", Local: lengthLocal, Signature: "length(text)", Min: 1, Max: 1, Parameters: []string{text}, Standard: true},
	{Name: "substr", Local: substrLocal, Signature: "substr(text, start, length)", Min: 3, Max: 3, Parameters: []string{text, number}, Result: text, Standard: true},
	{Name: "concat", Local: concatLocal, Signature: "concat(text, ...)", Min: 1, Max: -1, Parameters: []string{text}, Result: text, Standard: true},
	{Name: "now", Signature: "now()", Min: 0, Max: 0, Rule: Clock, Result: dateTime, Standard: true, engines: "!local"},
	{Name: "date_trunc", Signature: "date_trunc(grain, time)", Min: 2, Max: 2, Rule: Grain, engines: "!local"},
	{Name: "date_add", Signature: "date_add(grain, number, time)", Min: 3, Max: 3, Rule: DateShift, engines: "!local"},
	{Name: "date_sub", Signature: "date_sub(grain, number, time)", Min: 3, Max: 3, Rule: DateShift, engines: "!local"},
	{Name: "date_diff", Signature: "date_diff(grain, start, end)", Min: 3, Max: 3, Rule: DateDifference, engines: "!local"},
	{Name: "to_date", Signature: "to_date(time)", Min: 1, Max: 1, Rule: ToDate, engines: "!local"},
	{Name: "at_time_zone", Signature: "at_time_zone(zone, time)", Min: 2, Max: 2, Rule: AtZone, engines: "!local"},
	{Name: "array_contains", Signature: "array_contains(array, value)", Min: 2, Max: 2, Rule: ArrayContains, Parameters: []string{array, scalar}, Result: boolean, engines: "postgresql starrocks clickhouse"},
	{Name: "element_at", Signature: "element_at(collection, key)", Min: 2, Max: 2, Rule: CollectionLookup, engines: "postgresql starrocks"},
	{Name: "map_size", Signature: "map_size(map)", Min: 1, Max: 1, Access: Cardinality, Parameters: []string{mapType}, engines: "starrocks"},
	{Name: "map_keys", Signature: "map_keys(map)", Min: 1, Max: 1, Access: Keys, Parameters: []string{mapType}, Result: array, engines: "starrocks"},
	{Name: "bitmap_union", Signature: "bitmap_union(bitmap)", Min: 1, Max: 1, Aggregate: true, Parameters: []string{bitmap}, Result: bitmap, engines: "starrocks clickhouse"},
	{Name: "bitmap_count", Signature: "bitmap_count(bitmap)", Min: 1, Max: 1, Access: Cardinality, Parameters: []string{bitmap}, engines: "starrocks clickhouse"},
	{Name: "bitmap_and", Signature: "bitmap_and(bitmap, bitmap)", Min: 2, Max: 2, Parameters: []string{bitmap}, Result: bitmap, engines: "starrocks clickhouse"},
	{Name: "bitmap_or", Signature: "bitmap_or(bitmap, bitmap)", Min: 2, Max: 2, Parameters: []string{bitmap}, Result: bitmap, engines: "starrocks clickhouse"},
	{Name: "bitmap_andnot", Signature: "bitmap_andnot(bitmap, bitmap)", Min: 2, Max: 2, Parameters: []string{bitmap}, Result: bitmap, engines: "starrocks clickhouse"},
	{Name: "bitmap_xor", Signature: "bitmap_xor(bitmap, bitmap)", Min: 2, Max: 2, Parameters: []string{bitmap}, Result: bitmap, engines: "starrocks clickhouse"},
	{Name: "bitmap_contains", Signature: "bitmap_contains(bitmap, number)", Min: 2, Max: 2, Parameters: []string{bitmap, number}, Result: boolean, engines: "starrocks clickhouse"},
	{Name: "bitmap_intersects", Signature: "bitmap_intersects(bitmap, bitmap)", Min: 2, Max: 2, Parameters: []string{bitmap}, Result: boolean, engines: "starrocks clickhouse"},
	{Name: "bitmap_intersect_count", Signature: "bitmap_intersect_count(bitmap, bitmap)", Min: 2, Max: 2, Access: Cardinality, Parameters: []string{bitmap}, engines: "starrocks clickhouse"},
	{Name: "hll_union", Signature: "hll_union(hll)", Min: 1, Max: 1, Aggregate: true, Parameters: []string{hll}, Result: hll, engines: "starrocks"},
	{Name: "hll_cardinality", Signature: "hll_cardinality(hll)", Min: 1, Max: 1, Access: Cardinality, Parameters: []string{hll}, engines: "starrocks"},
	{Name: "row_number", Signature: "row_number() OVER (...)", Min: 0, Max: 0, Window: RankingWindow, engines: "!local"},
	{Name: "rank", Signature: "rank() OVER (...)", Min: 0, Max: 0, Window: RankingWindow, engines: "!local"},
	{Name: "dense_rank", Signature: "dense_rank() OVER (...)", Min: 0, Max: 0, Window: RankingWindow, engines: "!local"},
	{Name: "lag", Signature: "lag(value[, offset[, default]]) OVER (...)", Min: 1, Max: 3, Window: OffsetWindow, engines: "!local"},
	{Name: "lead", Signature: "lead(value[, offset[, default]]) OVER (...)", Min: 1, Max: 3, Window: OffsetWindow, engines: "!local"},
}

var functionsByName = func() map[string]FunctionSpec {
	result := make(map[string]FunctionSpec, len(functions))
	for _, function := range functions {
		result[function.Name] = function
	}
	return result
}()

func Function(name string) (FunctionSpec, bool) {
	spec, ok := functionsByName[name]
	return spec, ok
}

func (f FunctionSpec) Accepts(n int) bool { return n >= f.Min && (f.Max < 0 || n <= f.Max) }

func (f FunctionSpec) Available(engine string) bool {
	if engine == "local" {
		return f.Local != nil || f.Access == Presence
	}
	return supportsEngine(f.engines, engine)
}

func supportsEngine(engines, engine string) bool {
	return engine == "" || engines == "" || (engines == "!local" && engine != "local") ||
		strings.Contains(" "+engines+" ", " "+engine+" ")
}

func (f FunctionSpec) ArityError(n int) string {
	if f.Min == f.Max {
		return fmt.Sprintf("%q takes %d arguments, not %d", f.Name, f.Min, n)
	}
	if f.Max < 0 {
		return fmt.Sprintf("%q needs at least %d arguments", f.Name, f.Min)
	}
	return fmt.Sprintf("%q takes %d to %d arguments", f.Name, f.Min, f.Max)
}

// Functions returns the capability catalogue independently of the executable specification.
func Functions(engine string) []SQLCapability {
	out := make([]SQLCapability, 0, len(functions))
	for _, entry := range functions {
		if entry.Available(engine) {
			signature := entry.Signature
			if engine == "local" && entry.Access == Presence {
				signature = entry.Name + "(*)"
			}
			if entry.AllowsDistinct(engine) {
				signature += ", " + entry.Name + "(distinct value[, value, ...])"
			}
			out = append(out, SQLCapability{Name: entry.Name, Signature: signature})
		}
	}
	return out
}

func (f FunctionSpec) AllowsDistinct(engine string) bool {
	return f.Distinct && engine != "local"
}

// ResolveTypes checks the declaration's input types and resolves the result type.
func (f FunctionSpec) ResolveTypes(types []string) (string, bool) {
	if !f.Accepts(len(types)) {
		return "", false
	}
	for i, actual := range types {
		if len(f.Parameters) == 0 {
			break
		}
		expected := f.Parameters[min(i, len(f.Parameters)-1)]
		switch expected {
		case scalar:
			if !isScalar(actual) {
				return "", false
			}
		case mapType:
			if _, ok := datasource.MapShapeOf(actual); !ok && actual != datasource.TypeMap {
				return "", false
			}
		default:
			if actual != expected {
				return "", false
			}
		}
	}
	switch f.Rule {
	case CollectionLookup:
		shape, ok := datasource.MapShapeOf(types[0])
		return shape.Value, ok && types[1] == shape.Key
	case CommonType:
		kind := "null"
		for _, actual := range types {
			if kind == "null" {
				kind = actual
			} else if actual != "null" && actual != kind {
				return "", false
			}
		}
		return kind, true
	case SameType:
		return types[0], types[0] == types[1] || types[0] == "null" || types[1] == "null"
	}
	switch f.Result {
	case first:
		return types[0], true
	case "":
		return number, true
	default:
		return f.Result, true
	}
}

func isScalar(kind string) bool {
	if _, ok := datasource.MapShapeOf(kind); ok {
		return false
	}
	switch kind {
	case datasource.TypeBitmap, datasource.TypeHLL, datasource.TypePercentile, datasource.TypeOther,
		datasource.TypeMap, datasource.TypeStruct, datasource.TypeArray, datasource.TypeJSON, "blob":
		return false
	}
	return true
}
