package datasource

import "strings"

// The classification a dataset stores beside the engine's own word for a type.
//
// The engine's word answers "how is this stored"; the platform needs "what may be done with it".
// Those are different questions and they disagree on purpose: a numeric `status_code` is not a
// quantity, a varchar holding `2026-10-21` is a date to the person reading it, and `tinyint(1)` is
// a truth value in MySQL and a number everywhere else. Six engines differ in vocabulary; these
// thirteen words do not.
//
// `datetime` and `instant` are the one pair that look interchangeable and are not. A datetime is a
// reading of a clock — `09:00`, written down, with no clock named — and the same reading written
// down somewhere else is a different moment. An instant is a moment on the timeline that every
// clock agrees on: showing it in another zone respells it and changes nothing. That distinction
// decides whether a conversion is a move or a reinterpretation, so it belongs to the type and not
// to a question: `timestamptz` is an instant, `timestamp` is a reading, and no statement has to ask
// which one it was handed.
//
// Everything here is derived once, when a dataset's columns are read, and stored on the column.
// Nothing downstream classifies a native name again — a front end that guessed from a string is
// how `int8` ends up treated as a number when it is holding an epoch.
const (
	TypeText       = "text"
	TypeNumber     = "number"
	TypeBoolean    = "boolean"
	TypeDate       = "date"
	TypeTime       = "time"
	TypeDateTime   = "datetime"
	TypeInstant    = "instant"
	TypeArray      = "array"
	TypeJSON       = "json"
	TypeBitmap     = "bitmap"
	TypeHLL        = "hll"
	TypePercentile = "percentile"
	TypeMap        = "map"
	TypeOther      = "other"
)

// Types is every classification, for a form to offer and a validator to check against. The order is
// the order a list shows them: the plain kinds first, the ones that are not values after them.
func Types() []string {
	return []string{
		TypeText, TypeNumber, TypeBoolean, TypeDate, TypeTime, TypeDateTime, TypeInstant,
		TypeArray, TypeJSON, TypeBitmap, TypeHLL, TypePercentile, TypeOther,
	}
}

// KnownType is whether that is one of them, or a normalised map carrying its key and value kinds.
// A bare `map` is not a classification: without its value kind nothing downstream can say what a
// lookup returns.
func KnownType(name string) bool {
	for _, one := range Types() {
		if one == name {
			return true
		}
	}
	_, ok := MapShapeOf(name)
	return ok
}

// MapShape is a MAP's key and value, each in the platform's own words. An engine may call the key
// `varchar(65533)` and the value `bigint(20)`; downstream only needs `text` and `number`. Keeping
// both is what lets a lookup be written in the key's own kind rather than assuming every key is a
// name.
type MapShape struct {
	Key   string
	Value string
}

// MapDataType is the classification stored on a column: `map<text,number>`.
func MapDataType(shape MapShape) string {
	return TypeMap + "<" + shape.Key + "," + shape.Value + ">"
}

// MapShapeOf reads that classification back.
func MapShapeOf(dataType string) (MapShape, bool) {
	name := strings.TrimSpace(strings.ToLower(dataType))
	if !strings.HasPrefix(name, TypeMap+"<") || !strings.HasSuffix(name, ">") {
		return MapShape{}, false
	}
	key, value, ok := mapParts(name[len(TypeMap)+1 : len(name)-1])
	if !ok || !primitiveKey(key) || !KnownType(value) {
		return MapShape{}, false
	}
	return MapShape{Key: key, Value: value}, true
}

// MapOf normalises an engine's own name for a map. The key must be a primitive: the engine permits
// one, and we need to be able to write a literal in that kind for a lookup.
func MapOf(engine Engine, native string) (MapShape, bool) {
	return mapShape(engine, strings.ToLower(strings.TrimSpace(native)))
}

func mapShape(engine Engine, name string) (MapShape, bool) {
	// Only the engines that spell a map with angle brackets and whose functions we can translate.
	// ClickHouse's `Map(...)` stays `other` until its own function set is declared.
	if engine != StarRocks && engine != Doris {
		return MapShape{}, false
	}
	if !strings.HasPrefix(name, "map<") || !strings.HasSuffix(name, ">") {
		return MapShape{}, false
	}
	key, value, ok := mapParts(name[len("map<") : len(name)-1])
	if !ok {
		return MapShape{}, false
	}
	// A value may itself be a map or an array, so classification recurses through TypeOf rather
	// than through the plain engine vocabulary.
	ks, vs := TypeOf(engine, key), TypeOf(engine, value)
	if !primitiveKey(ks) {
		return MapShape{}, false
	}
	return MapShape{Key: ks, Value: vs}, true
}

