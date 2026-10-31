package datasource

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	// Drivers register themselves with database/sql; nothing here calls them
	// directly except MySQL, whose DSN is built from a typed config so a
	// password with a colon or an @ in it cannot change the shape of the string.
	_ "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	dialTimeout  = 10 * time.Second
	probeTimeout = 15 * time.Second
	connMaxLife  = 30 * time.Minute
)

// Config is one connection as the engines want it. Everything here is either
// stored on the row or typed into a test form; nothing is inferred from a host
// name, and no engine is guessed from a port.
type Config struct {
	Engine   Engine
	Host     string
	Port     int
	Database string
	Username string
	Password string
	Params   map[string]string
}

// DSN renders the driver name and the connection string. Params are applied
// last, so they override the defaults: they are the escape hatch for whatever
// the platform does not model — sslmode, charset, timeouts.
func (c Config) DSN() (driverName string, dsn string, err error) {
	spec, ok := c.Engine.spec()
	if !ok {
		return "", "", fmt.Errorf("unknown engine %q", string(c.Engine))
	}
	if strings.TrimSpace(c.Host) == "" {
		return "", "", errors.New("a host is required")
	}
	if c.Port < 1 || c.Port > 65535 {
		return "", "", fmt.Errorf("port %d is not a valid TCP port", c.Port)
	}

	switch spec.driver {
	case driverMySQL:
		return spec.driver, c.mysqlDSN(), nil
	case driverPostgreSQL:
		return spec.driver, c.urlDSN("postgres", map[string]string{
			"sslmode":         "disable",
			"connect_timeout": strconv.Itoa(int(dialTimeout.Seconds())),
		}), nil
	case driverClickHouse:
		return spec.driver, c.urlDSN("clickhouse", map[string]string{
			"dial_timeout": dialTimeout.String(),
		}), nil
	}
	return "", "", fmt.Errorf("no connection string builder for driver %q", spec.driver)
}

func (c Config) mysqlDSN() string {
	cfg := mysql.NewConfig()
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	cfg.User = c.Username
	cfg.Passwd = c.Password
	cfg.DBName = c.Database
	cfg.Timeout = dialTimeout
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.Params = make(map[string]string, len(c.Params))
	for key, value := range c.Params {
		cfg.Params[key] = value
	}
	return cfg.FormatDSN()
}

func (c Config) urlDSN(scheme string, defaults map[string]string) string {
	values := make(url.Values, len(defaults)+len(c.Params))
	for key, value := range defaults {
		values.Set(key, value)
	}
	for key, value := range c.Params {
		values.Set(key, value)
	}
	target := url.URL{
		Scheme:   scheme,
		Host:     net.JoinHostPort(c.Host, strconv.Itoa(c.Port)),
		Path:     "/" + strings.TrimPrefix(c.Database, "/"),
		RawQuery: values.Encode(),
	}
	if c.Username != "" {
		target.User = url.UserPassword(c.Username, c.Password)
	}
	return target.String()
}

// Pool keeps one *sql.DB per data source. Testing the same connection twice must
// not pay for two handshakes, and the query layer that comes later inherits
// this instead of growing its own.
type Pool struct {
	mu      sync.Mutex
	ttl     time.Duration
	maxOpen int
	entries map[string]*poolEntry
}

type poolEntry struct {
	db       *sql.DB
	dsn      string
	lastUsed time.Time
}

func NewPool(ttl time.Duration, maxOpen int) *Pool {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if maxOpen < 1 {
		maxOpen = 4
	}
	return &Pool{ttl: ttl, maxOpen: maxOpen, entries: map[string]*poolEntry{}}
}

