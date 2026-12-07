package externals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/externals/credential"
	"github.com/facetivo/facetivo/server/internal/business/externals/protocol"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type externalTool struct {
	service           *Service
	connectionID      string
	connectionVersion int64
	operation         Operation
}

func (t externalTool) Name() string { return nameFor(t.connectionID, t.operation.ID) }
func (t externalTool) Description() string {
	if t.operation.Description == "" || t.operation.Description == t.operation.Name {
		return t.operation.Name
	}
	return t.operation.Name + " — " + t.operation.Description
}
func (t externalTool) Schema() map[string]any {
	schema, _ := readJSON[map[string]any](t.operation.Definition.InputSchema)
	return schema
}
func (t externalTool) AuthorizationTarget() (string, int64) {
	return t.connectionID, t.connectionVersion
}
func (t externalTool) Appearance() tooling.Appearance { return tooling.Appearance{Icon: "connector"} }

func (s *Service) Tools(ctx context.Context, actor *domain.User, conversation *domain.Conversation, source *domain.TurnSource) ([]tooling.Tool, error) {
	if len(conversation.ExternalTools) == 0 {
		return nil, nil
	}
	return s.workspaceTools(ctx, actor, conversation.GroupID, source != nil, func(name string) bool {
		return slices.Contains(conversation.ExternalTools, name)
	})
}

// WorkspaceTools resolves operations published for use within a workspace.
func (s *Service) WorkspaceTools(ctx context.Context, actor *domain.User, groupID string) ([]tooling.Tool, error) {
	return s.workspaceTools(ctx, actor, groupID, false, func(string) bool { return true })
}

func (s *Service) workspaceTools(ctx context.Context, actor *domain.User, groupID string, unattended bool, selected func(string) bool) ([]tooling.Tool, error) {
	if err := s.access(ctx, actor, groupID, false); err != nil {
		if errors.Is(err, httpx.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	items, err := s.list(ctx, actor, groupID)
	if err != nil {
		return nil, err
	}
	var tools []tooling.Tool
	for _, item := range items {
		if unattended && item.interactiveOnly() {
			continue
		}
		for _, op := range item.Operations {
			if op.Enabled && op.Supported && op.Definition != nil && selected(nameFor(item.ID, op.ID)) {
				tools = append(tools, externalTool{service: s, connectionID: item.ID, connectionVersion: item.Version, operation: op})
			}
		}
	}
	return tools, nil
}

func (t externalTool) Invoke(ctx context.Context, args json.RawMessage) (any, error) {
	rt, ok := tooling.RuntimeFrom(ctx)
	if !ok || rt.Actor == nil {
		return nil, httpx.ErrForbidden
	}
	s := t.service
	item, err := s.inScope(ctx, rt.Actor, rt.GroupID, t.connectionID, false)
	if err != nil {
		return nil, err
	}
	if item.Version != t.connectionVersion {
		return nil, httpx.NewError(409, "external_tool_changed", "The tool connection changed. Start a new request to load its current operations.")
	}
	if rt.Unattended && item.interactiveOnly() {
		return nil, httpx.ErrForbidden
	}
	at := slices.IndexFunc(item.Operations, func(op Operation) bool {
		return op.ID == t.operation.ID && op.Enabled && op.Supported && op.Definition != nil
	})
	if at < 0 {
		return nil, httpx.ErrNotFound
	}
	op := item.Operations[at]
	auth, err := s.requestAuth(ctx, rt.Actor, item, false)
	if err != nil {
		if errors.Is(err, authorizationRequired) && !rt.Unattended && !rt.ResumedAuthorization {
			return oauthAwait(item), nil
		}
		return nil, err
	}
	raw, err := s.client.Invoke(ctx, item.Endpoint, *op.Definition, args, auth)
	// An MCP handshake precedes tools/call. After dispatch, only read operations can be retried.
	var upstream *protocol.HTTPError
	if errors.As(err, &upstream) && upstream.StatusCode == http.StatusUnauthorized && item.Auth.Mode == oauth &&
		(op.Definition.ReadOnly || upstream.BeforeOperation) {
		if auth, err = s.requestAuth(ctx, rt.Actor, item, true); err == nil {
			raw, err = s.client.Invoke(ctx, item.Endpoint, *op.Definition, args, auth)
		}
	}
	if errors.Is(err, authorizationRequired) && !rt.Unattended && !rt.ResumedAuthorization {
		return oauthAwait(item), nil
	}
	if err != nil {
		return nil, externalError(err)
	}
	return raw, nil
}

func oauthAwait(item Connection) tooling.Await {
	return tooling.Await{Kind: "oauth", ConnectionID: item.ID, ConnectionName: item.Name, ConnectionVersion: item.Version}
}

func (s *Service) requestAuth(ctx context.Context, actor *domain.User, item Connection, refresh bool) (protocol.Auth, error) {
	secret, err := s.secret(item)
	if err != nil {
		return protocol.Auth{}, err
	}
	switch item.Auth.Mode {
	case basic:
		return protocol.Auth{Basic: true, Username: item.Auth.Username, Password: secret.Password}, nil
	case bearer:
		return protocol.Auth{BearerToken: secret.Token}, nil
	case mtls:
		cert, ca, err := credential.ParseMTLS(secret.Certificate, secret.PrivateKey, secret.CACertificate)
		return protocol.Auth{Certificate: cert, RootCAs: ca}, err
	case oauth:
		token, err := s.personalToken(ctx, actor, item, secret, refresh)
		return protocol.Auth{BearerToken: token}, err
	case workload:
		identity, ok := s.identities[item.Auth.WorkloadIdentity]
		if !ok || !identity.allowed(item.groupID, item.ownerID) || identity.Source.ResourceEndpoint != item.Endpoint {
			return protocol.Auth{}, httpx.ErrForbidden
		}
		token, err := credential.ExchangeWorkload(ctx, s.client.HTTPClient(protocol.Auth{}), identity.Source)
		if err != nil {
			return protocol.Auth{}, httpx.NewError(422, "external_workload_unavailable", "Could not obtain a short-lived credential from the deployment identity provider.")
		}
		return protocol.Auth{BearerToken: token.AccessToken}, nil
	case noAuth:
		return protocol.Auth{}, nil
	default:
		return protocol.Auth{}, httpx.ErrForbidden
	}
}

func externalError(err error) error {
	var remote *protocol.HTTPError
	if errors.As(err, &remote) {
		return httpx.NewError(422, "external_tool_rejected", fmt.Sprintf("The connected service returned HTTP %d.", remote.StatusCode))
	}
	var apiErr *httpx.Error
	if errors.As(err, &apiErr) {
		return err
	}
	// Protocol messages omit response contents and credential-bearing URLs.
	return httpx.NewError(422, "external_tool_failed", strings.TrimSpace(err.Error()))
}