// mapParts splits at the comma belonging to the outer pair: `map<varchar, map<int,string>>` has
// one comma at depth zero and one inside the nested map.
func mapParts(inner string) (string, string, bool) {
	depth := 0
	for i, r := range inner {
		switch r {
		case '<', '(':
			depth++
		case '>', ')':
			depth--
		case ',':
			if depth == 0 {
				return strings.TrimSpace(inner[:i]), strings.TrimSpace(inner[i+1:]), true
			}
		}
	}
	return "", "", false
}

func primitiveKey(kind string) bool {
	switch kind {
	case TypeText, TypeNumber, TypeBoolean, TypeDate, TypeTime, TypeDateTime, TypeInstant:
		return true
	}
	return false
}

// TypeOf turns one engine's name for a type into the platform's classification.
//
// An unknown name is `other` rather than an error: a column the platform cannot classify is still
// a column — it can be listed, described and grouped, and it refuses everything that would need to
// know what it is. Refusing the whole dataset because one column is exotic would be worse.
func TypeOf(engine Engine, native string) string {
	name := strings.TrimSpace(strings.ToLower(native))
	if name == "" {
		return TypeOther
	}
	if shape, ok := mapShape(engine, name); ok {
		return MapDataType(shape)
	}
	return classify(engine, name)
}

// classify is the engine's vocabulary for a plain (non-map) type. It is separate so mapShape can
// classify a key and a value without recursing into another map.
func classify(engine Engine, name string) string {
	switch engine {
	case PostgreSQL:
		return postgresType(name)
	case MySQL:
		return mysqlType(name)
	case StarRocks, Doris:
		return starRocksType(name)
	case ClickHouse:
		return clickHouseType(name)
	}
	return TypeOther
}

// base is the name without the size or precision it carries: `varchar(32)`, `decimal(18, 2)`,
// `datetime(6)`. It is not applied to everything — an array's brackets are its meaning — so each
// engine decides when to call it.
func base(name string) string {
	if open := strings.IndexByte(name, '('); open > 0 {
		return strings.TrimSpace(name[:open])
	}
	return name
}

// postgresType reads pgx's names. An array arrives three ways and every one of them is an array:
// the catalogue's internal spelling (`_int4`), with brackets (`int4[]`), and — what
// `information_schema` actually answers with — the word `ARRAY`, which names the container and not
// the element.
func postgresType(name string) string {
	if trimmed := strings.TrimSuffix(name, "[]"); trimmed != name {
		return TypeArray
	}
	if strings.HasPrefix(name, "_") {
		return TypeArray
	}
	// A moment is two types here, told apart by four words. The catalogue spells them out and the
	// driver writes them short, so both spellings are read, and a precision after either is dropped
	// with the rest. `time with time zone` is a clock reading with an offset that has no date to
	// place it, so it stays a time.
	switch {
	case strings.HasPrefix(name, "timestamptz"), strings.HasPrefix(name, "timestamp with time zone"):
		return TypeInstant
	case strings.HasPrefix(name, "timestamp"):
		return TypeDateTime
	}
	switch base(name) {
	case "array":
		return TypeArray
	case "bool", "boolean":
		return TypeBoolean
	case "int2", "int4", "int8", "smallint", "integer", "bigint",
		"numeric", "decimal", "real", "float4", "float8", "double precision", "money":
		return TypeNumber
	case "date":
		return TypeDate
	case "time", "timetz", "time without time zone", "time with time zone":
		return TypeTime
	case "text", "varchar", "character varying", "char", "character", "bpchar", "name",
		"uuid", "citext", "xml", "inet", "cidr", "macaddr":
		return TypeText
	case "json", "jsonb":
		return TypeJSON
	}
	return TypeOther
}

// mysqlType reads the MySQL protocol's names. `tinyint(1)` is the one type whose meaning is in its
// size — a boolean written as a number — and the driver reports it without the size, so a column
// the database calls a truth value is classified as a number here. That is the conservative
// reading: a number can be filtered and summed, a boolean cannot, and being wrong in that direction
// leaves the column usable.
func mysqlType(name string) string {
	switch base(name) {
	case "tinyint", "smallint", "mediumint", "int", "integer", "bigint",
		"decimal", "numeric", "float", "double", "real", "year":
		return TypeNumber
	case "bit":
		return TypeBoolean
	case "date":
		return TypeDate
	case "time":
		return TypeTime
	case "datetime":
		// The numbers somebody wrote, with nothing behind them.
		return TypeDateTime
	case "timestamp":
		// Kept as UTC and shown in the session's zone: the column holds a moment.
		return TypeInstant
	case "char", "varchar", "tinytext", "text", "mediumtext", "longtext", "enum", "set":
		return TypeText
	case "json":
		return TypeJSON
	}
	return TypeOther
}

