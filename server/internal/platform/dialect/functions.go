package dialect

import (
	"fmt"
	"strings"
)

// FunctionSpec is the shared language entry for a known call. The binder still checks argument
// types and field permissions. Dialects can override its physical spelling.
type FunctionSpec struct {
	Name      string `json:"name"`
	Signature string `json:"signature"`
	Min, Max  int    `json:"-"` // Max < 0 means variadic.
	Aggregate bool   `json:"-"`
	Release   bool   `json:"-"` // An aggregate can discharge authorized statistical inputs.
	Standard  bool   `json:"-"`
	engines   string
}

var functions = []FunctionSpec{
	{"count", "count([value])", 0, 1, true, false, true, ""},
	{"sum", "sum(number)", 1, 1, true, true, true, "!local"},
	{"avg", "avg(number)", 1, 1, true, true, true, "!local"},
	{"min", "min(value)", 1, 1, true, true, true, "!local"},
	{"max", "max(value)", 1, 1, true, true, true, "!local"},
	{"percentile", "percentile(number, probability)", 2, 2, true, true, false, "postgresql starrocks doris clickhouse"},
	{"arg_min", "arg_min(value, sort_key)", 2, 2, true, false, false, "postgresql starrocks doris clickhouse"},
	{"arg_max", "arg_max(value, sort_key)", 2, 2, true, false, false, "postgresql starrocks doris clickhouse"},
	{"grouping", "grouping(grouping_key)", 1, 1, true, false, false, "postgresql starrocks doris clickhouse"},
	{"abs", "abs(number)", 1, 1, false, false, true, ""},
	{"round", "round(number, digits)", 2, 2, false, false, true, ""},
	{"floor", "floor(number)", 1, 1, false, false, true, ""},
	{"ceil", "ceil(number)", 1, 1, false, false, true, ""},
	{"trunc", "trunc(number[, digits])", 1, 2, false, false, true, ""},
	{"coalesce", "coalesce(value, value, ...)", 2, -1, false, false, true, ""},
	{"nullif", "nullif(value, value)", 2, 2, false, false, true, ""},
	{"upper", "upper(text)", 1, 1, false, false, true, ""},
	{"lower", "lower(text)", 1, 1, false, false, true, ""},
	{"trim", "trim(text)", 1, 1, false, false, true, ""},
	{"length", "length(text)", 1, 1, false, false, true, ""},
	{"substr", "substr(text, start, length)", 3, 3, false, false, true, ""},
	{"concat", "concat(text, ...)", 1, -1, false, false, true, ""},
	{"now", "now()", 0, 0, false, false, true, "!local"},
	{"date_trunc", "date_trunc(grain, time)", 2, 2, false, false, false, "!local"},
	{"date_add", "date_add(grain, number, time)", 3, 3, false, false, false, "!local"},
	{"date_sub", "date_sub(grain, number, time)", 3, 3, false, false, false, "!local"},
	{"date_diff", "date_diff(grain, start, end)", 3, 3, false, false, false, "!local"},
	{"to_date", "to_date(time)", 1, 1, false, false, false, "!local"},
	{"at_time_zone", "at_time_zone(zone, time)", 2, 2, false, false, false, "!local"},
	{"array_contains", "array_contains(array, value)", 2, 2, false, false, false, "postgresql starrocks doris clickhouse"},
	{"element_at", "element_at(collection, key)", 2, 2, false, false, false, "postgresql starrocks doris"},
	{"map_size", "map_size(map)", 1, 1, false, false, false, "starrocks doris"},
	{"map_keys", "map_keys(map)", 1, 1, false, false, false, "starrocks doris"},
	{"bitmap_union", "bitmap_union(bitmap)", 1, 1, true, false, false, "starrocks doris clickhouse"},
	{"bitmap_count", "bitmap_count(bitmap)", 1, 1, false, false, false, "starrocks doris clickhouse"},
	{"bitmap_and", "bitmap_and(bitmap, bitmap)", 2, 2, false, false, false, "starrocks doris clickhouse"},
	{"bitmap_or", "bitmap_or(bitmap, bitmap)", 2, 2, false, false, false, "starrocks doris clickhouse"},
	{"bitmap_andnot", "bitmap_andnot(bitmap, bitmap)", 2, 2, false, false, false, "starrocks doris clickhouse"},
	{"bitmap_xor", "bitmap_xor(bitmap, bitmap)", 2, 2, false, false, false, "starrocks doris clickhouse"},
	{"bitmap_contains", "bitmap_contains(bitmap, number)", 2, 2, false, false, false, "starrocks doris clickhouse"},
	{"bitmap_intersects", "bitmap_intersects(bitmap, bitmap)", 2, 2, false, false, false, "starrocks doris clickhouse"},
	{"bitmap_intersect_count", "bitmap_intersect_count(bitmap, bitmap)", 2, 2, false, false, false, "starrocks doris clickhouse"},
	{"hll_union", "hll_union(hll)", 1, 1, true, false, false, "starrocks doris"},
	{"hll_cardinality", "hll_cardinality(hll)", 1, 1, false, false, false, "starrocks doris"},
	{"row_number", "row_number() OVER (...)", 0, 0, false, false, false, "!local"},
	{"rank", "rank() OVER (...)", 0, 0, false, false, false, "!local"},
	{"dense_rank", "dense_rank() OVER (...)", 0, 0, false, false, false, "!local"},
	{"lag", "lag(value[, offset[, default]]) OVER (...)", 1, 3, false, false, false, "!local"},
	{"lead", "lead(value[, offset[, default]]) OVER (...)", 1, 3, false, false, false, "!local"},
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
	return engine == "" || f.engines == "" || (f.engines == "!local" && engine != "local") ||
		strings.Contains(" "+f.engines+" ", " "+engine+" ")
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

// Functions returns the call catalogue for completion and prompting. An empty engine lists all
// functions, with engine-specific rules applied by the checked compiler at invocation.
func Functions(engine string) []FunctionSpec {
	out := make([]FunctionSpec, 0, len(functions))
	for _, entry := range functions {
		if entry.Available(engine) {
			if entry.Name == "count" && engine != "local" {
				entry.Signature += ", count(distinct value)"
			}
			out = append(out, entry)
		}
	}
	return out
}
