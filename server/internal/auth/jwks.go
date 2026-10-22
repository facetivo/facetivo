package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"
)

const (
	// A published key outlives most rotations, so the cache is generous; the miss
	// floor is what keeps a forged `kid` from turning every request into an
	// outbound fetch against the issuer.
	jwksTTL       = 15 * time.Minute
	jwksMissFloor = 30 * time.Second
	jwksMaxBytes  = 1 << 20
)

// jwks is the key set an issuer publishes at a URL, held in memory and refreshed
// when it is old or when a token names a key this process has not seen.
type jwks struct {
	url    string
	client *http.Client

	mu      sync.Mutex
	keys    map[string]any
	fetched time.Time
}

func newJWKS(url string, timeout time.Duration) *jwks {
	return &jwks{url: url, client: &http.Client{Timeout: timeout}}
}

func (j *jwks) key(ctx context.Context, kid, alg string) (any, error) {
	j.mu.Lock()
	defer j.mu.Unlock()

	if key, ok := j.lookup(kid); ok && time.Since(j.fetched) < jwksTTL {
		return key, nil
	}
	if time.Since(j.fetched) >= jwksMissFloor {
		if err := j.refresh(ctx); err != nil {
			// A key that verified a moment ago still verifies: the issuer being
			// unreachable is not evidence that the token is forged.
			if key, ok := j.lookup(kid); ok {
				return key, nil
			}
			return nil, fmt.Errorf("jwks: %w", err)
		}
	}
	if key, ok := j.lookup(kid); ok {
		return key, nil
	}
	return nil, ErrInvalidToken
}

// lookup falls back to the only key when the token names none. An issuer with a
// single key often omits `kid`, and refusing that would be a configuration
// argument rather than a security one.
func (j *jwks) lookup(kid string) (any, bool) {
	if kid == "" {
		if len(j.keys) == 1 {
			for _, key := range j.keys {
				return key, true
			}
		}
		return nil, false
	}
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

func (j *jwks) refresh(ctx context.Context) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, j.url, nil)
	if err != nil {
		return err
	}
	response, err := j.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", j.url, response.Status)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, jwksMaxBytes))
	if err != nil {
		return err
	}
	var document struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		return fmt.Errorf("decode %s: %w", j.url, err)
	}

	keys := make(map[string]any, len(document.Keys))
	for _, raw := range document.Keys {
		kid, key, ok := parseJWK(raw)
		if !ok {
			continue
		}
		keys[kid] = key
	}
	if len(keys) == 0 {
		return fmt.Errorf("%s published no usable key", j.url)
	}

	j.keys = keys
	j.fetched = time.Now()
	return nil
}

type rawJWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	// RSA
	N string `json:"n"`
	E string `json:"e"`
	// EC
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func parseJWK(raw json.RawMessage) (string, any, bool) {
	var key rawJWK
	if err := json.Unmarshal(raw, &key); err != nil {
		return "", nil, false
	}

	switch key.Kty {
	case "RSA":
		modulus, err := base64.RawURLEncoding.DecodeString(key.N)
		if err != nil || len(modulus) == 0 {
			return "", nil, false
		}
		exponent, err := base64.RawURLEncoding.DecodeString(key.E)
		if err != nil || len(exponent) == 0 || len(exponent) > 4 {
			return "", nil, false
		}
		value := 0
		for _, b := range exponent {
			value = value<<8 | int(b)
		}
		if value == 0 {
			return "", nil, false
		}
		return key.Kid, &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: value}, true

	case "EC":
		curve := curveByName(key.Crv)
		if curve == nil {
			return "", nil, false
		}
		x, err := base64.RawURLEncoding.DecodeString(key.X)
		if err != nil {
			return "", nil, false
		}
		y, err := base64.RawURLEncoding.DecodeString(key.Y)
		if err != nil {
			return "", nil, false
		}
		public := &ecdsa.PublicKey{Curve: curve, X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
		if !curve.IsOnCurve(public.X, public.Y) {
			return "", nil, false
		}
		return key.Kid, public, true
	}
	return "", nil, false
}

func curveByName(name string) elliptic.Curve {
	switch name {
	case "P-256":
		return elliptic.P256()
	case "P-384":
		return elliptic.P384()
	case "P-521":
		return elliptic.P521()
	}
	return nil
}
