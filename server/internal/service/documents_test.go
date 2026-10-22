package service

import (
	"strings"
	"testing"
)

// A slug is what a URL carries, so the cases that matter are the ones a real title produces:
// punctuation, a title that is not English, a title that is nothing at all.
func TestSlugify(t *testing.T) {
	cases := []struct {
		title string
		want  string
	}{
		{"Q3 revenue", "q3-revenue"},
		{"  Quarterly   report  ", "quarterly-report"},
		{"Q3 / Q4 comparison", "q3-q4-comparison"},
		{"周报 2026 第 4 周", "周报-2026-第-4-周"},
		{"!!!", "page"},
		{"", "page"},
		{"---", "page"},
		{"a_b", "a-b"},
	}
	for _, one := range cases {
		if got := slugify(one.title); got != one.want {
			t.Errorf("slugify(%q) = %q, want %q", one.title, got, one.want)
		}
	}
}

// A long title must not become a long URL, and the cut must not leave a hyphen hanging at the end.
func TestSlugifyTruncates(t *testing.T) {
	slug := slugify(strings.Repeat("quarter ", 40))
	if len([]rune(slug)) > maxDocumentSlugRunes {
		t.Fatalf("slug is %d runes, want at most %d", len([]rune(slug)), maxDocumentSlugRunes)
	}
	if strings.HasSuffix(slug, "-") || strings.HasPrefix(slug, "-") {
		t.Fatalf("slug %q has a hanging hyphen", slug)
	}
}

// Where a page may not go: itself, or anything it already contains. The walk goes up from the
// destination, which is the same question asked the cheap way.
func TestInsideSubtree(t *testing.T) {
	a, b, c, d := "a", "b", "c", "d"
	parentOf := map[string]*string{
		a: nil, // a is a root
		b: &a,  // b is a child of a
		c: &b,  // c is a grandchild
		d: nil, // d is another root
	}
	cases := []struct {
		moving string
		from   string
		want   bool
	}{
		{"a", "a", true},   // onto itself
		{"a", "b", true},   // onto a child
		{"a", "c", true},   // onto a grandchild
		{"b", "c", true},   // a branch onto its own leaf
		{"a", "d", false},  // another root is fine
		{"c", "a", false},  // a leaf may go anywhere outside itself
		{"d", "a", true},   // except inside somebody else's tree? no: a is not d's descendant
	}
	// The last case is the interesting one: "insideSubtree" answers about the destination's
	// ancestry, and `d` is not on it, so moving d under a is allowed.
	cases[len(cases)-1].want = false

	for _, one := range cases {
		if got := insideSubtree(parentOf, one.moving, one.from); got != one.want {
			t.Errorf("insideSubtree(moving %s, from %s) = %v, want %v", one.moving, one.from, got, one.want)
		}
	}
}
