package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func sign(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims, kid string) string {
	t.Helper()
	token := jwt.NewWithClaims(method, claims)
	if kid != "" {
		token.Header["kid"] = kid
	}
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func claims(issuer string, extra jwt.MapClaims) jwt.MapClaims {
	now := time.Now()
	base := jwt.MapClaims{
		"iss": issuer,
		"sub": "user-42",
		"iat": now.Unix(),
		"exp": now.Add(time.Hour).Unix(),
	}
	for key, value := range extra {
		base[key] = value
	}
	return base
}

func TestVerifierSharedSecret(t *testing.T) {
	verifier, err := NewVerifier(VerifierConfig{
		Issuer:   "https://sso.example.com",
		Audience: "facetivo",
		Secret:   "s3cret",
		Algs:     []string{"HS256"},
	})
	if err != nil {
		t.Fatalf("build verifier: %v", err)
	}

	token := sign(t, jwt.SigningMethodHS256, []byte("s3cret"),
		claims("https://sso.example.com", jwt.MapClaims{
			"aud": "facetivo", "email": "ada@example.com", "name": "Ada",
			"groups": []any{"platform", "eng"},
		}), "")

	identity, err := verifier.Verify(context.Background(), token)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if identity.Subject != "user-42" || identity.Email != "ada@example.com" ||
		identity.Issuer != "https://sso.example.com" {
		t.Fatalf("unexpected identity: %+v", identity)
	}
	if len(identity.Groups) != 2 || identity.Groups[1] != "eng" {
		t.Fatalf("groups not read from the claim: %+v", identity.Groups)
	}
}

func TestVerifierRejectsForeignIssuerAndAudience(t *testing.T) {
	verifier, err := NewVerifier(VerifierConfig{
		Issuer: "https://sso.example.com", Audience: "facetivo",
		Secret: "s3cret", Algs: []string{"HS256"},
	})
	if err != nil {
		t.Fatalf("build verifier: %v", err)
	}

	foreign := sign(t, jwt.SigningMethodHS256, []byte("s3cret"),
		claims("https://elsewhere.example.com", jwt.MapClaims{"aud": "facetivo"}), "")
	if _, err := verifier.Verify(context.Background(), foreign); err == nil {
		t.Fatal("a token from another issuer was accepted")
	}

	wrongAudience := sign(t, jwt.SigningMethodHS256, []byte("s3cret"),
		claims("https://sso.example.com", jwt.MapClaims{"aud": "another-app"}), "")
	if _, err := verifier.Verify(context.Background(), wrongAudience); err == nil {
		t.Fatal("a token for another audience was accepted")
	}
}

func TestVerifierRequiresSubject(t *testing.T) {
	verifier, err := NewVerifier(VerifierConfig{
		Issuer: "https://sso.example.com",
		Secret: "s3cret", Algs: []string{"HS256"},
	})
	if err != nil {
		t.Fatalf("build verifier: %v", err)
	}
	token := sign(t, jwt.SigningMethodHS256, []byte("s3cret"),
		jwt.MapClaims{
			"iss": "https://sso.example.com",
			"exp": time.Now().Add(time.Hour).Unix(),
		}, "")
	if _, err := verifier.Verify(context.Background(), token); err == nil {
		t.Fatal("a token with no subject was accepted")
	}
}

func TestVerifierKeySet(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	encoder := base64.RawURLEncoding
	document, _ := json.Marshal(map[string]any{
		"keys": []map[string]string{{
			"kty": "RSA",
			"kid": "k1",
			"alg": "RS256",
			"n":   encoder.EncodeToString(key.N.Bytes()),
			"e":   encoder.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}},
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(document)
	}))
	defer server.Close()

	verifier, err := NewVerifier(VerifierConfig{
		Issuer: "https://sso.example.com", JWKSURL: server.URL, Algs: []string{"RS256"},
	})
	if err != nil {
		t.Fatalf("build verifier: %v", err)
	}

	good := sign(t, jwt.SigningMethodRS256, key,
		claims("https://sso.example.com", jwt.MapClaims{"aud": "facetivo"}), "k1")
	if _, err := verifier.Verify(context.Background(), good); err != nil {
		t.Fatalf("verify with published key: %v", err)
	}

	// The classic confusion: sign an HMAC token with the public key material a
	// verifier would otherwise load. The algorithm allowlist is what stops it.
	confused := sign(t, jwt.SigningMethodHS256, key.PublicKey.N.Bytes(),
		claims("https://sso.example.com", jwt.MapClaims{"aud": "facetivo"}), "k1")
	if _, err := verifier.Verify(context.Background(), confused); err == nil {
		t.Fatal("an HMAC token was accepted by a key-set verifier")
	}
}

// A key set that cannot be read at boot is a deployment mistake, and the process has nothing to verify
// with: saying so here is cheaper than every sign-in failing later with no explanation.
func TestNewVerifierReadsTheKeySetAtBoot(t *testing.T) {
	server := serveJWKS(t, map[string]any{"keys": []map[string]string{{
		"kty": "OKP", "kid": "one", "crv": "Ed25519", "alg": "EdDSA",
		"x": base64.RawURLEncoding.EncodeToString(make([]byte, 32)),
	}}})
	server.Close()

	if _, err := NewVerifier(VerifierConfig{
		Issuer: "https://sso.example.com", JWKSURL: server.URL, Algs: []string{"EdDSA"},
	}); err == nil {
		t.Fatal("an unreachable key set was accepted at boot")
	}
}

func TestNewVerifierRefusesMixedKeySources(t *testing.T) {
	if _, err := NewVerifier(VerifierConfig{
		Issuer: "https://sso.example.com", JWKSURL: "https://sso.example.com/keys", Secret: "s3cret",
	}); err == nil {
		t.Fatal("both a key set and a shared secret were accepted")
	}
	if _, err := NewVerifier(VerifierConfig{
		Issuer: "https://sso.example.com", JWKSURL: "https://sso.example.com/keys",
		Algs: []string{"HS256"},
	}); err == nil {
		t.Fatal("an HMAC algorithm was accepted for a key set")
	}
	if _, err := NewVerifier(VerifierConfig{
		Issuer: "facetivo", Secret: "s3cret",
	}); err == nil {
		t.Fatal("this process's own issuer name was accepted as the trusted one")
	}
}
