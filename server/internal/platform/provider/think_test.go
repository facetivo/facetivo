package provider

import "testing"

// A model that thinks before it answers has two ways of saying so: a server with a reasoning
// parser sends the working-out in its own field, and a plain endpoint leaves it inline at the head
// of the content. The reader sees the same thing either way, and so should the rest of the
// platform — this is the splitter that makes that true.

func TestInlineWorkingOutBecomesReasoning(t *testing.T) {
	var splitter thinkSplitter
	text, reasoning := splitter.feed("<think>weighing the options</think>The answer is 42.")
	if text != "The answer is 42." {
		t.Fatalf("text = %q", text)
	}
	if reasoning != "weighing the options" {
		t.Fatalf("reasoning = %q", reasoning)
	}
}

// A stream splits wherever it likes, including in the middle of a tag. Holding back a tail that
// could still become one is what keeps `</thi` + `nk>` from leaking into the answer.
func TestATagSplitAcrossChunksIsStillATag(t *testing.T) {
	var splitter thinkSplitter
	pieces := []string{"<thi", "nk>half a thought</thi", "nk>", "the answer"}
	var text, reasoning string
	for _, piece := range pieces {
		part, thought := splitter.feed(piece)
		text += part
		reasoning += thought
	}
	rest, tail := splitter.flush()
	text += rest
	reasoning += tail
	if text != "the answer" {
		t.Fatalf("text = %q", text)
	}
	if reasoning != "half a thought" {
		t.Fatalf("reasoning = %q", reasoning)
	}
}

// A model that stopped mid-thought keeps what it wrote: it is a truncated answer, not a parse
// error, and losing it would lose the only thing the run produced.
func TestAnUnfinishedThoughtIsKeptAsReasoning(t *testing.T) {
	var splitter thinkSplitter
	text, reasoning := splitter.feed("<think>still going")
	rest, tail := splitter.flush()
	text += rest
	reasoning += tail
	if text != "" {
		t.Fatalf("text = %q", text)
	}
	if reasoning != "still going" {
		t.Fatalf("reasoning = %q", reasoning)
	}
}

// Content with no tags passes through untouched, which is the path every server with a reasoning
// parser takes.
func TestContentWithoutTagsIsAllText(t *testing.T) {
	var splitter thinkSplitter
	text, reasoning := splitter.feed("plain answer, no tags")
	if text != "plain answer, no tags" || reasoning != "" {
		t.Fatalf("text = %q reasoning = %q", text, reasoning)
	}
}

// An answer that only ever mentions the tag inline lower-case is still a tag: models do not agree
// on the capitalisation.
func TestTheTagIsCaseInsensitive(t *testing.T) {
	var splitter thinkSplitter
	text, reasoning := splitter.feed("<THINK>hmm</Think>done")
	if text != "done" || reasoning != "hmm" {
		t.Fatalf("text = %q reasoning = %q", text, reasoning)
	}
}

// The blank lines between thinking and answer are not the beginning of the answer: a reply that
// opened with two newlines would draw an empty paragraph above every first sentence.
func TestTheAnswerStartsWhereTheTextStarts(t *testing.T) {
	var splitter thinkSplitter
	text, _ := splitter.feed("<think>hmm</think>\n\nthe answer")
	if text != "the answer" {
		t.Fatalf("text = %q", text)
	}
}
