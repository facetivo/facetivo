// Package dialect turns a resolved question into a statement, one database at a time.
//
// A question is resolved before it gets here: every name in `Asked` is already the SQL of what it
// names — a physical column, a computed column's expression, a measure's aggregate — and every
// constant is already written the way its column holds it. What is left is the part that differs
// between engines, and that part is four functions, not a parser: how a moment is rounded, how a
// value is written, how a comparison reads, what an aggregate is called.
//
// The functions answer `false` when a database cannot write the thing. That is a result and not a
// failure of nerve: `percentile` has three different meanings in three engines, `date_trunc` does
// not exist in MySQL, and a fourth engine that cannot express a question should say so rather than
// approximate it. An approximation that is silently wrong is worse than a refusal, because a sum
// that is wrong looks exactly like a sum that is right.
package dialect

import (
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// Moment is how a column stores a point in time, which decides how it has to be read before it can
// be rounded. A datetime is one already; a text holds one written out; a number holds an instant.
type Moment struct {
	// DataType is the column's classification, and it is what says whether the value is an
	// `instant` — a moment every clock agrees on — or a `datetime`, a reading of some clock. No
	// other field repeats that: a second answer could disagree with the type.
	DataType string
	// Layout is the Go layout a text column writes its moments in — `2006-01-02`. Empty for the
	// other two.
	Layout string
	// EpochUnit is what a number counts: s, ms, us or ns. Empty for the other two.
	EpochUnit string
	// Zone is the IANA name of the zone whose clock a reading came from — what a person declared
	// because no type can say it. Empty means nobody has said, and the statement is written exactly
	// as it was before. An instant does not need it: its zone is already in the value.
	Zone string
	// Target is the zone this expression is being read in — a panel's timezone, or a zone a
	// statement asked for. Empty means no conversion.
	Target string
}

// Dialect is what one engine can write. Every function answers `false` for a thing it cannot.
type Dialect struct {
	Name string
	// Round reads a moment and rounds it to a grain, in one step: the reading is the engine's too,
	// because `to_timestamp` and `date_format` are the same idea under two names. A text column is
	// not read at all — its moment is a slice of the string, which is why a layout it cannot slice
	// is refused rather than parsed.
	Round func(expression string, at Moment, grain string) (string, bool)
	// Literal writes a value as a constant of the given kind, escaped for this engine.
	Literal func(dataType, value string) (string, bool)
	// Compare writes one comparison. Right is already a constant or an expression.
	Compare func(left, op, right string) (string, bool)
	// Zone writes a time as a wall-clock reading in another zone. An instant is one moment shown
	// differently; a wall time has to be read in its own zone before it can be shown in the new one.
	Zone func(expression string, at Moment, target string) (string, bool)
	// Call translates known platform functions with compiler-provided SQL and types.
	// Distinct bitmap/array names encode semantics; unknown native functions are rejected.
	Call func(name string, args, types []string) (string, bool)
	// Quote writes a name so that no engine reads it as a word. Every identifier the platform writes
	// goes through here, because a dataset may hold a column called `groups` — which is a keyword in
	// some engines — and the difference between a statement that runs and one that does not is two
	// characters. Names are validated as plain identifiers before they get here, so this is a wrap
	// rather than an escape.
	Quote func(name string) string
	Field func(base, field string) (string, bool)
	Index func(base, selector, kind string) (string, bool)
}

// quoteDouble and quoteBacktick are the two ways an engine says "this is a name, not a word".
func quoteDouble(name string) string   { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
func quoteBacktick(name string) string { return "`" + strings.ReplaceAll(name, "`", "``") + "`" }

// standardCall translates shared platform names, never arbitrary native functions.
func standardCall(name string, args []string) (string, bool) {
	switch name {
	case "count":
		if len(args) == 0 {
			return "count(*)", true
		}
		if len(args) != 1 {
			return "", false
		}
		return "count(" + args[0] + ")", true
	case "count_distinct":
		if len(args) != 1 {
			return "", false
		}
		return "count(distinct " + args[0] + ")", true
	case "upper", "lower", "trim", "length", "abs", "sum", "avg", "min", "max":
		if len(args) != 1 {
			return "", false
		}
	case "round":
		if len(args) != 2 {
			return "", false
		}
	case "floor", "ceil":
		if len(args) != 1 {
			return "", false
		}
	case "trunc":
		if len(args) != 1 && len(args) != 2 {
			return "", false
		}
	case "substr":
		if len(args) != 3 {
			return "", false
		}
	case "concat":
		if len(args) == 0 {
			return "", false
		}
	case "now":
		if len(args) != 0 {
			return "", false
		}
		return "now()", true
	case "coalesce":
		if len(args) < 2 {
			return "", false
		}
	// NULLIF is the spelling every engine here uses; a ratio that divides by a zero would be an
	// error rather than a gap without it, and a gap is the answer.
	case "nullif":
		if len(args) != 2 {
			return "", false
		}
	default:
		return "", false
	}
	return name + "(" + strings.Join(args, ", ") + ")", true
}

// Explicit PostgreSQL escape strings do not depend on standard_conforming_strings.
func standardLiteral(dataType, value string) (string, bool) {
	switch dataType {
	case datasource.TypeNumber:
		return number(value)
	case datasource.TypeBoolean:
		if value != "true" && value != "false" {
			return "", false
		}
		return value, true
	}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return "", false
	}
	if strings.Contains(value, "\\") {
		return "E" + quote(strings.ReplaceAll(value, "\\", "\\\\")), true
	}
	return quote(value), true
}

// Encoding the bytes avoids SQL-mode-dependent backslash parsing on MySQL-family engines and CH.
func encodedLiteral(dataType, value, decode string) (string, bool) {
	if dataType == datasource.TypeNumber || dataType == datasource.TypeBoolean {
		return standardLiteral(dataType, value)
	}
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return "", false
	}
	if strings.ContainsAny(value, "\\\n\r\t\b\x1a") {
		encoded := quote(hex.EncodeToString([]byte(value)))
		if decode == "mysql" {
			return "CONVERT(UNHEX(" + encoded + ") USING utf8mb4)", true
		}
		return "unhex(" + encoded + ")", true
	}
	return quote(value), true
}

