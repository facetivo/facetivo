package config

import "testing"

// An allowlist is matched against the spelling a token carries, so the one name that is not upper
// case has to survive the environment variable that configured it.
func TestAlgsKeepTheSpellingATokenCarries(t *testing.T) {
	for _, value := range []string{"EdDSA", "eddsa", "EDDSA", " EdDSA "} {
		if got := normalizeAlgs([]string{value}, true); len(got) != 1 || got[0] != "EdDSA" {
			t.Errorf("APP_EXTERNAL_ALGS=%q became %v, want [EdDSA]", value, got)
		}
	}
	if got := normalizeAlgs([]string{"rs256", "ES256", "es256"}, true); len(got) != 2 || got[0] != "RS256" {
		t.Errorf("lowercase spellings became %v, want [RS256 ES256]", got)
	}
}
