package promquery

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
)

type Service struct {
	repo   repo
	vault  *secret.Cipher
	client *client
	authz  authorization.Overrides
	canSee func(context.Context, string, string) (bool, error)
}

func New(pool *sql.DB, vault *secret.Cipher, authz authorization.Overrides,
	canSee func(context.Context, string, string) (bool, error)) *Service {
	return &Service{repo: repo{db.Fenced(pool)}, vault: vault, authz: authz, canSee: canSee, client: newClient()}
}

func (s *Service) prepareConnection(ctx context.Context, id string, in ConnectionInput) (Connection, error) {
	var previous Connection
	if id != "" {
		var err error
		previous, err = s.repo.connection(ctx, id)
		if err != nil {
			return Connection{}, err
		}
		if in.Version != previous.Version {
			return Connection{}, httpx.ErrConflict
		}
	}
	item, err := validateConnection(in, previous)
	if err != nil {
		return Connection{}, err
	}
	switch {
	case !item.needsCredential():
		item.credential = nil
	case in.Credential != nil:
		raw, err := credentialJSON(item.Auth, *in.Credential)
		if err != nil {
			return Connection{}, err
		}
		item.credential, err = s.vault.Seal(raw)
		if err != nil {
			return Connection{}, err
		}
	case !previous.HasCredential || item.Auth != previous.Auth || item.BaseURL != previous.BaseURL:
		return Connection{}, httpx.ValidationError(map[string]string{"credential": "Enter credentials for this endpoint and authentication configuration."})
	}
	return item, nil
}

func (s *Service) decrypt(item Connection) (Credentials, error) {
	var result Credentials
	if item.needsCredential() {
		raw, err := s.vault.Open(item.credential)
		if err != nil {
			return Credentials{}, err
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return Credentials{}, err
		}
	}
	return result, nil
}

func (s *Service) run(ctx context.Context, source Connection, in RunInput, limit int, admin bool) (Result, error) {
	if !ValidExpression(in.Expression) {
		return Result{}, httpx.ValidationError(map[string]string{"expression": "Enter a PromQL expression up to 16 KiB."})
	}
	credential, err := s.decrypt(source)
	if err != nil {
		return Result{}, err
	}
	return s.client.query(ctx, source, credential, in, limit, admin)
}

// RequireConnection checks a saved reference in the workspace that will evaluate it.
func (s *Service) RequireConnection(ctx context.Context, actor *domain.User, group, id string) error {
	_, err := s.visibleConnection(ctx, actor, group, id)
	return err
}

func (s *Service) metrics(ctx context.Context, item Connection, search, cursor string, patterns ...string) (MetricList, error) {
	credential, err := s.decrypt(item)
	if err != nil {
		return MetricList{}, err
	}
	return s.client.metrics(ctx, item, credential, search, cursor, patterns...)
}

func (s *Service) visibleConnections(ctx context.Context, actor *domain.User, group string) ([]ConnectionRef, error) {
	groupID, err := s.workspace(ctx, actor, group)
	if err != nil {
		return nil, err
	}
	return s.repo.scopedConnections(ctx, groupID, actor.ID)
}

func (s *Service) visibleConnection(ctx context.Context, actor *domain.User, group, value string) (Connection, error) {
	groupID, err := s.workspace(ctx, actor, group)
	if err != nil {
		return Connection{}, err
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return Connection{}, httpx.ErrNotFound
	}
	return s.repo.scopedConnection(ctx, groupID, actor.ID, id.String())
}

func (s *Service) workspace(ctx context.Context, actor *domain.User, groupID string) (string, error) {
	if actor == nil || actor.ID == "" {
		return "", httpx.ErrForbidden
	}
	if groupID == "" {
		return "", nil
	}
	group, err := uuid.Parse(groupID)
	if err != nil {
		return "", httpx.ErrNotFound
	}
	allowed, err := s.canSee(ctx, group.String(), actor.ID)
	if err != nil {
		return "", err
	}
	if !allowed {
		return "", httpx.ErrForbidden
	}
	return group.String(), nil
}
