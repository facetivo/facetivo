package config

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

// Roles a process can serve. One binary joins as many as you list in APP_ROLES;
// listing only some of them is what keeps the admin plane out of a public
// workbench process.
const (
	RoleAdmin     = "admin"
	RoleWorkbench = "workbench"
)

var SupportedRoles = []string{RoleAdmin, RoleWorkbench}

// How a caller becomes one. A process is one of these, never both: a deployment
// either serves its own sign-in form and signs its own session, or it trusts an
// issuer and holds no session of its own.
const (
	AuthModeStandalone = "standalone"
	AuthModeExternal   = "external"
)

var SupportedAuthModes = []string{AuthModeStandalone, AuthModeExternal}

// DevBootstrapPassword is what a development deployment seeds. Production
// refuses to boot with it: it is written down in this repository.
const DevBootstrapPassword = "facetivo-admin"

// Config is the process-wide runtime configuration. Every field is read from
// the environment; the tags are the documentation.
type Config struct {
	Env   string   `env:"APP_ENV" envDefault:"development"`
	Addr  string   `env:"APP_ADDR" envDefault:":8080"`
	Roles []string `env:"APP_ROLES" envDefault:"admin,workbench" envSeparator:","`

	DatabaseURL string `env:"APP_DATABASE_URL,required"`
	DBMaxConns  int    `env:"APP_DB_MAX_CONNS" envDefault:"10"`

	// Which door this process has. See AuthModeStandalone / AuthModeExternal.
	AuthMode string `env:"APP_AUTH_MODE" envDefault:"standalone"`

	// The cookie a session arrives in. A standalone deployment sets it on login
	// and clears it on logout, because it is the one that verified the password.
	// An external one only reads it: there the front door owns the session and a
	// process that never began one has nothing to end.
	SessionName  string `env:"APP_SESSION_COOKIE" envDefault:"facetivo_session"`
	CookieSecure bool   `env:"APP_COOKIE_SECURE" envDefault:"false"`

	// The local door's own signing key and session lifetime. Read only in
	// standalone mode; there is no issuer to sign for this process otherwise.
	JWTSecret string        `env:"APP_JWT_SECRET"`
	TokenTTL  time.Duration `env:"APP_TOKEN_TTL" envDefault:"12h"`

	// The issuer whose tokens this deployment trusts. It is asked who the caller
	// is and nothing else: role, status and memberships stay local.
	Issuer       string   `env:"APP_EXTERNAL_ISSUER"`
	Audience     string   `env:"APP_EXTERNAL_AUDIENCE"`
	JWKSURL      string   `env:"APP_EXTERNAL_JWKS_URL"`
	HMACSecret   string   `env:"APP_EXTERNAL_HMAC_SECRET"`
	Algs         []string `env:"APP_EXTERNAL_ALGS" envSeparator:","`
	SubjectClaim string   `env:"APP_EXTERNAL_SUBJECT_CLAIM" envDefault:"sub"`
	EmailClaim   string   `env:"APP_EXTERNAL_EMAIL_CLAIM" envDefault:"email"`
	NameClaim    string   `env:"APP_EXTERNAL_NAME_CLAIM" envDefault:"name"`
	GroupsClaim  string   `env:"APP_EXTERNAL_GROUPS_CLAIM" envDefault:"groups"`
	AllowGroups  []string `env:"APP_EXTERNAL_ALLOW_GROUPS" envSeparator:","`
	DefaultRole  string   `env:"APP_EXTERNAL_DEFAULT_ROLE" envDefault:"member"`
	LoginURL     string   `env:"APP_EXTERNAL_LOGIN_URL"`
	LogoutURL    string   `env:"APP_EXTERNAL_LOGOUT_URL"`

	// EncryptionKey seals provider keys and data source passwords at rest. It is
	// required, and deliberately not derived from the token secret: rotating what
	// verifies tokens must not make every stored secret unreadable.
	EncryptionKey string `env:"APP_ENCRYPTION_KEY,required"`

	// The first account. It is seeded with whichever way in this deployment uses:
	// a password in standalone, a subject in external. Either way there is no
	// separate "initial credential" to rotate afterwards.
	BootstrapUsername string `env:"APP_BOOTSTRAP_USERNAME" envDefault:"admin"`
	BootstrapEmail    string `env:"APP_BOOTSTRAP_EMAIL" envDefault:"admin@facetivo.local"`
	BootstrapName     string `env:"APP_BOOTSTRAP_NAME" envDefault:"Platform Owner"`
	BootstrapSubject  string `env:"APP_BOOTSTRAP_SUBJECT"`
	BootstrapPassword string `env:"APP_BOOTSTRAP_PASSWORD" envDefault:"facetivo-admin"`

	// Where an object's bytes are kept, decided per object rather than per deployment: the row holds
	// what fits, and a bucket holds what does not. A small object — a chart's rows, a page's segment
	// — is cheaper to read out of its row than to fetch, and a large one — a picture, a file somebody
	// uploaded — is exactly what a `bytea` column is worst at.
	//
	// No bucket means every object stays in its row. A bucket with no threshold gets the default. An
	// endpoint plus a key pair is a gateway over a filesystem, or any S3 that is not AWS; leaving
	// both out is AWS, whose region and credentials the chain already knows.
	//
	// Rows keep their own answer, so turning this on never strands what was written before it: a row
	// that says `postgres` is still read from the database.
	ObjectsS3Bucket    string `env:"APP_OBJECTS_S3_BUCKET"`
	ObjectsS3Threshold int    `env:"APP_OBJECTS_S3_THRESHOLD"`
	ObjectsS3Region    string `env:"APP_OBJECTS_S3_REGION"`
	ObjectsS3Endpoint  string `env:"APP_OBJECTS_S3_ENDPOINT"`
	ObjectsS3Prefix    string `env:"APP_OBJECTS_S3_PREFIX"`
	ObjectsS3AccessKey string `env:"APP_OBJECTS_S3_ACCESS_KEY"`
	ObjectsS3SecretKey string `env:"APP_OBJECTS_S3_SECRET_KEY"`
}

