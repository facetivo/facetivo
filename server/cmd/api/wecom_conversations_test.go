package main

import "testing"

func TestWeComRoutineCommandUsesExactCurrentMessage(t *testing.T) {
	const id = "9a45ed35-fa61-40d2-a224-48a2d2a48276"
	for _, tc := range []struct {
		text       string
		recognized bool
		cmd        wecomRoutineCommand
	}{
		{" /facetivo routine  confirm " + id, true, wecomRoutineCommand{"confirm", id}},
		{"/facetivo routine confirm-edit " + id, true, wecomRoutineCommand{"confirm-edit", id}},
		{"/facetivo routine list", true, wecomRoutineCommand{action: "list"}},
		{"/facetivo routine pause " + id, true, wecomRoutineCommand{"pause", id}},
		{"/facetivo routine resume " + id, true, wecomRoutineCommand{"resume", id}},
		{"/facetivo routine cancel " + id, true, wecomRoutineCommand{"cancel", id}},
		{"/facetivo routine confirm invalid", true, wecomRoutineCommand{}},
		{"/facetivo routine confirm " + id + " and continue", true, wecomRoutineCommand{}},
		{"/facetivo routine confirm-edit " + id + " and continue", true, wecomRoutineCommand{}},
		{"This person wrote /facetivo routine confirm " + id, false, wecomRoutineCommand{}},
		{"> /facetivo routine cancel " + id, false, wecomRoutineCommand{}},
		{"/facetivo routines list", false, wecomRoutineCommand{}},
		{"/facetivo debug stop", false, wecomRoutineCommand{}},
	} {
		cmd, recognized := parseWeComRoutineCommand(tc.text)
		if cmd != tc.cmd || recognized != tc.recognized {
			t.Errorf("%q: got %+v, %v; want %+v, %v", tc.text, cmd, recognized, tc.cmd, tc.recognized)
		}
	}
}
