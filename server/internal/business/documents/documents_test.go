package documents

import (
	"errors"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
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
		{"\u5468\u62a5 2026 \u7b2c 4 \u5468", "\u5468\u62a5-2026-\u7b2c-4-\u5468"},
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
		{"a", "a", true},  // onto itself
		{"a", "b", true},  // onto a child
		{"a", "c", true},  // onto a grandchild
		{"b", "c", true},  // a branch onto its own leaf
		{"a", "d", false}, // another root is fine
		{"c", "a", false}, // a leaf may go anywhere outside itself
		{"d", "a", true},  // except inside somebody else's tree? no: a is not d's descendant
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

// A page is read in one of two formats, and a third is refused by field rather than stored: a page
// in a format nothing renders is a page nobody can open, saved.
func TestDocumentFormat(t *testing.T) {
	text := func(value string) *string { return &value }

	cases := []struct {
		name    string
		in      *string
		want    domain.DocumentFormat
		refused bool
	}{
		{"nothing said leaves it alone", nil, "", false},
		{"markdown", text("markdown"), domain.DocumentMarkdown, false},
		{"html", text("html"), domain.DocumentHTML, false},
		{"a format nothing renders", text("htm"), "", true},
		{"nothing at all", text(""), "", true},
		// Case matters because the column's CHECK says so: accepting "HTML" here would store a row
		// the database refuses, and the save would fail with a 500 instead of a field.
		{"the wrong case", text("HTML"), "", true},
	}

	for _, one := range cases {
		got, err := documentFormat(one.in)
		if one.refused {
			var apiErr *httpx.Error
			if !errors.As(err, &apiErr) || apiErr.Fields["format"] == "" {
				t.Errorf("%s: want a validation error naming the format, got %v", one.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: unexpected error %v", one.name, err)
			continue
		}
		if one.want == "" {
			if got != nil {
				t.Errorf("%s: got %q, want the format left alone", one.name, *got)
			}
			continue
		}
		if got == nil || *got != one.want {
			t.Errorf("%s: got %v, want %q", one.name, got, one.want)
		}
	}
}

// Who may read a page is one of two answers, and a third is refused by field rather than read as
// private: somebody typing "pubic" meant to open a page, and silence would leave them with a page
// that is still their own.
func TestDocumentVisibility(t *testing.T) {
	text := func(value string) *string { return &value }

	cases := []struct {
		name    string
		in      *string
		want    domain.DocumentVisibility
		refused bool
	}{
		{"nothing said leaves it alone", nil, "", false},
		{"private", text("private"), domain.DocumentPrivate, false},
		{"public", text("public"), domain.DocumentPublic, false},
		{"a word nothing means", text("pubic"), "", true},
		{"a number", text("1"), "", true},
		{"nothing at all", text(""), "", true},
		// The column's CHECK is the same two words in the same case, so accepting "Public" here
		// would fail the write rather than the field.
		{"the wrong case", text("Public"), "", true},
	}

	for _, one := range cases {
		got, err := documentVisibility(one.in)
		if one.refused {
			var apiErr *httpx.Error
			if !errors.As(err, &apiErr) || apiErr.Fields["visibility"] == "" {
				t.Errorf("%s: want a validation error naming the visibility, got %v", one.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: unexpected error %v", one.name, err)
			continue
		}
		if one.want == "" {
			if got != nil {
				t.Errorf("%s: got %q, want the visibility left alone", one.name, *got)
			}
			continue
		}
		if got == nil || *got != one.want {
			t.Errorf("%s: got %v, want %q", one.name, got, one.want)
		}
	}
}
