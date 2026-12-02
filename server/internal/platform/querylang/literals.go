package querylang

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func ValidLiteral(kind, value string) bool {
	switch kind {
	case domain.TypeNull:
		return value == ""
	case datasource.TypeNumber:
		_, ok := NumberLiteral(value)
		return ok
	case datasource.TypeBoolean:
		return value == "true" || value == "false"
	default:
		return utf8.ValidString(value) && !strings.ContainsRune(value, 0)
	}
}

// NumberLiteral is a value that has to be a number to be written without quotes. False is anything that is
// not one — a caller's `1; drop table` is refused here rather than quoted into safety.
//
// `NaN` and the infinities parse as floats and are not literals in SQL: written unquoted they are a
// syntax error, and written quoted they are a number a comparison silently never matches. A
// hexadecimal float (`0x1p-2`) parses too and no engine here accepts it, which is why the digits are
// checked rather than trusted to the parser.
func NumberLiteral(value string) (string, bool) {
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
