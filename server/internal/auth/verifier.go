package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrIdentityMissing = errors.New("token carries no identity")
	// ErrInvalidToken is deliberately the same value for every refusal — bad
	// signature, wrong issuer, expired — so a caller cannot learn which one it
	// was, and a caller that is not signed in cannot learn whether an account
	// exists.
	ErrInvalidToken = errors.New("token is not acceptable")
)

// Identity is who an issuer says the caller is. It carries no authority: the
// role, the status and the memberships are read from this database, never from
// the claim. Anything else would let an upstream directory grant itself the
// owner account by writing a string into a token.
type Identity struct {
	Issuer  string
	Subject string
	Email   string
	Name    string
	Groups  []string
}

// Verifier answers who a token belongs to. There is exactly one implementation,
// because there is exactly one issuer whose tokens this process accepts.
type Verifier interface {
	Verify(ctx context.Context, token string) (*Identity, error)
}

// VerifierConfig describes the issuer whose tokens this process accepts. Exactly
// one of JWKSURL and Secret is used: a public key to verify with, or a shared
// secret when the issuer cannot publish one.
type VerifierConfig struct {
	Issuer   string
	Audience string

	JWKSURL string
	Secret  string
	// Algs is the allowlist. A key set never admits an HMAC algorithm: that is
	// the one confusion attack a signature check does not survive on its own.
	Algs []string

	SubjectClaim string
	EmailClaim   string
	NameClaim    string
	GroupsClaim  string

	Timeout time.Duration
}

// TokenVerifier verifies a token minted by the issuer this deployment trusts. It
// answers identity only; authorization stays local.
type TokenVerifier struct {
	cfg  VerifierConfig
	keys keySource
}

func NewVerifier(cfg VerifierConfig) (*TokenVerifier, error) {
	if strings.TrimSpace(cfg.Issuer) == "" {
		return nil, fmt.Errorf("auth: issuer is required")
	}
	if cfg.Issuer == "facetivo" {
		return nil, fmt.Errorf("auth: issuer must not be %q", "facetivo")
	}
	if cfg.SubjectClaim == "" {
		cfg.SubjectClaim = "sub"
	}
	if cfg.EmailClaim == "" {
		cfg.EmailClaim = "email"
	}
	if cfg.NameClaim == "" {
		cfg.NameClaim = "name"
	}
	if cfg.GroupsClaim == "" {
		cfg.GroupsClaim = "groups"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}

	var keys keySource
	switch {
	case cfg.JWKSURL != "" && cfg.Secret != "":
		return nil, fmt.Errorf("auth: set APP_EXTERNAL_JWKS_URL or APP_EXTERNAL_HMAC_SECRET, not both")
	case cfg.JWKSURL != "":
		for _, alg := range cfg.Algs {
			if strings.HasPrefix(alg, "HS") {
				return nil, fmt.Errorf("auth: %s is not a key-set algorithm", alg)
			}
		}
		set := newJWKS(cfg.JWKSURL, cfg.Timeout)
		// Read once here rather than on the first sign-in. A key set that cannot be reached is a
		// deployment mistake, and this way the boot log says which URL and what the issuer answered,
		// instead of the first person to sign in discovering it for an operator who is not watching.
		ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
		defer cancel()
		if err := set.refresh(ctx); err != nil {
			return nil, fmt.Errorf("auth: the key set could not be read: %w", err)
		}
		keys = set
	case cfg.Secret != "":
		for _, alg := range cfg.Algs {
			if !strings.HasPrefix(alg, "HS") {
				return nil, fmt.Errorf("auth: %s needs a key set, not a shared secret", alg)
			}
		}
		keys = &hmacKey{secret: []byte(cfg.Secret), algs: cfg.Algs}
	default:
		return nil, fmt.Errorf("auth: set APP_EXTERNAL_JWKS_URL or APP_EXTERNAL_HMAC_SECRET")
	}

	return &TokenVerifier{cfg: cfg, keys: keys}, nil
}

// Watch keeps the published key set fresh in the background until ctx ends, so a request does not
// pay for the read. A deployment verifying with a shared secret has no key set and nothing to watch.
func (v *TokenVerifier) Watch(ctx context.Context) {
	if set, ok := v.keys.(*jwks); ok {
		go set.watch(ctx)
	}
}

func (v *TokenVerifier) Verify(ctx context.Context, token string) (*Identity, error) {
	claims := jwt.MapClaims{}
	options := []jwt.ParserOption{
		jwt.WithValidMethods(append([]string{}, v.cfg.Algs...)),
		jwt.WithIssuer(v.cfg.Issuer),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(30 * time.Second),
	}
	if v.cfg.Audience != "" {
		options = append(options, jwt.WithAudience(v.cfg.Audience))
	}

	parsed, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return v.keys.key(ctx, kid, t.Method.Alg())
	}, options...)
	if err != nil || !parsed.Valid {
		// The caller is told one thing and whoever runs this is told the reason: expired, signed by
		// an algorithm the allowlist does not admit, a key set that could not be read, a forged
		// signature. Keeping the detail out of the response is not a reason to lose it.
		if err == nil {
			err = errors.New("token did not parse")
		}
		return nil, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}

	subject := claimString(claims, v.cfg.SubjectClaim)
	if subject == "" {
		return nil, ErrIdentityMissing
	}
	return &Identity{
		Issuer:  v.cfg.Issuer,
		Subject: subject,
		Email:   claimString(claims, v.cfg.EmailClaim),
		Name:    claimString(claims, v.cfg.NameClaim),
		Groups:  claimGroups(claims, v.cfg.GroupsClaim),
	}, nil
}

// keySource resolves the verification key for one token. A key set is fetched
// and cached; a shared secret is already here.
type keySource interface {
	key(ctx context.Context, kid, alg string) (any, error)
}

type hmacKey struct {
	secret []byte
	algs   []string
}

func (h *hmacKey) key(_ context.Context, _ string, alg string) (any, error) {
	if !slices.Contains(h.algs, alg) {
		return nil, ErrInvalidToken
	}
	return h.secret, nil
}

func claimString(claims jwt.MapClaims, key string) string {
	if key == "" {
		return ""
	}
	value, ok := claims[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

// claimGroups accepts the three shapes issuers actually use: a list, an array of
// one string, or a single space/comma separated string.
func claimGroups(claims jwt.MapClaims, key string) []string {
	if key == "" {
		return nil
	}
	switch value := claims[key].(type) {
	case []string:
		return value
	case []any:
		groups := make([]string, 0, len(value))
		for _, entry := range value {
			if text, ok := entry.(string); ok && text != "" {
				groups = append(groups, text)
			}
		}
		return groups
	case string:
		return strings.FieldsFunc(value, func(r rune) bool { return r == ' ' || r == ',' })
	}
	return nil
}
