package externals

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/facetivo/facetivo/server/internal/business/externals/credential"
	"github.com/facetivo/facetivo/server/internal/business/externals/protocol"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const (
	openAPI = "openapi"
	mcp     = "mcp"

	noAuth   = "none"
	basic    = "basic"
	bearer   = "bearer"
	oauth    = "oauth"
	mtls     = "mtls"
	workload = "workload"

	maxSpecBytes       = 768 * 1024
	maxConnectionTools = 250
)

type Auth struct {
	Mode             string   `json:"mode"`
	Username         string   `json:"username,omitempty"`
	AuthorizationURL string   `json:"authorizationUrl,omitempty"`
	TokenURL         string   `json:"tokenUrl,omitempty"`
	ClientID         string   `json:"clientId,omitempty"`
	ClientAuthMethod string   `json:"clientAuthMethod,omitempty"`
	Scopes           []string `json:"scopes,omitempty"`
	WorkloadIdentity string   `json:"workloadIdentity,omitempty"`
	Resource         string   `json:"resource,omitempty"`
	Issuer           string   `json:"issuer,omitempty"`
}

type Secret struct {
	Password      string `json:"password,omitempty"`
	Token         string `json:"token,omitempty"`
	ClientSecret  string `json:"clientSecret,omitempty"`
	Certificate   string `json:"certificate,omitempty"`
	PrivateKey    string `json:"privateKey,omitempty"`
	CACertificate string `json:"caCertificate,omitempty"`
}

type Input struct {
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`
	Endpoint   string  `json:"endpoint"`
	Auth       Auth    `json:"auth"`
	Credential *Secret `json:"credential,omitempty"`
	Spec       *string `json:"spec,omitempty"`
	Version    int64   `json:"version"`
}

type Operation struct {
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	ToolName        string              `json:"toolName"`
	Description     string              `json:"description"`
	Method          string              `json:"method,omitempty"`
	Path            string              `json:"path,omitempty"`
	Enabled         bool                `json:"enabled"`
	InteractiveOnly bool                `json:"interactiveOnly"`
	Supported       bool                `json:"supported"`
	Definition      *protocol.Operation `json:"definition,omitempty"`
}

type Connection struct {
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	Kind          string      `json:"kind"`
	Endpoint      string      `json:"endpoint"`
	Auth          Auth        `json:"auth"`
	HasCredential bool        `json:"hasCredential"`
	HasSpec       bool        `json:"hasSpec"`
	CallbackURL   string      `json:"callbackUrl,omitempty"`
	Version       int64       `json:"version"`
	Operations    []Operation `json:"operations"`

	ownerID     string
	groupID     string
	spec        string
	sealed      []byte
	authVersion int64
}

type ToolChoice struct {
	ToolName        string `json:"toolName"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	ConnectionName  string `json:"connectionName"`
	InteractiveOnly bool   `json:"interactiveOnly"`
}

type Identity struct {
	ID     string                    `json:"id"`
	Name   string                    `json:"name"`
	Source credential.WorkloadSource `json:"source"`
	Groups []string                  `json:"groups,omitempty"`
	Users  []string                  `json:"users,omitempty"`
}

func fail(field, message string) error {
	return httpx.ValidationError(map[string]string{field: message})
}

func validateSecret(auth Auth, got Secret) error {
	switch auth.Mode {
	case noAuth, workload:
		if got != (Secret{}) {
			return fail("credential", "This authentication method uses a deployment identity or needs no credential.")
		}
	case basic:
		if got.Password == "" || credential.ValidateBasic(auth.Username, got.Password) != nil {
			return fail("credential.password", "Enter a username and password for HTTP Basic authentication.")
		}
	case bearer:
		if err := credential.ValidateBearer(got.Token); err != nil {
			return fail("credential.token", "Enter a valid Bearer token.")
		}
	case mtls:
		if err := credential.ValidateMTLS(got.Certificate, got.PrivateKey, got.CACertificate); err != nil {
			return fail("credential.certificate", err.Error())
		}
	case oauth:
		if auth.ClientAuthMethod != "" && auth.ClientAuthMethod != "none" && got.ClientSecret == "" {
			return fail("credential.clientSecret", "Enter the OAuth client secret, or select public client authentication.")
		}
	}
	return nil
}

func requireVersion(version int64) error {
	if version < 1 {
		return fail("version", "Reload the connection before editing it.")
	}
	return nil
}

func versionQuery(value string) (int64, error) {
	version, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fail("version", "Reload the connection before editing it.")
	}
	return version, requireVersion(version)
}

func readJSON[T any](raw []byte) (T, error) {
	var value T
	err := json.Unmarshal(raw, &value)
	return value, err
}

func jsonBytes(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode external tool configuration: %w", err)
	}
	return raw, nil
}
