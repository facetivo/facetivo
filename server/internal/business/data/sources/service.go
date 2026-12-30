package sources

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
)

var dataSourceSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]+[a-z0-9]$`)

// maxParams caps the escape hatch. It is a JSON column of driver options, not a
// configuration language: twenty knobs is already more than anyone should need.
const maxParams = 20

// SourceService owns connections to databases the platform does not own. It
// is the only layer that sees a plaintext password: the store holds ciphertext,
// the API returns a hint, and the engine only ever sees a DSN built here.
type SourceService struct {
	repo   *Repo
	authz  authorization.Overrides
	groups groupScope
	cipher *secret.Cipher
	pool   *datasource.Pool
}

func NewSources(repo *Repo, authz authorization.Overrides, groups groupScope,
	c *secret.Cipher, p *datasource.Pool) *SourceService {
	return &SourceService{repo: repo, authz: authz, groups: groups, cipher: c, pool: p}
}

type CreateDataSourceInput struct {
	Slug     string            `json:"slug"`
	Name     string            `json:"name"`
	Engine   string            `json:"engine"`
	Host     string            `json:"host"`
	Port     int               `json:"port"`
	Database string            `json:"database"`
	Username string            `json:"username"`
	Password string            `json:"password"`
	Params   map[string]string `json:"params"`
	Enabled  *bool             `json:"enabled"`
	// Restricted asks for a grant before anyone may query through this connection.
	Restricted bool `json:"restricted"`
	// Catalog is the external catalog on the engines that have one; empty everywhere else.
	Catalog string `json:"catalog"`
}

// UpdateDataSourceInput keeps "absent" and "set to empty" apart. password is
// three-state: absent keeps the stored one, "" clears it, a value replaces it.
type UpdateDataSourceInput struct {
	Slug     *string            `json:"slug"`
	Name     *string            `json:"name"`
	Engine   *string            `json:"engine"`
	Host     *string            `json:"host"`
	Port     *int               `json:"port"`
	Database *string            `json:"database"`
	Catalog  *string            `json:"catalog"`
	Username *string            `json:"username"`
	Password *string            `json:"password"`
	Params   *map[string]string `json:"params"`
	Enabled  *bool              `json:"enabled"`
	// Restricted is a pointer like the rest: absent means "leave the switch as it is", which is
	// not the same as "turn it off".
	Restricted *bool `json:"restricted"`

	ExpectedVersion int64 `json:"expectedVersion"`
}

// TestDraftInput probes a connection that does not exist yet, so a form can be
// checked before it is saved. The password is used for this request only.
type TestDraftInput struct {
	Engine   string            `json:"engine"`
	Host     string            `json:"host"`
	Port     int               `json:"port"`
	Database string            `json:"database"`
	Catalog  string            `json:"catalog"`
	Username string            `json:"username"`
	Password string            `json:"password"`
	Params   map[string]string `json:"params"`

	// DataSourceID lets an edit reuse the stored password, because the form
	// deliberately does not echo it back.
	DataSourceID string `json:"dataSourceId"`
}

func (s *SourceService) List(ctx context.Context, p DataSourceListParams) (DataSourceListResult, error) {
	return s.repo.ListDataSources(ctx, p)
}

func (s *SourceService) Get(ctx context.Context, id string) (*domain.DataSource, error) {
	item, err := s.repo.GetDataSource(ctx, id)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	return item, err
}

// Dialects is the engine list the console draws its picker from. It comes from
// code, not from a table: adding a dialect is a code change in the registry, and
// the console follows without a migration.
func (s *SourceService) Dialects() []domain.Dialect {
	return datasource.Engines()
}

func (s *SourceService) Create(ctx context.Context, actor *domain.User, in CreateDataSourceInput) (*domain.DataSource, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesCreate); err != nil {
		return nil, err
	}

	next := DataSourceWrite{
		Slug:     strings.TrimSpace(in.Slug),
		Name:     strings.TrimSpace(in.Name),
		Engine:   strings.TrimSpace(strings.ToLower(in.Engine)),
		Host:     strings.TrimSpace(in.Host),
		Port:     in.Port,
		Database: strings.TrimSpace(in.Database),
		Catalog:  strings.TrimSpace(in.Catalog),
		Username: strings.TrimSpace(in.Username),
		Params:   in.Params,
		// Off by default: a connection is open to anyone holding the capability until somebody
		// says otherwise, which is what every connection was before grants existed.
		Restricted: in.Restricted,
	}
	fields := map[string]string{}
	s.validate(fields, &next)
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	sealed, hint, err := s.seal(in.Password)
	if err != nil {
		return nil, err
	}
	next.SetPassword = true
	next.Password = sealed
	next.Hint = hint

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	next.Enabled = enabled

	item, err := s.repo.CreateDataSource(ctx, next)
	if errors.Is(err, ErrDataSourceSlugTaken) {
		return nil, httpx.ValidationError(map[string]string{"slug": "This slug is already in use."})
	}
	if err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("data source created", "actor_id", actor.ID, "datasource_id", item.ID,
		"engine", item.Engine)
	// The password is not in the trail, and it never will be: `secret` is the fact that a credential
	// was set, not the credential. Whoever needs the value reads it where it lives.
	s.repo.audit.Record(ctx, actor, domain.AuditDataSource, item.ID, item.Slug, domain.AuditCreate,
		audit.Diff(
			audit.FieldChange{Field: "slug", Before: "", After: item.Slug},
			audit.FieldChange{Field: "name", Before: "", After: item.Name},
			audit.FieldChange{Field: "engine", Before: "", After: item.Engine},
			audit.FieldChange{Field: "host", Before: "", After: item.Host},
			audit.FieldChange{Field: "port", Before: 0, After: item.Port},
			audit.FieldChange{Field: "database", Before: "", After: item.Database},
			audit.FieldChange{Field: "username", Before: "", After: item.Username},
			audit.FieldChange{Field: "restricted", Before: false, After: item.Restricted},
			audit.FieldChange{Field: "secret", Before: "", After: "set"},
		))
	return item, nil
}

func (s *SourceService) Update(ctx context.Context, actor *domain.User, id string, in UpdateDataSourceInput) (*domain.DataSource, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesUpdate); err != nil {
		return nil, err
	}
	current, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	next := DataSourceWrite{
		Slug: current.Slug, Name: current.Name, Engine: current.Engine,
		Host: current.Host, Port: current.Port, Database: current.Database, Catalog: current.Catalog,
		Username: current.Username, Params: current.Params, Enabled: current.Enabled,
		Restricted: current.Restricted,
	}
	if in.Slug != nil {
		next.Slug = strings.TrimSpace(*in.Slug)
	}
	if in.Name != nil {
		next.Name = strings.TrimSpace(*in.Name)
	}
	if in.Engine != nil {
		next.Engine = strings.TrimSpace(strings.ToLower(*in.Engine))
	}
	if in.Host != nil {
		next.Host = strings.TrimSpace(*in.Host)
	}
	if in.Port != nil {
		next.Port = *in.Port
	}
	if in.Catalog != nil {
		next.Catalog = strings.TrimSpace(*in.Catalog)
	}
	if in.Database != nil {
		next.Database = strings.TrimSpace(*in.Database)
	}
	if in.Username != nil {
		next.Username = strings.TrimSpace(*in.Username)
	}
	if in.Params != nil {
		next.Params = *in.Params
	}
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if in.Restricted != nil {
		next.Restricted = *in.Restricted
	}

	fields := map[string]string{}
	s.validate(fields, &next)

	if in.Password != nil {
		password := strings.TrimSpace(*in.Password)
		if password == "" {
			next.SetPassword = true
			next.Password = nil
			next.Hint = ""
		} else {
			sealed, hint, err := s.seal(password)
			if err != nil {
				return nil, err
			}
			next.SetPassword = true
			next.Password = sealed
			next.Hint = hint
		}
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	if in.ExpectedVersion == 0 {
		in.ExpectedVersion = current.Version
	}

	item, err := s.repo.UpdateDataSource(ctx, id, next, in.ExpectedVersion)
	switch {
	case errors.Is(err, ErrDataSourceSlugTaken):
		return nil, httpx.ValidationError(map[string]string{"slug": "This slug is already in use."})
	case errors.Is(err, platformdb.ErrConflict):
		return nil, httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return nil, httpx.ErrNotFound
	case err != nil:
		return nil, err
	}
	// Credentials are recorded as `set` or `changed`, never as a value: a trail that copied them
	// would be a second place the secret lives, and deleting the datasource would not delete it.
	secretAfter := "unchanged"
	if in.Password != nil && strings.TrimSpace(*in.Password) != "" {
		secretAfter = "changed"
	}
	s.repo.audit.Record(ctx, actor, domain.AuditDataSource, item.ID, item.Slug, domain.AuditUpdate,
		audit.Diff(
			audit.FieldChange{Field: "slug", Before: current.Slug, After: item.Slug},
			audit.FieldChange{Field: "name", Before: current.Name, After: item.Name},
			audit.FieldChange{Field: "host", Before: current.Host, After: item.Host},
			audit.FieldChange{Field: "port", Before: current.Port, After: item.Port},
			audit.FieldChange{Field: "database", Before: current.Database, After: item.Database},
			audit.FieldChange{Field: "username", Before: current.Username, After: item.Username},
			audit.FieldChange{Field: "enabled", Before: current.Enabled, After: item.Enabled},
			audit.FieldChange{Field: "restricted", Before: current.Restricted, After: item.Restricted},
			audit.FieldChange{Field: "secret", Before: "unchanged", After: secretAfter},
		))
	// The pooled handle was built for the old address or credential: drop it now
	// rather than waiting for the idle sweep to notice.
	s.pool.Forget(id)
	httpx.Logger(ctx).Info("data source updated", "actor_id", actor.ID, "datasource_id", id)
	return item, nil
}

func (s *SourceService) Delete(ctx context.Context, actor *domain.User, id string, expectedVersion int64) error {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesDelete); err != nil {
		return err
	}
	current, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if expectedVersion == 0 {
		expectedVersion = current.Version
	}

	err = s.repo.DeleteDataSource(ctx, id, expectedVersion)
	switch {
	case errors.Is(err, platformdb.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return httpx.ErrNotFound
	case err != nil:
		return err
	}
	s.pool.Forget(id)
	httpx.Logger(ctx).Info("data source deleted", "actor_id", actor.ID, "datasource_id", id)
	s.repo.audit.Record(ctx, actor, domain.AuditDataSource, current.ID, current.Slug,
		domain.AuditDelete, nil)
	return nil
}

// Test opens the stored connection. A failed probe is still a 200: the caller
// asked "does it work", and "no, because …" is the answer it wants.
func (s *SourceService) Test(ctx context.Context, actor *domain.User, id string) (*domain.DataSourceProbe, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesTest); err != nil {
		return nil, err
	}
	item, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	password, err := s.password(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	probe := s.pool.Probe(ctx, item.ID, configOf(item, password))
	return &probe, nil
}

// Grants is who may query through one connection. Reading them takes the same capability as
// changing them: the list is the management view of a decision, and a person who may not make
// the decision has no use for the list.
func (s *SourceService) Grants(ctx context.Context, actor *domain.User,
	id string) ([]domain.DatasourceGrant, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesUpdate); err != nil {
		return nil, err
	}
	item, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.repo.DatasourceGrants(ctx, item.ID)
}

// SetGrants replaces the list, and nothing else: a page showing four names and a request saying
// "these four" is one decision, and expressing it as add/remove is how two administrators undo
// each other one row at a time.
func (s *SourceService) SetGrants(ctx context.Context, actor *domain.User, id string,
	grants []domain.DatasourceGrant) ([]domain.DatasourceGrant, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesUpdate); err != nil {
		return nil, err
	}
	item, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	// Each principal has to be one the platform actually has: a grant to a uuid nobody owns is
	// access granted to nobody, and reads on a page as if it were access.
	users, groups := make([]string, 0, len(grants)), make([]string, 0, len(grants))
	for _, grant := range grants {
		switch grant.PrincipalType {
		case domain.PrincipalUser:
			users = append(users, grant.PrincipalID)
		case domain.PrincipalGroup:
			groups = append(groups, grant.PrincipalID)
		default:
			return nil, httpx.ValidationError(map[string]string{
				"grants": "A grant goes to a person or to a group.",
			})
		}
		if strings.TrimSpace(grant.PrincipalID) == "" {
			return nil, httpx.ValidationError(map[string]string{
				"grants": "Every grant needs somebody to grant it to.",
			})
		}
	}
	found, err := s.groups.PrincipalsExist(ctx, users, groups)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, httpx.ValidationError(map[string]string{
			"grants": "One of those accounts or groups does not exist.",
		})
	}

	before, err := s.repo.DatasourceGrants(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReplaceDatasourceGrants(ctx, item.ID, actor.ID, grants); err != nil {
		return nil, err
	}
	after, err := s.repo.DatasourceGrants(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("data source grants replaced", "actor_id", actor.ID,
		"datasource_id", item.ID, "count", len(grants))
	s.repo.audit.Record(ctx, actor, domain.AuditDataSource, item.ID, item.Slug, domain.AuditGrants,
		audit.Diff(audit.FieldChange{Field: "grants", Before: before, After: after}))
	return after, nil
}

// TestDraft checks a connection nobody has saved yet: fill the form, press test,
// see what happens. Nothing is stored and nothing is pooled.
func (s *SourceService) TestDraft(ctx context.Context, actor *domain.User, in TestDraftInput) (*domain.DataSourceProbe, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesTest); err != nil {
		return nil, err
	}

	next := DataSourceWrite{
		Engine:   strings.TrimSpace(strings.ToLower(in.Engine)),
		Host:     strings.TrimSpace(in.Host),
		Port:     in.Port,
		Database: strings.TrimSpace(in.Database),
		Catalog:  strings.TrimSpace(in.Catalog),
		Username: strings.TrimSpace(in.Username),
		Params:   in.Params,
	}
	fields := map[string]string{}
	s.validateConnection(fields, &next)

	password := in.Password
	if strings.TrimSpace(password) == "" && in.DataSourceID != "" {
		stored, err := s.password(ctx, in.DataSourceID)
		if err != nil {
			return nil, err
		}
		password = stored
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	probe := datasource.Probe(ctx, datasource.Config{
		Engine:   datasource.Engine(next.Engine),
		Host:     next.Host,
		Port:     next.Port,
		Database: next.Database,
		Catalog:  next.Catalog,
		Username: next.Username,
		Password: password,
		Params:   next.Params,
	})
	return &probe, nil
}

// validate fills fields with everything wrong about a row, rather than returning
// on the first fault: a form wants all of it at once.
func (s *SourceService) validate(fields map[string]string, next *DataSourceWrite) {
	switch {
	case next.Slug == "":
		fields["slug"] = "A slug is required."
	case !dataSourceSlugPattern.MatchString(next.Slug):
		fields["slug"] = "Use at least three characters: lowercase letters, digits, dots, dashes and underscores."
	}
	switch {
	case next.Name == "":
		fields["name"] = "A name is required."
	case len([]rune(next.Name)) > 80:
		fields["name"] = "Keep the name under 80 characters."
	}
	s.validateConnection(fields, next)
}

// validateConnection checks only what a connection needs. A draft has no name
// and no slug — it is a form being tried out, not a row being written — so the
// two checks are separate rather than one with flags.
func (s *SourceService) validateConnection(fields map[string]string, next *DataSourceWrite) {
	// The engine set lives in the registry, so this check is the only place a
	// wrong dialect can be stopped — there is no constraint on the column.
	if !datasource.Engine(next.Engine).Valid() {
		fields["engine"] = "Pick one of the supported engines."
	}
	switch {
	case next.Host == "":
		fields["host"] = "A host is required."
	case strings.ContainsAny(next.Host, " \t/") || strings.HasPrefix(next.Host, "http"):
		fields["host"] = "A host is a name or an address, not a URL."
	}
	// An omitted port takes the engine's own default: a StarRocks frontend is on
	// 9030 and asking an operator to remember that is the server's job, not theirs.
	if next.Port == 0 {
		next.Port = datasource.DefaultPort(datasource.Engine(next.Engine))
	}
	if next.Port < 1 || next.Port > 65535 {
		fields["port"] = "Use a port between 1 and 65535."
	}
	// A database name is a default for the MySQL family and ClickHouse — `db.table` reads past it —
	// so leaving it empty is how one account against a cluster of forty databases is described.
	// Postgres has no such thing: the name is the connection.
	if next.Database == "" && datasource.RequiresDatabase(datasource.Engine(next.Engine)) {
		fields["database"] = "A PostgreSQL connection is one database: name it."
	}
	if next.Username == "" {
		fields["username"] = "A username is required."
	}
	next.Params = normalizeParams(fields, next.Params)
}

func normalizeParams(fields map[string]string, params map[string]string) map[string]string {
	cleaned := make(map[string]string, len(params))
	for key, value := range params {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		cleaned[key] = strings.TrimSpace(value)
	}
	if len(cleaned) > maxParams {
		fields["params"] = "At most 20 extra parameters."
		return params
	}
	return cleaned
}

// configOf turns a row plus its plaintext password into a connection. The
// password arrives as an argument and is never read back from the row.
func configOf(item *domain.DataSource, password string) datasource.Config {
	return datasource.Config{
		Engine:   datasource.Engine(item.Engine),
		Host:     item.Host,
		Port:     item.Port,
		Database: item.Database,
		Catalog:  item.Catalog,
		Username: item.Username,
		Password: password,
		Params:   item.Params,
	}
}

func (s *SourceService) password(ctx context.Context, id string) (string, error) {
	sealed, err := s.repo.DataSourcePassword(ctx, id)
	if err != nil && !errors.Is(err, platformdb.ErrNotFound) {
		return "", err
	}
	if len(sealed) == 0 {
		return "", nil
	}
	plaintext, err := s.cipher.Open(sealed)
	if err != nil {
		return "", httpx.NewError(http.StatusInternalServerError, "credential_unreadable",
			"Stored password cannot be decrypted with the current APP_ENCRYPTION_KEY.")
	}
	return string(plaintext), nil
}

func (s *SourceService) seal(password string) ([]byte, string, error) {
	if strings.TrimSpace(password) == "" {
		return nil, "", nil
	}
	sealed, err := s.cipher.Seal([]byte(password))
	if err != nil {
		return nil, "", err
	}
	return sealed, secret.Hint(password), nil
}

type groupScope interface {
	PrincipalsExist(ctx context.Context, users, groups []string) (bool, error)
	VisibleTo(ctx context.Context, actor *domain.User) ([]string, error)
	GroupsOf(ctx context.Context, userID string) ([]string, error)
}