func mysqlLiteral(dataType, value string) (string, bool) {
	return encodedLiteral(dataType, value, "mysql")
}

func binaryStringLiteral(dataType, value string) (string, bool) {
	return encodedLiteral(dataType, value, "unhex")
}

// Instant writes a moment the way a column of this kind holds one, in the zone its days are cut in.
//
// A window is compared against the column itself, so the bound has to be the same kind of thing the
// column is: a date for a date, the text a column writes its days in for a text column, a count for
// one that counts. Writing every bound as a timestamp works right up until it does not — a text
// column compares as text, where `'2026-09-30' >= '2026-09-01 00:00:00'` is true by luck and
// `'2026-09-30' <= '2026-10-01'` is a different question entirely.
//
// The zone matters for the kinds that hold wall clock time: the first day of a month in +08:00 is the
// first of the month written there, and the same instant in UTC is nine hours into the last day of
// the month before. A column that counts an epoch is an instant through and through, so its zone has
// already been folded into the number.
func Instant(when time.Time, at Moment, loc *time.Location) (string, bool) {
	if loc == nil {
		loc = time.UTC
	}
	switch at.DataType {
	case datasource.TypeDate:
		return quote(when.In(loc).Format("2006-01-02")), true
	case datasource.TypeDateTime, datasource.TypeInstant:
		return quote(when.In(loc).Format("2006-01-02 15:04:05")), true
	case datasource.TypeText:
		if at.Layout == "" {
			return "", false
		}
		return quote(when.In(loc).Format(at.Layout)), true
	case datasource.TypeNumber:
		return strconv.FormatInt(epochOf(when, at.EpochUnit), 10), true
	}
	// A time of day is not a moment: there is no date in it to be inside a window.
	return "", false
}

// epochOf is a moment as the count a column stores, in whatever unit it counts.
func epochOf(when time.Time, unit string) int64 {
	switch unit {
	case "ms":
		return when.UnixMilli()
	case "us":
		return when.UnixMicro()
	case "ns":
		return when.UnixNano()
	}
	return when.Unix()
}

// dateTrunc rounds a moment that is already one: a unit and the moment, which is what every engine
// here but MySQL calls `date_trunc`.
func dateTrunc(expression, grain string) (string, bool) {
	switch grain {
	case domain.GrainSecond, domain.GrainMinute, domain.GrainHour, domain.GrainDay,
		domain.GrainWeek, domain.GrainMonth, domain.GrainQuarter, domain.GrainYear:
		return "date_trunc('" + grain + "', " + expression + ")", true
	}
	return "", false
}

