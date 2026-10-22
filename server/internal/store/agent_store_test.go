package store

import "testing"

// Nil is "every tool" and an empty list is "no tools". If the column collapsed the two, a page
// could not tell an agent that never narrowed anything from one that turned everything off.
func TestToolListKeepsAllAndNoneApart(t *testing.T) {
	if got := decodeToolList(toolList(nil)); got != nil {
		t.Fatalf("nil allowlist came back as %#v, want nil", got)
	}
	if got := decodeToolList(toolList([]string{})); got == nil {
		t.Fatal("an empty allowlist came back as nil, which means every tool")
	}
	if got := decodeToolList(toolList([]string{"memory_put"})); len(got) != 1 ||
		got[0] != "memory_put" {
		t.Fatalf("a one-tool allowlist decoded as %#v", got)
	}
}
