package querylang

import (
	"strings"
	"unicode"
)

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