// standardRound is the round that needs no vocabulary of its own: a text moment is a slice of itself,
// a moment is `date_trunc`, and an instant is read as a time first.
//
// `clock` is the only engine-specific step — `to_timestamp`, `from_unixtime`, `toDateTime` — because
// that is the one thing the engines genuinely do not share. Everything above it is the same
// statement in all of them, which is why it lives here rather than in whichever dialect happened to
// be written first.
func standardRound(engine string, clock func(fraction string) string) func(string, Moment, string) (string, bool) {
	return func(expression string, at Moment, grain string) (string, bool) {
		switch at.DataType {
		case datasource.TypeText:
			if at.Target != "" {
				return "", false
			}
			return sliced(expression, at.Layout, grain)
		case datasource.TypeNumber:
			divisor, ok := divisorOf(at.EpochUnit)
			if !ok {
				return "", false
			}
			moment, ok := inZone(clock(expression+" / "+divisor), engine, at)
			if !ok {
				return "", false
			}
			return dateTrunc(moment, grain)
		}
		moment, ok := inZone(expression, engine, at)
		if !ok {
			return "", false
		}
		return dateTrunc(moment, grain)
	}
}

// standardCompare writes the comparisons every engine here spells the same way. The symbols are by
// name rather than by character on the question's side, because `<>` and `!=` are one operator
// written two ways and choosing between them is this function's job.
func standardCompare(left, op, right string) (string, bool) {
	switch op {
	case domain.OpEq, domain.OpNe, domain.OpGt, domain.OpGte, domain.OpLt, domain.OpLte:
		return left + " " + symbols[op] + " " + right, true
	case domain.OpIn:
		return left + " IN (" + right + ")", true
	case domain.OpNotIn:
		return left + " NOT IN (" + right + ")", true
	case domain.OpLike:
		return left + " LIKE " + right, true
	case domain.OpNotLike:
		return left + " NOT LIKE " + right, true
	case domain.OpIsNull:
		return left + " IS NULL", true
	case domain.OpIsNotNull:
		return left + " IS NOT NULL", true
	}
	return "", false
}

// symbols is the six comparisons whose SQL word is a symbol.
var symbols = map[string]string{
	domain.OpEq:  "=",
	domain.OpNe:  "<>",
	domain.OpGt:  ">",
	domain.OpGte: ">=",
	domain.OpLt:  "<",
	domain.OpLte: "<=",
}

var dialects = map[datasource.Engine]Dialect{
	datasource.PostgreSQL: postgres,
	datasource.MySQL:      mysql,
	datasource.StarRocks:  starRocks,
	datasource.Doris:      doris,
	datasource.ClickHouse: clickHouse,
	// The platform answering itself: rows it keeps, evaluated in process.
	localEngine: local,
}

// LocalEngine is the name the in-process dialect is registered under. It is not a connection type:
// no server is opened, and nothing is sent anywhere.
const localEngine datasource.Engine = "local"

// For is the dialect of one engine, and whether this build can write it.
func For(engine datasource.Engine) (Dialect, bool) {
	found, ok := dialects[engine]
	return found, ok
}

// Asked is one question after it has been resolved: the SQL fragments are written, and what is left
// is where they go. Strings rather than names because by this point every decision that needed a
// dataset has been made — a generator that still held names would have to ask about them.
type Asked struct {
	// With is what the statement named before its own `select`, in the order it named them. Each
	// body is a whole question, and the statement reads each name as a table.
	With   []With
	Select []Selection
	From   Base
	// FromAlias is what the question called its own source. Empty is "no alias", which is what a
	// single-source statement has always been.
	FromAlias string
	// Joins are the answers looked up from this one, in the order they were written: the statement is
	// a chain, and each one may name what it read before it.
	Joins []Join
	// Where and Having are written already, parentheses included: an `OR` that lost its brackets to
	// `AND`'s precedence is the quietest way to answer a different question.
	Where  []string
	Group  []int
	Having []string
	Order  []Sort
	// Limit is the window onto the answer, and 0 is no window at all — which is what a nested
	// question has, because a joined or tested answer is read whole.
	Limit  int
	Offset int
}

// Base is where the rows come from: a table, or a statement whose result stands in for one. A whole
// question is not a base — it arrives as `Join.Right`, where it is written once and named.
type Base struct {
	// Catalog is where the table lives on the engines that read outside themselves: a StarRocks
	// cluster names an Iceberg or Hive source as the first part of `catalog.schema.table`.
	Catalog string
	Schema  string
	Table   string
	SQL     string
	// Local is rows the platform keeps itself, written as constants rather than read from a table.
	Local *LocalTable
}

// Join connects a bare dataset or resolved derived query on the given condition.
type Join struct {
	// Exactly one of Base and Right is required; bare datasets need no query rendering or grouping.
	Base  *Base
	Right *Asked
	// Alias is what the joined answer is called in the statement, and what the question used to say
	// which side a column came from.
	Alias string
	// Kind is `left` or `inner`: what happens to a row here with nothing to look up.
	Kind string
	On   string
}