// starRocksType reads what the MySQL protocol reports for StarRocks and Doris, which use the same
// driver and a different vocabulary: `largeint` is 128-bit, `string` is unbounded, and the three
// aggregate states exist only here and in ClickHouse.
func starRocksType(name string) string {
	if strings.HasPrefix(name, "array<") {
		return TypeArray
	}
	switch base(name) {
	case "boolean":
		return TypeBoolean
	case "tinyint", "smallint", "int", "bigint", "largeint",
		"float", "double", "decimal", "decimalv2", "decimalv3",
		"decimal32", "decimal64", "decimal128", "decimal256":
		return TypeNumber
	case "date":
		return TypeDate
	case "datetime":
		// Both spell a moment as `datetime` and neither keeps a zone with it.
		return TypeDateTime
	case "char", "varchar", "string":
		return TypeText
	case "json":
		return TypeJSON
	case "bitmap":
		return TypeBitmap
	case "hll":
		return TypeHLL
	case "percentile":
		return TypePercentile
	}
	return TypeOther
}

// clickHouseType reads ClickHouse's names, which wrap their meaning: `Nullable(Int32)`,
// `LowCardinality(String)`, and aggregate states as `AggregateFunction(uniq, String)`.
//
// The wrapper is stripped before anything else, because `nullable(int32)` and `int32` are the same
// column to a question. The aggregate function's own name is then what decides between the three
// states — this is the only engine where the states are indistinguishable by their outer type.
func clickHouseType(name string) string {
	inner := unwrapClickHouse(name)
	switch {
	case strings.HasPrefix(inner, "array("):
		return TypeArray
	case strings.HasPrefix(inner, "map("), strings.HasPrefix(inner, "tuple("),
		strings.HasPrefix(inner, "nested("):
		return TypeOther
	case strings.HasPrefix(inner, "aggregatefunction("),
		strings.HasPrefix(inner, "simpleaggregatefunction("):
		return clickHouseState(strings.TrimSuffix(strings.TrimPrefix(inner, "aggregatefunction("), ")"))
	}
	name = inner
	switch base(name) {
	case "bool", "boolean":
		return TypeBoolean
	case "int8", "int16", "int32", "int64", "int128", "int256",
		"uint8", "uint16", "uint32", "uint64", "uint128", "uint256",
		"float32", "float64", "decimal", "decimal32", "decimal64", "decimal128", "decimal256":
		return TypeNumber
	case "date", "date32":
		return TypeDate
	case "datetime", "datetime64":
		// Epoch seconds, and the zone in the type's own argument says how they read: a moment.
		return TypeInstant
	case "string", "fixedstring", "enum8", "enum16", "uuid", "ipv4", "ipv6":
		return TypeText
	case "json", "object":
		return TypeJSON
	}
	return TypeOther
}

// unwrapClickHouse removes the wrappers a column may carry, repeatedly: `Nullable(LowCardinality(
// String))` is a column of text, and its outer two words say nothing about what may be done with it.
func unwrapClickHouse(name string) string {
	for _, wrapper := range []string{"nullable(", "lowcardinality("} {
		for strings.HasPrefix(name, wrapper) && strings.HasSuffix(name, ")") {
			name = strings.TrimSpace(name[len(wrapper) : len(name)-1])
		}
	}
	return name
}

// clickHouseState reads an aggregate state's name: the argument list starts with the function
// that made it, and that function is the state.
func clickHouseState(name string) string {
	if comma := strings.IndexByte(name, ','); comma > 0 {
		name = name[:comma]
	}
	name = strings.TrimSpace(name)
	switch {
	case strings.Contains(name, "groupbitmap"):
		return TypeBitmap
	case strings.Contains(name, "uniq"):
		// `uniq`, `uniqCombined`, `uniqHLL12`: one algorithm's variants, one meaning.
		return TypeHLL
	case strings.Contains(name, "quantile"):
		return TypePercentile
	}
	return TypeOther
}
