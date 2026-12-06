package externals

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/facetivo/facetivo/server/internal/business/externals/credential"
	"github.com/facetivo/facetivo/server/internal/business/externals/protocol"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
)

type Spaces interface {
	IsMember(context.Context, string, string) (bool, error)
	IsManager(context.Context, string, string) (bool, error)
}

type Service struct {
	db         platformdb.Conn
	spaces     Spaces
	vault      *secret.Cipher
	client     *protocol.Client
	identities map[string]Identity
	callback   string
}

func New(pool *sql.DB, spaces Spaces, vault *secret.Cipher, hosts []string, rawIdentities, callback string) (*Service, error) {
	client, err := protocol.NewClient(hosts)
	if err != nil {
		return nil, err
	}
	s := &Service{db: platformdb.Fenced(pool), spaces: spaces, client: client, vault: vault, identities: map[string]Identity{}, callback: strings.TrimSpace(callback)}
	if s.callback != "" {
		u, err := url.Parse(s.callback)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
			u.Path != "/api/workbench/external-tools/oauth/callback" {
			return nil, errors.New("APP_EXTERNAL_TOOLS_OAUTH_CALLBACK must be the public HTTPS Workbench OAuth callback")
		}
	}
	if strings.TrimSpace(rawIdentities) != "" {
		sources, err := readJSON[map[string]Identity]([]byte(rawIdentities))
		if err != nil {
			return nil, errors.New("invalid APP_EXTERNAL_TOOLS_WORKLOAD_IDENTITIES")
		}
		for id, item := range sources {
			if strings.TrimSpace(id) == "" || strings.TrimSpace(item.Name) == "" {
				return nil, errors.New("workload identities require an alias and name")
			}
			if err := credential.ValidateWorkloadSource(item.Source); err != nil {
				return nil, fmt.Errorf("workload identity %q: %w", id, err)
			}
			if client.ValidateURL(item.Source.TokenURL) != nil || client.ValidateURL(item.Source.ResourceEndpoint) != nil {
				return nil, fmt.Errorf("workload identity %q targets a disallowed endpoint", id)
			}
			item.ID = id
			s.identities[id] = item
		}
	}
	return s, nil
}

func normalGroup(raw string) (string, error) {
	group := strings.TrimSpace(raw)
	if group == "" || group == "me" {
		return "", nil
	}
	id, err := uuid.Parse(group)
	if err != nil {
		return "", httpx.ErrNotFound
	}
	return id.String(), nil
}

func (s *Service) access(ctx context.Context, actor *domain.User, group string, manage bool) error {
	if actor == nil || actor.ID == "" {
		return httpx.ErrForbidden
	}
	if group == "" {
		return nil
	}
	var allowed bool
	var err error
	if manage {
		allowed, err = s.spaces.IsManager(ctx, group, actor.ID)
	} else {
		allowed, err = s.spaces.IsMember(ctx, group, actor.ID)
	}
	if err != nil {
		return err
	}
	if !allowed {
		return httpx.ErrNotFound
	}
	return nil
}

func (s *Service) inScope(ctx context.Context, actor *domain.User, group, id string, manage bool) (Connection, error) {
	if err := s.access(ctx, actor, group, manage); err != nil {
		return Connection{}, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return Connection{}, httpx.ErrNotFound
	}
	item, err := s.load(ctx, parsed.String())
	if err != nil {
		return item, err
	}
	if item.groupID != group || group == "" && item.ownerID != actor.ID {
		return Connection{}, httpx.ErrNotFound
	}
	return item, nil
}