// Selection is one entry of a select list: the SQL, the name the answer carries it under, and what
// it holds — a joined answer's names have no column behind them, so this is all the other side knows
// about them.
type Selection struct {
	Expression string
	Alias      string
	Returns    string
}

// Sort is one entry of an order list: an expression, written.
type Sort struct {
	Expression string
	Desc       bool
}

// Render writes the statement. Nothing here decides anything: the select list is in the order the
// question named it, grouping is by position (so an expression is written once), and the order list
// is written as it was resolved.
// With is one question a statement named, and the name it reads it by.
type With struct {
	Name string
	Body Asked
}

func Render(asked Asked, written Dialect) (string, error) {
	if len(asked.Select) == 0 {
		return "", fmt.Errorf("a question that selects nothing has no answer in it")
	}
	selects := make([]string, 0, len(asked.Select))
	for _, one := range asked.Select {
		selects = append(selects, one.Expression+" AS "+written.Quote(one.Alias))
	}
	from, err := baseOf(asked.From, asked.FromAlias, written)
	if err != nil {
		return "", err
	}
	for _, join := range asked.Joins {
		if (join.Base == nil) == (join.Right == nil) {
			return "", fmt.Errorf("JOIN requires exactly one of Base and Right")
		}
		var right string
		if join.Base != nil {
			right, err = baseOf(*join.Base, join.Alias, written)
		} else {
			right, err = Render(*join.Right, written)
			right = "(" + right + ") AS " + written.Quote(join.Alias)
		}
		if err != nil {
			return "", err
		}
		kind := "LEFT"
		switch {
		case strings.EqualFold(join.Kind, domain.JoinInner):
			kind = "INNER"
		case strings.EqualFold(join.Kind, domain.JoinCross):
			// A cross join has no condition, and no engine accepts one: writing `ON` after it is a
			// statement that does not run.
			kind = "CROSS"
		}
		from += " " + kind + " JOIN " + right
		if join.On != "" {
			from += " ON " + join.On
		}
	}
	statement := "SELECT " + strings.Join(selects, ", ") + " FROM " + from
	if len(asked.Where) > 0 {
		statement += " WHERE " + strings.Join(asked.Where, " AND ")
	}
	if len(asked.Group) > 0 {
		positions := make([]string, 0, len(asked.Group))
		for _, one := range asked.Group {
			positions = append(positions, strconv.Itoa(one))
		}
		statement += " GROUP BY " + strings.Join(positions, ", ")
	}
	if len(asked.Having) > 0 {
		statement += " HAVING " + strings.Join(asked.Having, " AND ")
	}
	if len(asked.Order) > 0 {
		sorts := make([]string, 0, len(asked.Order))
		for _, one := range asked.Order {
			written := one.Expression
			if one.Desc {
				written += " DESC"
			}
			sorts = append(sorts, written)
		}
		statement += " ORDER BY " + strings.Join(sorts, ", ")
	}
	if asked.Limit > 0 {
		statement += " LIMIT " + strconv.Itoa(asked.Limit)
	}
	if asked.Offset > 0 {
		statement += " OFFSET " + strconv.Itoa(asked.Offset)
	}
	// What the statement named goes in front of what it asks. The bodies are written by this same
	// function, so a name means the same thing at every depth — and whether the engine materializes
	// one is the engine's decision, which is the whole reason to name a step instead of writing it
	// out at every place it is read.
	if len(asked.With) > 0 {
		named := make([]string, 0, len(asked.With))
		for _, one := range asked.With {
			body, err := Render(one.Body, written)
			if err != nil {
				return "", err
			}
			named = append(named, written.Quote(one.Name)+" AS ("+body+")")
		}
		statement = "WITH " + strings.Join(named, ", ") + " " + statement
	}
	if written.Name == "clickhouse" {
		// Bound input names must not be substituted with same-level output aliases.
		statement += " SETTINGS prefer_column_name_to_alias = 1"
	}
	return statement, nil
}

