package provider

import (
	"strings"
	"unicode"
)

// A model's working-out reaches a client in one of two ways. A server that runs a reasoning
// parser puts it in a field of its own (`reasoning_content`, or `reasoning` in newer ones). Older
// servers, and a plain OpenAI-compatible endpoint with a thinking template, leave it inline at the
// head of the content between tags. Both mean the same thing to a reader, so both are turned into
// Delta.Reasoning here — the rest of the platform should not have to know which server it is
// talking to.
const (
	thinkOpen  = "<think>"
	thinkClose = "</think>"
)

// thinkSplitter routes inline working-out out of the content channel. It holds back a tail that
// could be half a tag: a stream splits wherever it likes, and `</thi` + `nk>` is one tag in two
// pieces.
type thinkSplitter struct {
	inThink bool
	// afterThink is the moment right after the working-out ends, where the blank lines a model
	// puts between its thinking and its answer would otherwise become the first two lines of it.
	afterThink bool
	held       string
}

func (s *thinkSplitter) feed(chunk string) (text, reasoning string) {
	s.held += chunk
	for {
		lower := strings.ToLower(s.held)
		if s.afterThink {
			trimmed := strings.TrimLeftFunc(s.held, unicode.IsSpace)
			if trimmed != "" {
				s.afterThink = false
				s.held = trimmed
				// The loop recomputes `lower` from what was just kept.
				continue
			}
			// Nothing but spacing so far: it may still be the start of the answer, and it is
			// not part of it.
			s.held = ""
			return text, reasoning
		}
		if !s.inThink {
			index := strings.Index(lower, thinkOpen)
			if index < 0 {
				keep := partialTagSuffix(lower, thinkOpen)
				text += s.held[:len(s.held)-keep]
				s.held = s.held[len(s.held)-keep:]
				return text, reasoning
			}
			text += s.held[:index]
			s.held = s.held[index+len(thinkOpen):]
			s.inThink = true
			continue
		}
		index := strings.Index(lower, thinkClose)
		if index < 0 {
			// Everything held is the working-out, except a tail that may still become the tag
			// that ends it.
			keep := partialTagSuffix(lower, thinkClose)
			reasoning += s.held[:len(s.held)-keep]
			s.held = s.held[len(s.held)-keep:]
			return text, reasoning
		}
		reasoning += s.held[:index]
		s.held = s.held[index+len(thinkClose):]
		s.inThink = false
		s.afterThink = true
	}
}

// flush is whatever the splitter is still holding when the stream ends. A model that stopped
// mid-thought keeps what it wrote: an unterminated tag is a truncated answer, not a parse error.
func (s *thinkSplitter) flush() (text, reasoning string) {
	rest := s.held
	s.held = ""
	if s.inThink {
		return "", rest
	}
	return rest, ""
}

// partialTagSuffix is how many bytes at the end of lower could still become tag. An empty string
// means the tail is settled and can be sent.
func partialTagSuffix(lower, tag string) int {
	longest := len(tag) - 1
	if longest > len(lower) {
		longest = len(lower)
	}
	for size := longest; size > 0; size-- {
		if strings.HasSuffix(lower, tag[:size]) {
			return size
		}
	}
	return 0
}