func (s *Service) prepare(ctx context.Context, in Input, prev Connection) (Connection, error) {
	item := prev
	item.Name, item.Endpoint = strings.TrimSpace(in.Name), strings.TrimSpace(in.Endpoint)
	if item.Name == "" || utf8.RuneCountInString(item.Name) > 120 {
		return item, fail("name", "Enter a connection name up to 120 characters.")
	}
	if in.Kind != openAPI && in.Kind != mcp {
		return item, fail("kind", "Select OpenAPI or MCP.")
	}
	if prev.ID != "" && in.Kind != prev.Kind {
		return item, fail("kind", "A connection keeps its original protocol.")
	}
	item.Kind = in.Kind
	validateEndpoint := s.client.ValidateURL
	if item.Kind == openAPI {
		validateEndpoint = s.client.ValidateOpenAPIEndpoint
	}
	if err := validateEndpoint(item.Endpoint); err != nil {
		return item, fail("endpoint", err.Error())
	}
	item.Auth = in.Auth
	item.Auth.Username = strings.TrimSpace(item.Auth.Username)
	item.Auth.ClientID = strings.TrimSpace(item.Auth.ClientID)
	item.Auth.Issuer = strings.TrimSpace(item.Auth.Issuer)
	item.Auth.TokenURL = strings.TrimSpace(item.Auth.TokenURL)
	item.Auth.AuthorizationURL = strings.TrimSpace(item.Auth.AuthorizationURL)
	item.Auth.Resource = strings.TrimSpace(item.Auth.Resource)
	item.Auth.WorkloadIdentity = strings.TrimSpace(item.Auth.WorkloadIdentity)
	item.Auth.Scopes = slices.Compact(slices.Sorted(slices.Values(item.Auth.Scopes)))
	switch item.Auth.Mode {
	case noAuth, basic, bearer, mtls:
		if item.Auth.Mode != basic {
			item.Auth.Username = ""
		}
	case oauth:
		if s.callback == "" {
			return item, fail("auth.mode", "The deployment needs a public OAuth callback URL.")
		}
	case workload:
		identity, ok := s.identities[item.Auth.WorkloadIdentity]
		if !ok || !identity.allowed(item.groupID, item.ownerID) || identity.Source.ResourceEndpoint != item.Endpoint {
			return item, fail("auth.workloadIdentity", "Select the deployment identity for this exact endpoint.")
		}
	default:
		return item, fail("auth.mode", "Select a supported authentication method.")
	}

	nextAuth := Auth{Mode: item.Auth.Mode}
	switch item.Auth.Mode {
	case basic:
		nextAuth.Username = item.Auth.Username
	case workload:
		nextAuth.WorkloadIdentity = item.Auth.WorkloadIdentity
	case oauth:
		nextAuth = item.Auth
	}
	item.Auth = nextAuth
	if item.Auth.Mode == oauth {
		resolved, err := s.resolveOAuth(ctx, item.Auth, item.Kind, item.Endpoint)
		if err != nil {
			return item, err
		}
		item.Auth = resolved
	}
	identityChanged := prev.Endpoint != item.Endpoint || !reflect.DeepEqual(prev.Auth, item.Auth)
	cred := Secret{}
	if in.Credential != nil {
		cred = *in.Credential
	} else if !identityChanged {
		var err error
		cred, err = s.secret(prev)
		if err != nil {
			return item, err
		}
	}
	if err := validateSecret(item.Auth, cred); err != nil {
		return item, err
	}
	cred = credentialFor(item.Auth.Mode, cred)
	if cred != (Secret{}) {
		if in.Credential != nil || identityChanged || !prev.HasCredential {
			var err error
			item.sealed, err = s.seal(cred)
			if err != nil {
				return item, err
			}
		}
	} else {
		item.sealed = nil
	}

	if item.Auth.Mode == oauth {
		cfg := item.oauthConfig(cred)
		if err := credential.ValidateOAuth(cfg); err != nil {
			return item, fail("auth", err.Error())
		}
	}
	if identityChanged || in.Credential != nil {
		item.authVersion++
		for i := range item.Operations {
			item.Operations[i].Enabled = false
		}
	}
	if item.Kind == openAPI {
		if in.Spec != nil {
			item.spec = *in.Spec
		}
		if item.spec == "" || len(item.spec) > maxSpecBytes {
			return item, fail("spec", "Paste an OpenAPI 3.x document up to 768 KiB.")
		}
		ops, err := protocol.ParseOpenAPI([]byte(item.spec))
		if err != nil {
			return item, fail("spec", err.Error())
		}
		if err := item.replaceOperations(ops); err != nil {
			return item, err
		}
	} else {
		if in.Spec != nil && strings.TrimSpace(*in.Spec) != "" {
			return item, fail("spec", "MCP tools are discovered from the server.")
		}
		if identityChanged {
			item.Operations = nil
		}
	}
	return item, nil
}

func credentialFor(mode string, value Secret) Secret {
	switch mode {
	case basic:
		return Secret{Password: value.Password}
	case bearer:
		return Secret{Token: value.Token}
	case oauth:
		return Secret{ClientSecret: value.ClientSecret}
	case mtls:
		return Secret{Certificate: value.Certificate, PrivateKey: value.PrivateKey, CACertificate: value.CACertificate}
	}
	return Secret{}
}

func (s *Service) secret(item Connection) (Secret, error) {
	if len(item.sealed) == 0 {
		return Secret{}, nil
	}
	raw, err := s.vault.Open(item.sealed)
	if err != nil {
		return Secret{}, errors.New("could not read the saved external tool credential")
	}
	return readJSON[Secret](raw)
}

func (s *Service) seal(value any) ([]byte, error) {
	raw, err := jsonBytes(value)
	if err != nil {
		return nil, err
	}
	return s.vault.Seal(raw)
}