// baseOf is the FROM clause: what is read first, and what it is called in the statement.
//
// A joined answer makes the alias load-bearing — two sides with a column of the same name is a
// statement the database refuses — so with a join every source gets one. Without one, a table is
// written exactly as it is named.
func baseOf(base Base, alias string, written Dialect) (string, error) {
	// A derived table is always given a name — the engine requires one — while a plain table keeps
	// its own unless something has to tell it apart.
	derived := func(sql string) string {
		name := alias
		if name == "" {
			name = "data"
		}
		return sql + " AS " + written.Quote(name)
	}
	named := func(sql string) string {
		if alias == "" {
			return sql
		}
		return sql + " AS " + written.Quote(alias)
	}
	var left string
	if base.Local != nil {
		// The relation names its own value list; the alias is the caller's, added by `named` like any
		// other derived table.
		relation, err := localRelation(*base.Local, "values", written)
		if err != nil {
			return "", err
		}
		return derived("(" + relation + ")"), nil
	}
	if standing := strings.TrimSpace(base.SQL); standing != "" {
		left = derived("(" + strings.TrimSuffix(standing, ";") + ")")
	} else {
		// A schema is optional — a connection may have a default one — but a table is not.
		if !PlainName(base.Table) || (base.Schema != "" && !PlainName(base.Schema)) ||
			(base.Catalog != "" && !PlainName(base.Catalog)) {
			return "", fmt.Errorf("this dataset's table is not a name this build will write into a statement")
		}
		left = written.Quote(base.Table)
		if base.Schema != "" {
			left = written.Quote(base.Schema) + "." + written.Quote(base.Table)
		}
		if base.Catalog != "" {
			left = written.Quote(base.Catalog) + "." + left
		}
		left = named(left)
	}
	return left, nil
}

// sliceOf is where a grain's text sits in a layout that writes a moment out: `2006-01-02` read by the
// month is its first seven characters. Only year, month and day are slices — a week and a quarter are
// not substrings of anything, so a text column cannot answer for them.
//
// The offsets are one-based because every engine's `substr` is.
func sliceOf(layout, grain string) (start, length int, ok bool) {
	trimmed := strings.TrimSpace(layout)
	year := strings.Index(trimmed, "2006")
	month := strings.Index(trimmed, "01")
	day := strings.Index(trimmed, "02")
	switch grain {
	case domain.GrainYear:
		if year < 0 {
			return 0, 0, false
		}
		return year + 1, 4, true
	case domain.GrainMonth:
		if year < 0 || month < year {
			return 0, 0, false
		}
		return year + 1, month + 2 - year, true
	case domain.GrainDay:
		if year < 0 || day < year {
			return 0, 0, false
		}
		return year + 1, day + 2 - year, true
	}
	return 0, 0, false
}

// sliced is the substring clause of one text moment, or false for a grain a string cannot hold.
func sliced(expression, layout, grain string) (string, bool) {
	start, length, ok := sliceOf(layout, grain)
	if !ok {
		return "", false
	}
	return "substr(" + expression + ", " + strconv.Itoa(start) + ", " + strconv.Itoa(length) + ")", true
}

// divisorOf is how many of an epoch's units make a second: the number has to be turned into one before
// a calendar can round it.
func divisorOf(unit string) (string, bool) {
	switch unit {
	case "s":
		return "1", true
	case "ms":
		return "1000", true
	case "us":
		return "1000000", true
	case "ns":
		return "1000000000", true
	}
	return "", false
}

// PlainName says whether a name may be written as a column: letters of any script, digits, `_`,
// space and `-`, not starting with a digit or a gap. A dot is not among them: `a.b` already means a
// source and one of its columns, and a name that reads as two things is refused rather than guessed.
//
// It used to be ASCII only. That was never a property of the statement — every name here is quoted,
// and a quoted identifier may hold any character — it was a shortcut that made "订单 ID" impossible in
// a product whose labels are written in Chinese. What is still refused is what a *reader* cannot tell
// apart: an empty name, a name that starts with a digit (`1orders` reads as a number), and control
// characters.
func PlainName(name string) bool {
	if name == "" || len([]rune(name)) > 64 {
		return false
	}
	for at, letter := range []rune(name) {
		switch {
		case unicode.IsLetter(letter), letter == '_':
		case unicode.IsDigit(letter):
			if at == 0 {
				return false
			}
		case letter == ' ', letter == '-':
			if at == 0 {
				return false
			}
		default:
			return false
		}
	}
	return !strings.HasSuffix(name, " ") && !strings.HasSuffix(name, "-")
}

// quote is a string constant in the SQL every engine here accepts: single quotes, doubled inside.
func quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// number is a value that has to be a number to be written without quotes. False is anything that is
// not one — a caller's `1; drop table` is refused here rather than quoted into safety.
//
// `NaN` and the infinities parse as floats and are not literals in SQL: written unquoted they are a
// syntax error, and written quoted they are a number a comparison silently never matches. A
// hexadecimal float (`0x1p-2`) parses too and no engine here accepts it, which is why the digits are
// checked rather than trusted to the parser.
func number(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.ContainsAny(trimmed, "xXpP_") {
		return "", false
	}
	parsed, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return "", false
	}
	return trimmed, true
}
