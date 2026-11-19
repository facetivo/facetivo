package datasource

import (
	"fmt"
	"strings"
)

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
	TypeStruct     = "struct"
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
		TypeArray, TypeStruct, TypeJSON, TypeBitmap, TypeHLL, TypePercentile, TypeOther,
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

// TypeShape keeps native structure independent of semantic aliases.
type TypeShape struct {
	Kind       string
	NativeType string
	Fields     []TypeField
	Element    *TypeShape
	Key        *TypeShape
	Value      *TypeShape
}

// TypeField preserves case so field lookups match native identifiers.
type TypeField struct {
	Name string
	Type TypeShape
}

// ParseType avoids guessing subtypes: incomplete metadata must not grant execution capabilities.
func ParseType(engine Engine, native string) (TypeShape, error) {
	name := strings.TrimSpace(native)
	parser := typeParser{engine: engine, input: name}
	if engine != StarRocks && engine != Doris {
		return parser.conservative(name, 1)
	}
	token := parser.word()
	if !containerType(token) {
		return TypeShape{Kind: classify(engine, strings.ToLower(name)), NativeType: name}, nil
	}
	parser.space()
	if parser.pos == len(name) {
		return TypeShape{Kind: strings.ToLower(token), NativeType: name}, nil
	}
	parser.pos = 0
	shape, err := parser.node(1)
	if err != nil {
		return TypeShape{}, err
	}
	parser.space()
	if parser.pos != len(name) {
		return TypeShape{}, parser.invalid("unexpected trailing input")
	}
	return shape, nil
}

const (
	maxTypeDepth = 64
	maxTypeNodes = 4096
)

type typeParser struct {
	engine Engine
	input  string
	pos    int
	nodes  int
}

func containerType(name string) bool {
	switch strings.ToLower(name) {
	case TypeStruct, TypeArray, TypeMap:
		return true
	}
	return false
}

func (p *typeParser) invalid(reason string) error {
	return fmt.Errorf("invalid native type %q at byte %d: %s", p.input, p.pos, reason)
}

func (p *typeParser) space() {
	for p.pos < len(p.input) && strings.ContainsRune(" \t\r\n\f", rune(p.input[p.pos])) {
		p.pos++
	}
}

func (p *typeParser) take(ch byte) bool {
	p.space()
	if p.pos < len(p.input) && p.input[p.pos] == ch {
		p.pos++
		return true
	}
	return false
}

func (p *typeParser) word() string {
	start := p.pos
	for p.pos < len(p.input) {
		ch := p.input[p.pos]
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' ||
			ch >= '0' && ch <= '9' || ch == '_' || ch == '$' || ch >= 0x80) {
			break
		}
		p.pos++
	}
	return p.input[start:p.pos]
}

func (p *typeParser) count(depth int) error {
	if depth > maxTypeDepth {
		return p.invalid("type depth exceeds 64")
	}
	p.nodes++
	if p.nodes > maxTypeNodes {
		return p.invalid("type node count exceeds 4096")
	}
	return nil
}

func (p *typeParser) conservative(native string, depth int) (TypeShape, error) {
	if err := p.count(depth); err != nil {
		return TypeShape{}, err
	}
	native = strings.TrimSpace(native)
	name := strings.ToLower(native)
	shape := TypeShape{Kind: classify(p.engine, name), NativeType: native}
	var element string
	switch p.engine {
	case PostgreSQL:
		if strings.HasSuffix(name, "[]") {
			element = strings.TrimSpace(native[:len(native)-2])
		} else if strings.HasPrefix(name, "_") {
			// Only pgx built-ins make the _ prefix reliable evidence of an element type.
			switch name[1:] {
			case "bool", "int2", "int4", "int8", "numeric", "float4", "float8", "money",
				"date", "time", "timetz", "timestamp", "timestamptz", "text", "varchar", "bpchar",
				"name", "uuid", "citext", "xml", "inet", "cidr", "macaddr", "json", "jsonb":
				element = native[1:]
			}
		}
	case ClickHouse:
		open := strings.IndexByte(native, '(')
		if open < 0 {
			return shape, nil
		}
		wrapper := strings.ToLower(strings.TrimSpace(native[:open]))
		if wrapper != TypeArray && wrapper != "nullable" && wrapper != "lowcardinality" {
			return shape, nil
		}
		inner, err := p.arrayArgument(native, open)
		if err != nil {
			return TypeShape{}, err
		}
		child, err := p.conservative(inner, depth+1)
		if err != nil {
			return TypeShape{}, err
		}
		if wrapper != TypeArray {
			if child.Kind != TypeArray {
				return shape, nil
			}
			child.NativeType = native
			return child, nil
		}
		shape.Kind = TypeArray
		if child.Kind != TypeOther {
			shape.Element = &child
		}
		return shape, nil
	}
	if element != "" {
		child, err := p.conservative(element, depth+1)
		if err != nil {
			return TypeShape{}, err
		}
		if child.Kind != TypeOther {
			shape.Element = &child
		}
	}
	return shape, nil
}

