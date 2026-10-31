package auth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// serveJWKS answers one document, once.
func serveJWKS(t *testing.T, document any) *httptest.Server {
	t.Helper()
	body, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server
}

// An issuer that signs with Ed25519 publishes an "OKP" key rather than an RSA or EC one. What has to
// hold is not that the document parses but that the key it yields is the one that signed.
func TestJWKSReadsEd25519(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const kid = "cIqDCRvRF8Xmjgn6Yr7BJA"
	server := serveJWKS(t, map[string]any{"keys": []map[string]string{{
		"use": "sig",
		"kty": "OKP",
		"kid": kid,
		"crv": "Ed25519",
		"alg": "EdDSA",
		"x":   base64.RawURLEncoding.EncodeToString(public),
	}}})

	set := newJWKS(server.URL, time.Second)
	if err := set.refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	key, ok := set.lookup(kid)
	if !ok {
		t.Fatal("the published key was not read")
	}
	if _, ok := key.(ed25519.PublicKey); !ok {
		t.Fatalf("key = %T, want ed25519.PublicKey", key)
	}

	signed, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{"sub": "someone"}).
		SignedString(private)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := jwt.Parse(signed, func(*jwt.Token) (any, error) { return key, nil },
		jwt.WithValidMethods([]string{"EdDSA"}))
	if err != nil || !parsed.Valid {
		t.Fatalf("a token signed with the key we read did not verify: %v", err)
	}
}

// A key of a curve that cannot sign is not a verification key, and a document holding only that is a
// document with nothing to verify with.
func TestJWKSRefusesKeysThatCannotSign(t *testing.T) {
	server := serveJWKS(t, map[string]any{"keys": []map[string]string{{
		"kty": "OKP",
		"kid": "x25519",
		"crv": "X25519",
		"x":   base64.RawURLEncoding.EncodeToString(make([]byte, 32)),
	}}})

	set := newJWKS(server.URL, time.Second)
	if err := set.refresh(context.Background()); err == nil {
		t.Fatal("a key set with no verification key was accepted")
	}
}

// A `kid` nobody published is the refusal with no other trace: the set was read, the token named a key
// that is not in it, and the caller is told nothing. Whoever runs this has to be told something.
func TestJWKSLogsAKeyThatIsNotInTheSet(t *testing.T) {
	// Two keys, because one published key answers any `kid`: an issuer with a single key often leaves
	// the id out, and this process follows that rather than arguing with it.
	publish := func(kid string) map[string]string {
		public, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{
			"kty": "OKP", "kid": kid, "crv": "Ed25519", "alg": "EdDSA",
			"x": base64.RawURLEncoding.EncodeToString(public),
		}
	}
	server := serveJWKS(t, map[string]any{"keys": []map[string]string{
		publish("first"), publish("second"),
	}})
	var lines bytes.Buffer
	defer captureLogs(t, &lines)()

	set := newJWKS(server.URL, time.Second)
	if _, err := set.key(context.Background(), "nobody-published-this", "EdDSA"); err == nil {
		t.Fatal("an unknown kid was resolved to a key")
	}
	logged := lines.String()
	for _, want := range []string{"no such key", "nobody-published-this", "keys=2"} {
		if !strings.Contains(logged, want) {
			t.Errorf("the refusal is missing %q:\n%s", want, logged)
		}
	}
}

// captureLogs points the default logger at a buffer for one test and puts it back afterwards.
func captureLogs(t *testing.T, buffer *bytes.Buffer) func() {
	t.Helper()
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buffer, nil)))
	return func() { slog.SetDefault(previous) }
}

// The set is kept fresh by a background read, so a request never waits for one — and a read that
// fails leaves the keys that already verified in place.
func TestJWKSKeepsItselfFresh(t *testing.T) {
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	document, err := json.Marshal(map[string]any{"keys": []map[string]string{{
		"kty": "OKP", "kid": "k1", "crv": "Ed25519", "alg": "EdDSA",
		"x": base64.RawURLEncoding.EncodeToString(public),
	}}})
	if err != nil {
		t.Fatal(err)
	}

	var hits atomic.Int32
	var broken atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if broken.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(document)
	}))
	t.Cleanup(server.Close)

	set := newJWKS(server.URL, time.Second)
	set.interval = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go set.watch(ctx)

	// Three reads that no request asked for.
	deadline := time.Now().Add(2 * time.Second)
	for hits.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := hits.Load(); got < 3 {
		t.Fatalf("the background read ran %d times, want at least 3", got)
	}
	if _, ok := set.current("k1"); !ok {
		t.Fatal("the key the background read fetched is not usable")
	}

	// An issuer having a bad minute is not evidence that a token is forged: the keys stay.
	broken.Store(true)
	time.Sleep(40 * time.Millisecond)
	if _, ok := set.current("k1"); !ok {
		t.Fatal("a failed background read dropped the keys that already verified")
	}

	cancel()
	time.Sleep(20 * time.Millisecond)
	stopped := hits.Load()
	time.Sleep(60 * time.Millisecond)
	if hits.Load() != stopped {
		t.Fatalf("the background read kept running after its context ended (%d → %d)",
			stopped, hits.Load())
	}
}
