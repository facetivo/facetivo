package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwk"
)

const (
	// A published key outlives most rotations, so the cache is generous; the miss
	// floor is what keeps a forged `kid` from turning every request into an
	// outbound fetch against the issuer.
	jwksTTL       = 15 * time.Minute
	jwksMissFloor = 30 * time.Second
	jwksMaxBytes  = 1 << 20
	// The background tick is deliberately shorter than the TTL: the set is replaced before it is old,
	// so a request never waits for a read. What the request path still does — a miss, or a process
	// that has only just started — is a fallback rather than the only way the set is ever read.
	jwksTick = 10 * time.Minute
)

// jwks is the key set an issuer publishes at a URL, held in memory and kept fresh by a background
// read; a request that names a key this process has not seen reads it again on the spot.
//
// The parsing is jwx's rather than this file's: which `kty` and which curve a key names is a question
// with a long answer that keeps growing — RSA, EC over three curves, OKP, and whatever comes next —
// and a switch written here would be one algorithm behind the day it shipped.
type jwks struct {
	url    string
	client *http.Client
	// log is what makes a refusal answerable later: which key set was read, when, and what the issuer
	// said when it was not. The request's own line carries the request id; this one carries the fetch.
	log *slog.Logger
	// interval is how often the background read happens. A field so a test can make it milliseconds.
	interval time.Duration

	// What a token is verified against. Swapped whole, read under the read lock.
	mu      sync.RWMutex
	keys    map[string]any
	fetched time.Time

	// fetch is held for the length of one read, so a tick and a request do not both fetch.
	fetch sync.Mutex
}

func newJWKS(url string, timeout time.Duration) *jwks {
	return &jwks{
		url: url, client: &http.Client{Timeout: timeout}, log: slog.Default(), interval: jwksTick,
	}
}

// watch keeps the set fresh until ctx ends. A failed read is logged and the previous keys stay: an
// issuer having a bad minute is not evidence that a token is forged.
func (j *jwks) watch(ctx context.Context) {
	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = j.refresh(ctx)
		}
	}
}

func (j *jwks) key(ctx context.Context, kid, alg string) (any, error) {
	if key, ok := j.current(kid); ok && j.fresh(jwksTTL) {
		return key, nil
	}
	// Either the set does not hold this key or what it holds is old enough to doubt. Read it again,
	// unless it was read a moment ago — that floor is what keeps a forged `kid` from turning every
	// request into an outbound fetch.
	if !j.fresh(jwksMissFloor) {
		if err := j.refresh(ctx); err != nil {
			// A key that verified a moment ago still verifies: the issuer being unreachable is not
			// evidence that the token is forged.
			if key, ok := j.current(kid); ok {
				return key, nil
			}
			return nil, fmt.Errorf("jwks: %w", err)
		}
	}
	if key, ok := j.current(kid); ok {
		return key, nil
	}
	// The set was read and the token names a key that is not in it — a rotation this process has
	// already followed, or a `kid` nobody published.
	j.log.Warn("key set has no such key", "url", j.url, "kid", kid, "alg", alg, "keys", j.count())
	return nil, ErrInvalidToken
}

func (j *jwks) current(kid string) (any, bool) {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.lookup(kid)
}

func (j *jwks) count() int {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return len(j.keys)
}

func (j *jwks) fresh(within time.Duration) bool {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return time.Since(j.fetched) < within
}

// lookup falls back to the only key when the token names none. An issuer with a
// single key often omits `kid`, and refusing that would be a configuration
// argument rather than a security one.
func (j *jwks) lookup(kid string) (any, bool) {
	if key, ok := j.keys[kid]; ok {
		return key, true
	}
	if len(j.keys) == 1 {
		for _, key := range j.keys {
			return key, true
		}
	}
	return nil, false
}

// refresh reads the set and swaps it in. One read at a time: a tick and a request arriving together
// ask the issuer once, and everything else keeps verifying against what is already here.
func (j *jwks) refresh(ctx context.Context) error {
	j.fetch.Lock()
	defer j.fetch.Unlock()

	started := time.Now()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, j.url, nil)
	if err != nil {
		return err
	}
	response, err := j.client.Do(request)
	if err != nil {
		j.log.Warn("key set could not be read", "url", j.url, "error", err)
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		j.log.Warn("key set answered with a status", "url", j.url, "status", response.Status)
		return fmt.Errorf("%s answered %s", j.url, response.Status)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, jwksMaxBytes))
	if err != nil {
		return err
	}
	set, err := jwk.Parse(body)
	if err != nil {
		j.log.Warn("key set did not parse", "url", j.url, "error", err)
		return fmt.Errorf("decode %s: %w", j.url, err)
	}
	// What an issuer publishes is public, and a document that carries private material by mistake
	// must not be what this process verifies with.
	public, err := jwk.PublicSetOf(set)
	if err != nil {
		return fmt.Errorf("%s carries no public key: %w", j.url, err)
	}

	keys := make(map[string]any, public.Len())
	for index := 0; index < public.Len(); index++ {
		key, ok := public.Key(index)
		if !ok {
			continue
		}
		raw, err := verificationKey(key)
		if err != nil {
			j.log.Warn("published key is not one this process verifies with",
				"url", j.url, "kty", key.KeyType(), "error", err)
			continue
		}
		// A key with no id is stored under the empty one: an issuer publishing a single key often
		// leaves `kid` out, and `lookup` answers that from the only key it has.
		kid, _ := key.KeyID()
		keys[kid] = raw
	}
	if len(keys) == 0 {
		j.log.Warn("key set published no usable key", "url", j.url)
		return fmt.Errorf("%s published no usable key", j.url)
	}

	j.mu.Lock()
	j.keys = keys
	j.fetched = time.Now()
	j.mu.Unlock()
	j.log.Info("key set read", "url", j.url, "keys", len(keys),
		"duration_ms", time.Since(started).Milliseconds())
	return nil
}

// verificationKey is one published key as golang-jwt wants it: a pointer to one of the three public
// key types this platform verifies with. A key of another type is dropped rather than adapted,
// because there is nothing in this process to adapt it to.
func verificationKey(key jwk.Key) (any, error) {
	var exported any
	if err := jwk.Export(key, &exported); err != nil {
		return nil, err
	}
	switch typed := exported.(type) {
	case *rsa.PublicKey, *ecdsa.PublicKey, ed25519.PublicKey:
		return typed, nil
	}
	return nil, fmt.Errorf("%s is not a verification key", key.KeyType())
}
