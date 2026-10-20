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

// Config is the process-wide runtime configuration. Every field is read from
// the environment; the tags are the documentation.
type Config struct {
	Env   string   `env:"APP_ENV" envDefault:"development"`
	Addr  string   `env:"APP_ADDR" envDefault:":8080"`
	Roles []string `env:"APP_ROLES" envDefault:"admin,workbench" envSeparator:","`

	DatabaseURL  string        `env:"APP_DATABASE_URL,required"`
	DBMaxConns   int           `env:"APP_DB_MAX_CONNS" envDefault:"10"`
	JWTSecret    string        `env:"APP_JWT_SECRET,required"`
	TokenTTL     time.Duration `env:"APP_TOKEN_TTL" envDefault:"12h"`
	SessionName  string        `env:"APP_SESSION_COOKIE" envDefault:"facetivo_session"`
	CookieSecure bool          `env:"APP_COOKIE_SECURE" envDefault:"false"`

	// EncryptionKey seals provider credentials at rest. It is required and
	// deliberately not derived from JWTSecret: rotating a signing key must not
	// make every stored credential unreadable.
	EncryptionKey string `env:"APP_ENCRYPTION_KEY,required"`

	BootstrapUsername string `env:"APP_BOOTSTRAP_USERNAME" envDefault:"admin"`
	BootstrapEmail    string `env:"APP_BOOTSTRAP_EMAIL" envDefault:"admin@facetivo.local"`
	BootstrapPassword string `env:"APP_BOOTSTRAP_PASSWORD" envDefault:"facetivo-admin"`
	BootstrapName     string `env:"APP_BOOTSTRAP_NAME" envDefault:"Platform Owner"`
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
	return cfg, nil
}

func (c Config) IsProduction() bool { return c.Env == "production" }

func (c Config) HasRole(role string) bool { return slices.Contains(c.Roles, role) }

// Validate holds the policy a parser cannot express: values that are only wrong
// in combination, and names that must belong to a known set.
func (c Config) Validate() error {
	if c.IsProduction() && c.JWTSecret == "dev-only-insecure-secret-change-me" {
		return fmt.Errorf("APP_JWT_SECRET must be set in production")
	}
	// The seeded owner is the one account that cannot be recovered through the
	// console, so a known password must never survive into production.
	if c.IsProduction() && c.BootstrapPassword == "facetivo-admin" {
		return fmt.Errorf("APP_BOOTSTRAP_PASSWORD must be set in production")
	}
	if len(c.Roles) == 0 {
		return fmt.Errorf("APP_ROLES resolved to no roles (supported: %s)", strings.Join(SupportedRoles, ", "))
	}
	for _, role := range c.Roles {
		if !slices.Contains(SupportedRoles, role) {
			return fmt.Errorf("APP_ROLES has unknown entry %q (supported: %s)", role, strings.Join(SupportedRoles, ", "))
		}
	}
	return nil
}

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
