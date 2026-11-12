package config

import (
	"strings"
	"testing"
)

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

// A bucket may be reached with a key pair, or with whatever the process already has: a role, the
// environment, a shared file. Half a pair is the one shape refused, because it is a typo — and a
// threshold with no bucket is another, because it is a size with nowhere to send what exceeds it.
func TestTheBucketConfigurationIsAPairOfKeysAndARealThreshold(t *testing.T) {
	base := Config{
		Roles:           []string{RoleAdmin},
		AuthMode:        AuthModeStandalone,
		JWTSecret:       "0123456789abcdef0123456789abcdef",
		ObjectsS3Bucket: "facetivo-objects",
	}
	for _, one := range []struct {
		name      string
		endpoint  string
		access    string
		secret    string
		threshold int
		bucket    string
		want      string
	}{
		{"a gateway with a key pair", "http://127.0.0.1:7070", "local", "secret", 0, "facetivo-objects", ""},
		{"a gateway with no key pair, from the chain", "http://127.0.0.1:7070", "", "", 0, "facetivo-objects", ""},
		{"aws with no endpoint and no key pair", "", "", "", 0, "facetivo-objects", ""},
		{"a threshold of its own", "", "", "", 4096, "facetivo-objects", ""},
		{"a key with no secret", "", "local", "", 0, "facetivo-objects", "set together"},
		{"a secret with no key", "", "", "secret", 0, "facetivo-objects", "set together"},
		{"a threshold and no bucket", "", "", "", 4096, "", "nowhere to put"},
		{"a negative threshold", "", "", "", -1, "facetivo-objects", "negative"},
	} {
		config := base
		config.ObjectsS3Endpoint = one.endpoint
		config.ObjectsS3AccessKey = one.access
		config.ObjectsS3SecretKey = one.secret
		config.ObjectsS3Threshold = one.threshold
		config.ObjectsS3Bucket = one.bucket
		err := config.Validate()
		switch {
		case one.want == "" && err != nil:
			t.Errorf("%s: %v", one.name, err)
		case one.want != "" && (err == nil || !strings.Contains(err.Error(), one.want)):
			t.Errorf("%s: got %v, want a complaint about %q", one.name, err, one.want)
		}
	}
}
