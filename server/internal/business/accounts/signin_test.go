package accounts

import "testing"

func TestIntersects(t *testing.T) {
	if !intersects(nil, nil) {
		t.Fatal("an empty allowlist must let everyone through")
	}
	if !intersects([]string{"platform"}, []string{"engineering", "Platform"}) {
		t.Fatal("a group in the allowlist was not matched")
	}
	if intersects([]string{"engineering"}, []string{"platform"}) {
		t.Fatal("a group outside the allowlist was accepted")
	}
}
