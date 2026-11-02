package tooling

import (
	"strings"
	"testing"
)

// What a tool says about its own call, read out of the arguments the model actually sent.
func TestDescribeReadsTheArgumentsWorthAGlance(t *testing.T) {
	looks := Appearance{Icon: "database", Summary: []string{"statement", "datasource"}}
	got := looks.Describe(`{"statement":"select 1","datasource":"prod"}`)

	if len(got) != 2 || got[0] != "select 1" || got[1] != "prod" {
		t.Fatalf("summary = %q, want the two named arguments in order", got)
	}
}

// A path that is not there says nothing: a row with a gap in it draws the eye to what is missing
// rather than to what happened.
func TestAPathThatIsNotThereSaysNothing(t *testing.T) {
	looks := Appearance{Summary: []string{"statement", "datasource"}}

	got := looks.Describe(`{"statement":"select 1"}`)

	if len(got) != 1 || got[0] != "select 1" {
		t.Fatalf("summary = %q, want only the argument that was sent", got)
	}
}

// The paths go into the arguments, because a tool's subject is often nested: which option of a
// question, which field of a filter.
func TestPathsGoIntoTheArguments(t *testing.T) {
	cases := []struct {
		name    string
		summary string
		args    string
		want    string
	}{
		{"one level down", "filter.label", `{"filter":{"label":"last week"}}`, "last week"},
		{"into a list", "options.0.label", `{"options":[{"label":"yes"},{"label":"no"}]}`, "yes"},
		{"a number", "limit", `{"limit":10}`, "10"},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			got := Appearance{Summary: []string{one.summary}}.Describe(one.args)
			if len(got) != 1 || got[0] != one.want {
				t.Fatalf("summary = %q, want %q", got, one.want)
			}
		})
	}
}

// One line: a chip with a newline in it is a chip of adjustable height, which is the one thing a
// row beside a tool's name cannot afford. A whole sentence is cut rather than laid out.
func TestASummaryIsOneLineAndCut(t *testing.T) {
	looks := Appearance{Summary: []string{"content"}}
	got := looks.Describe(`{"content":"first line\nsecond   line"}`)
	if len(got) != 1 || got[0] != "first line second line" {
		t.Fatalf("summary = %q, want the whitespace collapsed", got)
	}

	long := strings.Repeat("\u5b57", summaryLimit+20)
	cut := looks.Describe(`{"content":"` + long + `"}`)
	if len([]rune(cut[0])) != summaryLimit+1 { // the mark is the one rune past the limit
		t.Fatalf("cut = %d runes, want %d and a mark", len([]rune(cut[0])), summaryLimit+1)
	}
}

// An object or a list is not a line beside a name.
func TestAnObjectIsNotASummary(t *testing.T) {
	looks := Appearance{Summary: []string{"filter", "nothing"}}
	got := looks.Describe(`{"filter":{"label":"x"},"nothing":null}`)
	if len(got) != 0 {
		t.Fatalf("summary = %q, want nothing to show", got)
	}
}

// Arguments the model got wrong are the tool's problem to report, not the page's to render.
func TestArgumentsThatAreNotJSONSayNothing(t *testing.T) {
	looks := Appearance{Summary: []string{"statement"}}
	if got := looks.Describe(`not json`); len(got) != 0 {
		t.Fatalf("summary = %q, want nothing", got)
	}
}