// Load reads envFile and then the environment. An explicit path that cannot be
// opened is an error; the default ./.env is optional so a container that only
// injects environment variables starts without one. godotenv never overwrites
// an existing variable, so the environment always wins.
func Load(envFile string) (Config, error) {
	if envFile != "" {
		if err := godotenv.Load(envFile); err != nil {
			return Config{}, fmt.Errorf("load env file %s: %w", envFile, err)
		}
	} else {
		_ = godotenv.Load(".env")
	}

	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return Config{}, fmt.Errorf("parse environment: %w", err)
	}
	cfg.Roles = normalizeRoles(cfg.Roles)
	cfg.Algs = normalizeAlgs(cfg.Algs, cfg.JWKSURL != "")
	return cfg, nil
}

func (c Config) IsProduction() bool { return c.Env == "production" }

func (c Config) HasRole(role string) bool { return slices.Contains(c.Roles, role) }

// Validate holds the policy a parser cannot express: values that are only wrong
// in combination, and names that must belong to a known set.
func (c Config) Validate() error {
	if len(c.Roles) == 0 {
		return fmt.Errorf("APP_ROLES resolved to no roles (supported: %s)", strings.Join(SupportedRoles, ", "))
	}
	for _, role := range c.Roles {
		if !slices.Contains(SupportedRoles, role) {
			return fmt.Errorf("APP_ROLES has unknown entry %q (supported: %s)", role, strings.Join(SupportedRoles, ", "))
		}
	}

	// Half a key pair is a typo, not a deployment. Neither of them is not a mistake: that is the SDK's
	// own chain — the environment, the shared file, SSO, a role — which is how a deployment on AWS is
	// meant to authenticate, endpoint or not. Whether those credentials work is answered at boot,
	// where the bucket is reached once before anything is stored in it.
	if (c.ObjectsS3AccessKey == "") != (c.ObjectsS3SecretKey == "") {
		return fmt.Errorf("APP_OBJECTS_S3_ACCESS_KEY and APP_OBJECTS_S3_SECRET_KEY are set together, or left out together")
	}
	if c.ObjectsS3Threshold < 0 {
		return fmt.Errorf("APP_OBJECTS_S3_THRESHOLD is a size in bytes, not a negative number")
	}
	if c.ObjectsS3Threshold > 0 && strings.TrimSpace(c.ObjectsS3Bucket) == "" {
		return fmt.Errorf("APP_OBJECTS_S3_THRESHOLD needs APP_OBJECTS_S3_BUCKET: there is nowhere to put what is too big")
	}

	if !slices.Contains(SupportedAuthModes, c.AuthMode) {
		return fmt.Errorf("APP_AUTH_MODE has unknown entry %q (supported: %s)",
			c.AuthMode, strings.Join(SupportedAuthModes, ", "))
	}
	if c.IsStandalone() {
		if len(c.JWTSecret) == 0 {
			return fmt.Errorf("APP_JWT_SECRET is required in standalone mode: it signs this process's own sessions")
		}
		if c.IsProduction() && len(c.JWTSecret) < 32 {
			return fmt.Errorf("APP_JWT_SECRET must be at least 32 characters in production")
		}
		if c.IsProduction() && c.BootstrapPassword == DevBootstrapPassword {
			return fmt.Errorf("APP_BOOTSTRAP_PASSWORD must not be the development default in production")
		}
		return nil
	}

	// The issuer is the only way in, so it is required in external mode. There is
	// no password fallback to boot without it.
	if strings.TrimSpace(c.Issuer) == "" {
		return fmt.Errorf("APP_EXTERNAL_ISSUER is required: it is the only way to sign in")
	}
	if c.Issuer == "facetivo" {
		return fmt.Errorf("APP_EXTERNAL_ISSUER must not be \"facetivo\": that is this process's own name")
	}
	switch {
	case c.JWKSURL != "" && c.HMACSecret != "":
		return fmt.Errorf("set APP_EXTERNAL_JWKS_URL or APP_EXTERNAL_HMAC_SECRET, not both")
	case c.JWKSURL == "" && c.HMACSecret == "":
		return fmt.Errorf("APP_EXTERNAL_JWKS_URL or APP_EXTERNAL_HMAC_SECRET is required")
	}
	// A shared secret is one bearer secret for the whole deployment: whoever
	// guesses it can be anybody. A published key set has no equivalent exposure.
	if c.IsProduction() && c.HMACSecret != "" && len(c.HMACSecret) < 32 {
		return fmt.Errorf("APP_EXTERNAL_HMAC_SECRET must be at least 32 characters in production")
	}
	return nil
}

