package datasource

import "testing"

// The classification is the one place an engine's vocabulary becomes the platform's, and every
// rule downstream trusts it. These are the names each engine actually reports, including the ones
// that wrap or pluralise: a table test is cheaper than finding out through a wrong number.
func TestTypeOf(t *testing.T) {
	cases := []struct {
		engine Engine
		native string
		want   string
	}{
		// PostgreSQL: pgx reports typnames, lower-cased here, and an array has three spellings —
		// `_int4` from the catalogue, `int4[]`, and the word `ARRAY` that information_schema
		// answers with, which is the one a dataset's columns are read through.
		{PostgreSQL, "bool", TypeBoolean},
		{PostgreSQL, "integer", TypeNumber},
		{PostgreSQL, "int8", TypeNumber},
		{PostgreSQL, "numeric(18,2)", TypeNumber},
		{PostgreSQL, "date", TypeDate},
		{PostgreSQL, "time without time zone", TypeTime},
		{PostgreSQL, "timetz", TypeTime},
		{PostgreSQL, "timestamptz", TypeInstant},
		{PostgreSQL, "timestamp with time zone", TypeInstant},
		{PostgreSQL, "timestamp without time zone", TypeDateTime},
		{PostgreSQL, "timestamp", TypeDateTime},
		{PostgreSQL, "character varying(32)", TypeText},
		{PostgreSQL, "uuid", TypeText},
		{PostgreSQL, "jsonb", TypeJSON},
		{PostgreSQL, "bytea", TypeOther},
		{PostgreSQL, "_int4", TypeArray},
		{PostgreSQL, "int4[]", TypeArray},
		{PostgreSQL, "ARRAY", TypeArray},
		{PostgreSQL, "array", TypeArray},
		{PostgreSQL, "interval", TypeOther},
		{PostgreSQL, "", TypeOther},

		// MySQL: the driver drops the size, so `tinyint(1)` cannot be told from `tinyint(4)`.
		{MySQL, "bigint", TypeNumber},
		{MySQL, "tinyint", TypeNumber},
		{MySQL, "decimal", TypeNumber},
		{MySQL, "date", TypeDate},
		{MySQL, "time", TypeTime},
		{MySQL, "datetime", TypeDateTime},
		{MySQL, "timestamp", TypeInstant},
		{MySQL, "varchar", TypeText},
		{MySQL, "enum", TypeText},
		{MySQL, "json", TypeJSON},
		{MySQL, "blob", TypeOther},

		// StarRocks and Doris share the MySQL protocol and their own vocabulary.
		{StarRocks, "largeint", TypeNumber},
		{StarRocks, "decimal128(38,10)", TypeNumber},
		{StarRocks, "date", TypeDate},
		{StarRocks, "datetime", TypeDateTime},
		{StarRocks, "varchar", TypeText},
		{StarRocks, "string", TypeText},
		{StarRocks, "array<int>", TypeArray},
		{StarRocks, "bitmap", TypeBitmap},
		{StarRocks, "hll", TypeHLL},
		{StarRocks, "percentile", TypePercentile},
		{Doris, "bitmap", TypeBitmap},

		// ClickHouse: wrappers first, then the aggregate states, which are the only place the
		// three states cannot be told apart by their outer type.
		{ClickHouse, "Nullable(Int32)", TypeNumber},
		{ClickHouse, "LowCardinality(String)", TypeText},
		{ClickHouse, "Nullable(LowCardinality(String))", TypeText},
		{ClickHouse, "DateTime64(3)", TypeInstant},
		{ClickHouse, "DateTime('Asia/Shanghai')", TypeInstant},
		{ClickHouse, "Array(String)", TypeArray},
		{ClickHouse, "Map(String, UInt8)", TypeOther},
		{ClickHouse, "AggregateFunction(groupBitmap, UInt64)", TypeBitmap},
		{ClickHouse, "AggregateFunction(uniq, String)", TypeHLL},
		{ClickHouse, "AggregateFunction(uniqCombined, String)", TypeHLL},
		{ClickHouse, "AggregateFunction(quantiles(0.5, 0.9), Float64)", TypePercentile},
		{ClickHouse, "AggregateFunction(quantileTiming(0.95), Float64)", TypePercentile},
		{ClickHouse, "UUID", TypeText},

		// An engine the build does not know classifies nothing rather than guessing.
		{Engine("sqlite"), "integer", TypeOther},
	}

	for _, one := range cases {
		got := TypeOf(one.engine, one.native)
		if got != one.want {
			t.Errorf("TypeOf(%s, %q) = %q, want %q", one.engine, one.native, got, one.want)
		}
	}
}

// Every classification is in the list, and nothing else is: a form offering one the validator
// refuses, or a validator accepting a word no engine maps to, would be two lists drifting apart.
func TestTypesAreClosed(t *testing.T) {
	for _, one := range Types() {
		if !KnownType(one) {
			t.Errorf("Types() offers %q but KnownType refuses it", one)
		}
	}
	for _, one := range []string{"", "text ", "Text", "integer", "sketch"} {
		if KnownType(one) {
			t.Errorf("KnownType(%q) = true, want false", one)
		}
	}
}

// A MAP is normalised once, when the engine's columns are read: the engine's vocabulary for the key
// and the value is replaced by the platform's, so no rule downstream parses `varchar(65533)` again.
func TestMapNormalisation(t *testing.T) {
	cases := []struct {
		engine Engine
		native string
		want   string
	}{
		{StarRocks, "map<varchar(65533),bigint(20)>", "map<text,number>"},
		{Doris, "MAP<VARCHAR(32),DOUBLE>", "map<text,number>"},
		{StarRocks, "map<int,string>", "map<number,text>"},
		{StarRocks, "map<date,decimal(18,2)>", "map<date,number>"},
		{StarRocks, "map<varchar,array<int>>", "map<text,array>"},
		{StarRocks, "map<varchar,map<varchar,int>>", "map<text,map<text,number>>"},
		{ClickHouse, "Map(String, Int64)", "other"},
		// A composite key cannot be written as a literal, so the column stays unclassified.
		{StarRocks, "map<array<int>,bigint>", "other"},
		{PostgreSQL, "jsonb", "json"},
	}
	for _, one := range cases {
		got := TypeOf(one.engine, one.native)
		if got != one.want {
			t.Errorf("TypeOf(%s, %q) = %q, want %q", one.engine, one.native, got, one.want)
		}
		if !KnownType(got) {
			t.Errorf("%q is not a known classification", got)
		}
	}

	shape, ok := MapShapeOf("map<text,number>")
	if !ok || shape.Key != TypeText || shape.Value != TypeNumber {
		t.Fatalf("MapShapeOf = %+v, %v", shape, ok)
	}
	if KnownType(TypeMap) {
		t.Error("a bare map without a value kind is not a classification")
	}
	if _, ok := MapShapeOf("map<array,number>"); ok {
		t.Error("a composite key must not come back as a map")
	}
}
