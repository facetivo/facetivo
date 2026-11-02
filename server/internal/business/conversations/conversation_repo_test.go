package conversations

import "testing"

// The residency blob has been written in two shapes: a turn per tool, and the pair of turns it
// stores now. A row from before the change is a tool disclosed and last touched on the same turn,
// which is what the single number meant — so a run in progress survives the upgrade rather than
// failing to read its own state.
func TestDecodeDisclosuresReadsBothShapes(t *testing.T) {
	seen, err := decodeDisclosures([]byte(`{
		"memory_put": 3,
		"note_put": {"first": 2, "last": 7}
	}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := seen["memory_put"]; got.First != 3 || got.Last != 3 {
		t.Fatalf("single turn decoded as %+v, want both turns on 3", got)
	}
	if got := seen["note_put"]; got.First != 2 || got.Last != 7 {
		t.Fatalf("pair decoded as %+v, want first 2 last 7", got)
	}
}

func TestDecodeDisclosuresRefusesWhatItCannotRead(t *testing.T) {
	if _, err := decodeDisclosures([]byte(`{"memory_put": "yesterday"}`)); err == nil {
		t.Fatal("a value that is neither a turn nor a pair was accepted")
	}
}

func TestDecodeDisclosuresEmptyIsEmpty(t *testing.T) {
	for _, raw := range [][]byte{nil, {}} {
		seen, err := decodeDisclosures(raw)
		if err != nil || len(seen) != 0 {
			t.Fatalf("empty blob decoded as %v, %v", seen, err)
		}
	}
}
