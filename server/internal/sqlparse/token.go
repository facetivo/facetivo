package sqlparse

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// A statement is read as a list of tokens first, then parsed from that list. Two passes rather
// than one because every decision this grammar makes is "what comes next", and a list turns that
// into an index rather than a state machine with a one-token memory — which is the shape that
// makes a parser hard to extend later.
type tokenKind int

const (
	kindEOF tokenKind = iota
	// kindName is an identifier or a keyword. They are one kind on purpose: whether a word is a
	// keyword depends on where it stands (`region` is a column, `left` is a join kind, and a column
	// may be called `left`), so the decision belongs to the parser and not to the reader.
	kindName
	kindNumber
	// kindString is the text of a string literal with its quotes removed and its escapes resolved.
	kindString
	// kindPunct is a bracket, a comma, a dot or an operator.
	kindPunct
)

type token struct {
	kind tokenKind
	text string
	// at is the byte offset of the token's first character, which is what an error points at.
	at int
	// quoted is whether the name arrived in `"…"` or `` `…` ``. A quoted name is a name and never
	// a keyword, and its case is its own: `"sum"` names a column called sum.
	quoted bool
}

func (t token) upper() string { return strings.ToUpper(t.text) }

// ident is what this name is when it is used as a name rather than as a keyword.
//
// A bare identifier is case-insensitive in SQL — `COHORT`, `Cohort` and `cohort` are one column —
// while a quoted one is spelled as written, which is the whole reason somebody quotes it. Folding
// here means a name is folded exactly where it becomes a name, and nowhere else: a message may still
// echo `FROM` as it was typed.
func (t token) ident() string {
	if t.quoted {
		return t.text
	}
	return strings.ToLower(t.text)
}

// lexer turns text into tokens. It holds only a position: a second look at the same text produces
// the same tokens, which is what lets the parser look ahead without a second lexer.
type lexer struct {
	src string
	at  int
}

// all reads the whole statement. An unclosed quote or comment is refused here rather than at the
// end of the grammar, because the message a reader can act on is "this quote is never closed"
// and not "expected `from`".
func (l *lexer) all() ([]token, error) {
	out := make([]token, 0, len(l.src)/4+1)
	for {
		one, err := l.next()
		if err != nil {
			return nil, err
		}
		out = append(out, one)
		if one.kind == kindEOF {
			return out, nil
		}
	}
}

func (l *lexer) next() (token, error) {
	if err := l.skipSpace(); err != nil {
		return token{}, err
	}
	if l.at >= len(l.src) {
		return token{kind: kindEOF, at: l.at}, nil
	}
	start := l.at
	c := l.src[l.at]
	switch {
	case isDigit(c):
		return l.number(start), nil
	case c == '\'':
		return l.text(start)
	case c == '"' || c == '`':
		return l.quotedName(start)
	}
	// A name is read by character rather than by byte: a column called `金额` is a name somebody
	// can write without quoting it, and a reader that gave up at the first byte wider than ASCII
	// would refuse the ordinary case for half the people using it.
	if r, _ := utf8.DecodeRuneInString(l.src[l.at:]); r != utf8.RuneError && nameStart(r) {
		return l.bareName(start), nil
	}
	return l.punct(start)
}

func (l *lexer) skipSpace() error {
	for l.at < len(l.src) {
		c := l.src[l.at]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			l.at++
		case c == '-' && l.at+1 < len(l.src) && l.src[l.at+1] == '-':
			for l.at < len(l.src) && l.src[l.at] != '\n' {
				l.at++
			}
		case c == '/' && l.at+1 < len(l.src) && l.src[l.at+1] == '*':
			end := strings.Index(l.src[l.at+2:], "*/")
			if end < 0 {
				return l.errorAt(l.at, "a comment (`/*`) is never closed")
			}
			l.at += 2 + end + 2
		default:
			return nil
		}
	}
	return nil
}

func (l *lexer) number(start int) token {
	for l.at < len(l.src) && isDigit(l.src[l.at]) {
		l.at++
	}
	if l.at < len(l.src) && l.src[l.at] == '.' {
		l.at++
		for l.at < len(l.src) && isDigit(l.src[l.at]) {
			l.at++
		}
	}
	if l.at < len(l.src) && (l.src[l.at] == 'e' || l.src[l.at] == 'E') {
		mark := l.at
		l.at++
		if l.at < len(l.src) && (l.src[l.at] == '+' || l.src[l.at] == '-') {
			l.at++
		}
		if l.at < len(l.src) && isDigit(l.src[l.at]) {
			for l.at < len(l.src) && isDigit(l.src[l.at]) {
				l.at++
			}
		} else {
			l.at = mark
		}
	}
	return token{kind: kindNumber, text: l.src[start:l.at], at: start}
}

// text reads one string literal. The doubled quote is the only escape SQL has ever agreed on, and
// it is the only one accepted here: a backslash is a character in a name as often as it is an
// escape, and guessing wrong changes what a question means.
func (l *lexer) text(start int) (token, error) {
	var out strings.Builder
	l.at++
	for l.at < len(l.src) {
		c := l.src[l.at]
		if c == '\'' {
			if l.at+1 < len(l.src) && l.src[l.at+1] == '\'' {
				out.WriteByte('\'')
				l.at += 2
				continue
			}
			l.at++
			return token{kind: kindString, text: out.String(), at: start}, nil
		}
		out.WriteByte(c)
		l.at++
	}
	return token{}, l.errorAt(start, "a string is never closed")
}

func (l *lexer) quotedName(start int) (token, error) {
	quote := l.src[l.at]
	var out strings.Builder
	l.at++
	for l.at < len(l.src) {
		c := l.src[l.at]
		if c == quote {
			if l.at+1 < len(l.src) && l.src[l.at+1] == quote {
				out.WriteByte(quote)
				l.at += 2
				continue
			}
			l.at++
			return token{kind: kindName, text: out.String(), at: start, quoted: true}, nil
		}
		out.WriteByte(c)
		l.at++
	}
	return token{}, l.errorAt(start, "a quoted name is never closed")
}

func (l *lexer) bareName(start int) token {
	for l.at < len(l.src) {
		r, size := utf8.DecodeRuneInString(l.src[l.at:])
		if r == utf8.RuneError || !namePart(r) {
			break
		}
		l.at += size
	}
	return token{kind: kindName, text: l.src[start:l.at], at: start}
}

// twoChar are the operators that are one token in two characters. Every one of them has a
// one-character cousin, and reading `<=` as `<` then `=` is the classic way to accept a statement
// and run another.
var twoChar = []string{"<=", ">=", "<>", "!=", "||"}

const oneChar = "=<>+-*/%,().;"

func (l *lexer) punct(start int) (token, error) {
	if l.at+1 < len(l.src) {
		two := l.src[l.at : l.at+2]
		for _, one := range twoChar {
			if two == one {
				l.at += 2
				return token{kind: kindPunct, text: two, at: start}, nil
			}
		}
	}
	c := l.src[l.at]
	if strings.IndexByte(oneChar, c) >= 0 {
		l.at++
		return token{kind: kindPunct, text: string(c), at: start}, nil
	}
	return token{}, l.errorAt(start, "`"+string(c)+"` is not part of a statement this build reads")
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// nameStart and namePart are what an unquoted name may begin with and hold. Letters from any
// script, because a column name is whatever somebody named it; a digit may not begin one, because
// `1e5` is a number.
func nameStart(r rune) bool { return r == '_' || r == '$' || unicode.IsLetter(r) }

func namePart(r rune) bool {
	return nameStart(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r)
}
