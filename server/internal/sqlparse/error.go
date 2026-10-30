package sqlparse

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Error is why a statement was not read, and where.
//
// The position is a point in the reader's own text rather than a path in a tree, because that is
// what somebody looking at a statement can act on: "column 41" is a place they can put a cursor,
// and `from.joins[1].on.args[0]` is not. The clause is carried separately so a caller can say
// which part of the question failed without parsing the message.
type Error struct {
	// Clause is the part of the statement being read: `select`, `from`, `where`, `group`, …
	Clause string
	// Position is where in the statement. It is carried into the tree — a `*` keeps the point it was
	// written at — so a refusal raised after parsing can still say where it is about.
	Position
	Message string
}

// Position is a point in the statement somebody wrote.
type Position struct {
	// Line and Column are 1-based, counted in characters rather than bytes, because a column name
	// may be Chinese and pointing at the middle of one helps nobody.
	Line   int
	Column int
	// Offset is the byte offset of the same point, for a tool that wants to highlight a range.
	Offset int
}

func (e *Error) Error() string {
	where := fmt.Sprintf("line %d, column %d", e.Line, e.Column)
	if e.Clause != "" {
		where += " (" + e.Clause + ")"
	}
	return where + ": " + e.Message
}

// errorAt builds one from an offset in src.
func (l *lexer) errorAt(offset int, message string) error {
	return &Error{Position: positionIn(l.src, offset), Message: message}
}

// positionIn turns a byte offset into a line and a column.
func positionIn(src string, offset int) Position {
	if offset > len(src) {
		offset = len(src)
	}
	line, start := 1, 0
	for at := 0; at < offset; at++ {
		if src[at] == '\n' {
			line++
			start = at + 1
		}
	}
	return Position{Line: line, Column: utf8.RuneCountInString(src[start:offset]) + 1, Offset: offset}
}

// quoted writes a name the way a message wants to show it: bare if it reads as one, otherwise in
// the quotes it arrived in.
func quoted(name string) string {
	if name == "" {
		return "``"
	}
	if strings.ContainsAny(name, " \t\n\"'`(),.;") {
		return "`" + name + "`"
	}
	return name
}
