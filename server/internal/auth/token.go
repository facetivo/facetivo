package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Session is a token this process signs for itself, and the only thing it ever
// signs. It exists for the deployment that serves its own sign-in form: with no
// issuer to vouch for anybody, something has to.
//
// It carries which account and nothing else — no role, no permissions. Authority
// is read from the database on every request, exactly as it is for a token from
// an external issuer, so a session issued before a demotion cannot outlive it.
type Session struct {
	secret []byte
	ttl    time.Duration
}

func NewSession(secret string, ttl time.Duration) *Session {
	return &Session{secret: []byte(secret), ttl: ttl}
}

func (s *Session) TTL() time.Duration { return s.ttl }

// Issue signs a token for one account. The caller owns the cookie, not this: how
// a browser carries it back is the transport's business.
func (s *Session) Issue(userID string) (string, time.Time, error) {
	now := time.Now().UTC()
	expiresAt := now.Add(s.ttl)
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   userID,
		Issuer:    localIssuer,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(expiresAt),
	}).SignedString(s.secret)
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expiresAt, nil
}

// Parse answers which account a token names. The issuer is checked because the
// external verifier refuses this one outright — a token signed here must never
// pass as a token from the directory, nor the other way round.
func (s *Session) Parse(token string) (string, error) {
	claims := &jwt.RegisteredClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return s.secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(localIssuer))
	if err != nil || !parsed.Valid || claims.Subject == "" {
		// Same rule as the verifier: one answer for the caller, the reason for whoever runs this.
		// "Expired", "signed with another key" and "this is not even a token" are one 401 and three
		// different afternoons.
		if err == nil {
			if claims.Subject == "" {
				err = errors.New("token names no account")
			} else {
				err = errors.New("token did not parse")
			}
		}
		return "", fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	return claims.Subject, nil
}

// localIssuer is the name this process signs under. It is deliberately not a URL:
// it is not an issuer anybody can fetch a key set from, and the external verifier
// refuses it by name.
const localIssuer = "facetivo"