// Open returns the handle for a key, reusing it while the connection is
// unchanged. A config edited under the same key replaces the entry: handing back
// a pool built for the old address would fail with an error nobody expects.
func (p *Pool) Open(key string, cfg Config) (*sql.DB, error) {
	driverName, dsn, err := cfg.DSN()
	if err != nil {
		return nil, err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if entry, ok := p.entries[key]; ok {
		if entry.dsn == dsn {
			entry.lastUsed = time.Now()
			return entry.db, nil
		}
		_ = entry.db.Close()
		delete(p.entries, key)
	}

	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(p.maxOpen)
	db.SetMaxIdleConns(1)
	db.SetConnMaxIdleTime(2 * time.Minute)
	db.SetConnMaxLifetime(connMaxLife)

	p.entries[key] = &poolEntry{db: db, dsn: dsn, lastUsed: time.Now()}
	return db, nil
}

// Forget drops the handle for a key. It runs when a row is deleted, or when its
// connection changed in a way no version number catches: the handle must not
// outlive the thing it points at.
func (p *Pool) Forget(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if entry, ok := p.entries[key]; ok {
		delete(p.entries, key)
		_ = entry.db.Close()
	}
}

// Sweep closes handles idle for longer than the TTL. A data source nobody
// touches should not hold a socket open on a database somebody else is
// operating. Returns how many it closed.
func (p *Pool) Sweep() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	deadline := time.Now().Add(-p.ttl)
	closed := 0
	for key, entry := range p.entries {
		if entry.lastUsed.Before(deadline) {
			delete(p.entries, key)
			_ = entry.db.Close()
			closed++
		}
	}
	return closed
}

func (p *Pool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, entry := range p.entries {
		delete(p.entries, key)
		_ = entry.db.Close()
	}
}

// Probe opens cfg, asks the engine to identify itself, and closes again. This
// is the path for a connection that is not saved yet: nothing is pooled because
// nothing may ever be used again.
func Probe(ctx context.Context, cfg Config) domain.DataSourceProbe {
	driverName, dsn, err := cfg.DSN()
	if err != nil {
		return domain.DataSourceProbe{Error: err.Error()}
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return domain.DataSourceProbe{Error: err.Error()}
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	return probe(ctx, cfg, db)
}

// Probe asks a pooled connection the same question, so testing a saved data
// source costs a ping rather than a handshake.
func (p *Pool) Probe(ctx context.Context, key string, cfg Config) domain.DataSourceProbe {
	db, err := p.Open(key, cfg)
	if err != nil {
		return domain.DataSourceProbe{Error: err.Error()}
	}
	return probe(ctx, cfg, db)
}

func probe(ctx context.Context, cfg Config, db *sql.DB) domain.DataSourceProbe {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	var result domain.DataSourceProbe
	started := time.Now()
	if err := db.PingContext(ctx); err != nil {
		result.LatencyMS = time.Since(started).Milliseconds()
		result.Error = message(err)
		return result
	}

	// A socket that answers is not the same as an engine that answers. The
	// version query is the smallest real query there is, and it is what tells a
	// StarRocks frontend from the MySQL it pretends to be.
	version, err := serverVersion(ctx, db, cfg.Engine)
	result.LatencyMS = time.Since(started).Milliseconds()
	if err != nil {
		result.Error = "Connected, but the engine did not answer: " + message(err)
		return result
	}
	result.OK = true
	result.Server = version
	return result
}

func serverVersion(ctx context.Context, db *sql.DB, engine Engine) (string, error) {
	var version string
	if err := db.QueryRowContext(ctx, registry[engine].versionQuery).Scan(&version); err != nil {
		return "", err
	}
	return strings.TrimSpace(version), nil
}

// message passes the driver's own words through. "Access denied for user
// 'svc'@'10.0.0.5'" is what an operator needs; a paraphrase would only hide it.
// Only the length is bounded, because some drivers wrap a paragraph in theirs.
func message(err error) string {
	text := strings.TrimSpace(err.Error())
	runes := []rune(text)
	if len(runes) > 300 {
		return string(runes[:300]) + "…"
	}
	return text
}