// Ignore nested and quoted commas so scalar precision is not mistaken for extra arguments.
func (p *typeParser) arrayArgument(native string, open int) (string, error) {
	level := 1
	var quote byte
	for i := open + 1; i < len(native); i++ {
		ch := native[i]
		if quote != 0 {
			if ch == '\\' {
				i++
			} else if ch == quote {
				if i+1 < len(native) && native[i+1] == quote {
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '(':
			level++
		case ')':
			level--
			if level == 0 {
				inner := strings.TrimSpace(native[open+1 : i])
				if inner == "" || i != len(native)-1 {
					return "", p.invalid("empty array argument or unexpected trailing input")
				}
				return inner, nil
			}
		case ',':
			if level == 1 {
				return "", p.invalid("array wrappers require one type argument")
			}
		}
	}
	return "", p.invalid("expected ) after array argument")
}

func (p *typeParser) node(depth int) (TypeShape, error) {
	if err := p.count(depth); err != nil {
		return TypeShape{}, err
	}
	p.space()
	start := p.pos
	name := p.word()
	if name == "" || name[0] >= '0' && name[0] <= '9' {
		return TypeShape{}, p.invalid("a type name is required")
	}
	shape := TypeShape{Kind: classify(p.engine, strings.ToLower(name))}
	if containerType(name) {
		shape.Kind = strings.ToLower(name)
		if !p.take('<') {
			return TypeShape{}, p.invalid("expected < after container type")
		}
		switch shape.Kind {
		case TypeStruct:
			for {
				field, err := p.fieldName()
				if err != nil {
					return TypeShape{}, err
				}
				child, err := p.node(depth + 1)
				if err != nil {
					return TypeShape{}, err
				}
				shape.Fields = append(shape.Fields, TypeField{Name: field, Type: child})
				if !p.take(',') {
					break
				}
			}
		case TypeArray:
			child, err := p.node(depth + 1)
			if err != nil {
				return TypeShape{}, err
			}
			shape.Element = &child
		case TypeMap:
			key, err := p.node(depth + 1)
			if err != nil {
				return TypeShape{}, err
			}
			if !p.take(',') {
				return TypeShape{}, p.invalid("expected comma between map key and value")
			}
			value, err := p.node(depth + 1)
			if err != nil {
				return TypeShape{}, err
			}
			shape.Key, shape.Value = &key, &value
		}
		if !p.take('>') {
			return TypeShape{}, p.invalid("expected > after container contents")
		}
	} else {
		end := p.pos
		if p.take('(') {
			for {
				p.space()
				digits := p.pos
				for p.pos < len(p.input) && p.input[p.pos] >= '0' && p.input[p.pos] <= '9' {
					p.pos++
				}
				if p.pos == digits {
					return TypeShape{}, p.invalid("expected numeric type parameter")
				}
				if !p.take(',') {
					break
				}
			}
			if !p.take(')') {
				return TypeShape{}, p.invalid("expected ) after type parameters")
			}
			end = p.pos
		}
		p.pos = end
	}
	shape.NativeType = p.input[start:p.pos]
	return shape, nil
}

func (p *typeParser) fieldName() (string, error) {
	p.space()
	name := ""
	if p.pos < len(p.input) && (p.input[p.pos] == '`' || p.input[p.pos] == '"') {
		quote := p.input[p.pos]
		p.pos++
		var field strings.Builder
		closed := false
		for p.pos < len(p.input) {
			ch := p.input[p.pos]
			p.pos++
			if ch == quote {
				if p.pos < len(p.input) && p.input[p.pos] == quote {
					p.pos++
				} else {
					closed = true
					break
				}
			}
			field.WriteByte(ch)
		}
		if !closed {
			return "", p.invalid("unterminated field identifier")
		}
		name = field.String()
	} else {
		name = p.word()
		if len(name) > 0 && name[0] >= '0' && name[0] <= '9' {
			return "", p.invalid("invalid field identifier")
		}
	}
	if name == "" {
		return "", p.invalid("a struct field name is required")
	}
	end := p.pos
	p.space()
	spaced := p.pos > end
	if !p.take(':') && !spaced {
		return "", p.invalid("expected whitespace or colon after field name")
	}
	return name, nil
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
	return mapShapeOf(dataType, 1)
}

func mapShapeOf(dataType string, depth int) (MapShape, bool) {
	name := strings.TrimSpace(strings.ToLower(dataType))
	if depth >= maxTypeDepth || !strings.HasPrefix(name, TypeMap+"<") || !strings.HasSuffix(name, ">") {
		return MapShape{}, false
	}
	key, value, ok := mapParts(name[len(TypeMap)+1 : len(name)-1])
	if !ok || !primitiveKey(key) {
		return MapShape{}, false
	}
	known := false
	for _, kind := range Types() {
		if value == kind {
			known = true
			break
		}
	}
	if !known {
		_, known = mapShapeOf(value, depth+1)
	}
	if !known {
		return MapShape{}, false
	}
	return MapShape{Key: key, Value: value}, true
}

// MapOf normalises an engine's own name for a map. The key must be a primitive: the engine permits
// one, and we need to be able to write a literal in that kind for a lookup.
func MapOf(engine Engine, native string) (MapShape, bool) {
	if engine != StarRocks && engine != Doris {
		return MapShape{}, false
	}
	shape, err := ParseType(engine, native)
	if err != nil || shape.Kind != TypeMap || shape.Key == nil || shape.Value == nil ||
		!primitiveKey(shape.Key.Kind) {
		return MapShape{}, false
	}
	return MapShape{Key: shape.Key.Kind, Value: legacyType(*shape.Value)}, true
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
	shape, err := ParseType(engine, native)
	if err != nil {
		return TypeOther
	}
	return legacyType(shape)
}

// Preserve legacy classification strings; TypeShape carries the nested detail.
func legacyType(shape TypeShape) string {
	if shape.Kind != TypeMap {
		return shape.Kind
	}
	if shape.Key == nil || shape.Value == nil || !primitiveKey(shape.Key.Kind) {
		return TypeOther
	}
	return MapDataType(MapShape{Key: shape.Key.Kind, Value: legacyType(*shape.Value)})
}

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