func nameFor(connection, id string) string {
	digest := sha256.Sum256([]byte(connection + "\x00" + id))
	parts := strings.FieldsFunc(strings.ToLower(id), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	label := strings.Join(parts, "_")
	if label == "" {
		label = "operation"
	}
	return "external_" + label[:min(len(label), 28)] + "_" + hex.EncodeToString(digest[:12])
}

func (item *Connection) replaceOperations(found []protocol.Operation) error {
	if len(found) > maxConnectionTools {
		return fail("operations", "A connection can publish a catalog of up to 250 operations.")
	}
	previous := map[string]Operation{}
	for _, op := range item.Operations {
		previous[op.ID] = op
	}
	item.Operations = make([]Operation, 0, len(found))
	seen := map[string]bool{}
	for _, def := range found {
		if def.ID == "" || seen[def.ID] {
			return fail("operations", "Each discovered operation needs a unique identifier.")
		}
		seen[def.ID] = true
		available := item.supports(def)
		old := previous[def.ID]
		item.Operations = append(item.Operations, Operation{
			ID: def.ID, Name: def.Name, Description: def.Description, Method: def.Method, Path: def.Path, Supported: available,
			Enabled:         available && old.Enabled && reflect.DeepEqual(old.Definition, &def),
			InteractiveOnly: item.interactiveOnly(), Definition: &def,
		})
	}
	return nil
}

func (item Connection) interactiveOnly() bool {
	return item.Auth.Mode == oauth
}

func (item Connection) supports(op protocol.Operation) bool {
	if item.Kind == mcp || len(op.Security) == 0 {
		return true
	}
	for _, requirement := range op.Security {
		if len(requirement) == 0 && item.Auth.Mode == noAuth {
			return true
		}
		if len(requirement) != 1 {
			continue
		}
		for name, scopes := range requirement {
			scheme := op.SecuritySchemes[name]
			switch item.Auth.Mode {
			case basic:
				if scheme.Type == "http" && strings.EqualFold(scheme.Scheme, "basic") {
					return true
				}
			case bearer:
				if scheme.Type == "http" && strings.EqualFold(scheme.Scheme, "bearer") {
					return true
				}
			case mtls:
				if scheme.Type == "mutualTLS" {
					return true
				}
			case workload:
				if scheme.Type == "oauth2" || scheme.Type == "openidconnect" || scheme.Type == "openIdConnect" || scheme.Type == "http" && strings.EqualFold(scheme.Scheme, "bearer") {
					return true
				}
			case oauth:
				if scheme.Type == "oauth2" || scheme.Type == "openIdConnect" {
					if slices.ContainsFunc(scopes, func(scope string) bool { return !slices.Contains(item.Auth.Scopes, scope) }) {
						continue
					}
					return true
				}
			}
		}
	}
	return false
}

func (s *Service) public(item Connection) Connection {
	if item.Auth.Mode == oauth && item.Auth.Issuer != "" {
		item.CallbackURL = s.redirect(item.Auth.Issuer)
	}
	item.Operations = slices.Clone(item.Operations)
	for i := range item.Operations {
		item.Operations[i].ToolName = nameFor(item.ID, item.Operations[i].ID)
		item.Operations[i].Definition = nil
	}
	return item
}

func (s *Service) Catalog(ctx context.Context, actor *domain.User, group string) ([]ToolChoice, error) {
	if err := s.access(ctx, actor, group, false); err != nil {
		return nil, err
	}
	items, err := s.list(ctx, actor, group)
	if err != nil {
		return nil, err
	}
	out := []ToolChoice{}
	for _, item := range items {
		for _, op := range item.Operations {
			if op.Enabled && op.Supported {
				out = append(out, ToolChoice{ToolName: nameFor(item.ID, op.ID), Name: op.Name, Description: op.Description, ConnectionName: item.Name, InteractiveOnly: item.interactiveOnly()})
			}
		}
	}
	return out, nil
}

func (s *Service) ValidateSelection(ctx context.Context, actor *domain.User, group string, picked []string) error {
	if len(picked) == 0 {
		return nil
	}
	if len(picked) > 64 {
		return fail("externalTools", "An Agent can select at most 64 external tools.")
	}
	choices, err := s.Catalog(ctx, actor, group)
	if err != nil {
		return err
	}
	for _, name := range picked {
		if !slices.ContainsFunc(choices, func(choice ToolChoice) bool { return choice.ToolName == name }) {
			return fail("externalTools", "Select only published operations in this workspace.")
		}
	}
	return nil
}

func (identity Identity) allowed(group, owner string) bool {
	if group == "" {
		return slices.Contains(identity.Users, owner)
	}
	return slices.Contains(identity.Groups, group)
}