// IsStandalone reports which door this process has.
func (c Config) IsStandalone() bool { return c.AuthMode == AuthModeStandalone }

// SafeDatabaseURL drops the password so the DSN can be logged.
func (c Config) SafeDatabaseURL() string {
	parsed, err := url.Parse(c.DatabaseURL)
	if err != nil || parsed.User == nil {
		return c.DatabaseURL
	}
	if _, hasPassword := parsed.User.Password(); hasPassword {
		parsed.User = url.UserPassword(parsed.User.Username(), "xxxxx")
	}
	return parsed.String()
}

// normalizeRoles lowercases and de-duplicates the role names, so `Admin, ADMIN`
// is one role rather than a startup failure.
func normalizeRoles(values []string) []string {
	roles := make([]string, 0, len(values))
	for _, value := range values {
		if role := strings.ToLower(strings.TrimSpace(value)); role != "" && !slices.Contains(roles, role) {
			roles = append(roles, role)
		}
	}
	return roles
}

// joseAlgs is how the algorithm names are spelled inside a token. Upper-casing an operand is a fine
// instinct for an environment variable and the wrong one here: `EdDSA` is the name that is not upper
// case, and an allowlist that has lost that spelling rejects every Ed25519 token while looking
// configured.
var joseAlgs = []string{
	"HS256", "HS384", "HS512",
	"RS256", "RS384", "RS512",
	"PS256", "PS384", "PS512",
	"ES256", "ES384", "ES512", "ES256K",
	"EdDSA",
}

// normalizeAlg answers the spelling a token would carry, whatever case it was written in, so
// `eddsa` and `EdDSA` are one algorithm. Anything unrecognised keeps its upper case, which is what
// the allowlist checks upstream look for.
func normalizeAlg(value string) string {
	value = strings.TrimSpace(value)
	for _, alg := range joseAlgs {
		if strings.EqualFold(alg, value) {
			return alg
		}
	}
	return strings.ToUpper(value)
}

// normalizeAlgs picks the algorithms a token may name. An unset allowlist
// follows the key source: a published key set is never allowed to admit an HMAC
// algorithm, which is the one confusion a signature check does not survive.
func normalizeAlgs(values []string, jwks bool) []string {
	algs := make([]string, 0, len(values))
	for _, value := range values {
		if alg := normalizeAlg(value); alg != "" && !slices.Contains(algs, alg) {
			algs = append(algs, alg)
		}
	}
	if len(algs) > 0 {
		return algs
	}
	if jwks {
		return []string{"RS256", "ES256"}
	}
	return []string{"HS256"}
}
