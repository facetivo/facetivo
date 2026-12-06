package promquery

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

const (
	authNone   = "none"
	authBasic  = "basic"
	authBearer = "bearer"
	authSigV4  = "sigv4"
	awsDefault = "default"
	awsStatic  = "static"
)

type Auth struct {
	Mode        string `json:"mode"`
	Username    string `json:"username,omitempty"`
	Region      string `json:"region,omitempty"`
	Service     string `json:"service,omitempty"`
	Credentials string `json:"credentials,omitempty"`
}

type Credentials struct {
	Password        string `json:"password,omitempty"`
	Token           string `json:"token,omitempty"`
	AccessKeyID     string `json:"accessKeyId,omitempty"`
	SecretAccessKey string `json:"secretAccessKey,omitempty"`
	SessionToken    string `json:"sessionToken,omitempty"`
}

type Connection struct {
	ID            string                   `json:"id"`
	Name          string                   `json:"name"`
	BaseURL       string                   `json:"baseUrl"`
	Auth          Auth                     `json:"auth"`
	Restricted    bool                     `json:"restricted"`
	Grants        []domain.DatasourceGrant `json:"grants"`
	AllowPersonal bool                     `json:"allowPersonal"`
	HasCredential bool                     `json:"hasCredential"`
	Version       int64                    `json:"version"`

	credential []byte
}

type ConnectionInput struct {
	Name          string                   `json:"name"`
	BaseURL       string                   `json:"baseUrl"`
	Auth          Auth                     `json:"auth"`
	Restricted    *bool                    `json:"restricted,omitempty"`
	Grants        []domain.DatasourceGrant `json:"grants,omitempty"`
	GroupIDs      []string                 `json:"groupIds,omitempty"`
	AllowPersonal *bool                    `json:"allowPersonal,omitempty"`
	Credential    *Credentials             `json:"credential,omitempty"`
	Version       int64                    `json:"version,omitempty"`
}

var awsIdentifier = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

func validateConnection(in ConnectionInput, previous Connection) (Connection, error) {
	fields := make(map[string]string)
	item := Connection{Name: strings.TrimSpace(in.Name), Auth: Auth{Mode: in.Auth.Mode}}
	if len(item.Name) == 0 || len(item.Name) > 160 {
		fields["name"] = "Enter a connection name up to 160 bytes."
	}
	base, err := url.Parse(strings.TrimSpace(in.BaseURL))
	switch {
	case err != nil || base.Hostname() == "" || (base.Scheme != "http" && base.Scheme != "https") ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || strings.Contains(in.BaseURL, "#") || len(in.BaseURL) > 2048:
		fields["baseUrl"] = "Enter an HTTP(S) base URL without credentials, a query string, or a fragment."
	case in.Auth.Mode != authNone && base.Scheme != "https":
		fields["baseUrl"] = "Use HTTPS for an authenticated connection."
	default:
		item.BaseURL = strings.TrimRight(base.String(), "/")
	}

	switch in.Auth.Mode {
	case authNone, authBearer:
	case authBasic:
		item.Auth.Username = strings.TrimSpace(in.Auth.Username)
		if item.Auth.Username == "" || strings.Contains(item.Auth.Username, ":") || len(item.Auth.Username) > 256 {
			fields["username"] = "Enter a Basic authentication username without a colon."
		}
	case authSigV4:
		item.Auth.Region = strings.TrimSpace(in.Auth.Region)
		item.Auth.Service = strings.TrimSpace(in.Auth.Service)
		if item.Auth.Service == "" {
			item.Auth.Service = "aps"
		}
		item.Auth.Credentials = in.Auth.Credentials
		if !awsIdentifier.MatchString(item.Auth.Region) {
			fields["region"] = "Enter an AWS region."
		}
		if !awsIdentifier.MatchString(item.Auth.Service) {
			fields["service"] = "Enter a SigV4 signing service."
		}
		switch in.Auth.Credentials {
		case awsDefault:
			if item.BaseURL != "" && !awsManagedEndpoint(base, item.Auth) {
				fields["baseUrl"] = "The server AWS credential chain requires an official AMP or CloudWatch endpoint in the selected region."
			}
		case awsStatic:
		default:
			fields["credentials"] = "Select a source for the AWS credentials."
		}
	default:
		fields["mode"] = "Select a supported authentication method."
	}
	item.Restricted = previous.Restricted
	item.AllowPersonal = previous.AllowPersonal
	item.Grants = previous.Grants
	if in.Restricted != nil {
		item.Restricted = *in.Restricted
	}
	if in.Grants != nil {
		item.Grants = in.Grants
	}
	if in.GroupIDs != nil {
		item.Grants = make([]domain.DatasourceGrant, 0, len(in.GroupIDs))
		for _, id := range in.GroupIDs {
			item.Grants = append(item.Grants, domain.DatasourceGrant{PrincipalType: "group", PrincipalID: id})
		}
	}
	if in.AllowPersonal != nil {
		item.AllowPersonal = *in.AllowPersonal
	}
	if previous.ID == "" && in.Restricted == nil && (in.GroupIDs != nil || in.AllowPersonal != nil || in.Grants != nil) {
		item.Restricted = true
	}
	if len(item.Grants) > 200 {
		fields["grants"] = "Select at most 200 people or teams."
	}
	grants := make([]domain.DatasourceGrant, 0, len(item.Grants))
	for _, grant := range item.Grants {
		id, err := uuid.Parse(grant.PrincipalID)
		if err != nil || grant.PrincipalType != "user" && grant.PrincipalType != "group" {
			fields["grants"] = "Select valid people or teams."
			break
		}
		grants = append(grants, domain.DatasourceGrant{PrincipalType: grant.PrincipalType, PrincipalID: id.String()})
	}
	slices.SortFunc(grants, func(a, b domain.DatasourceGrant) int {
		return strings.Compare(string(a.PrincipalType)+a.PrincipalID, string(b.PrincipalType)+b.PrincipalID)
	})
	item.Grants = slices.Compact(grants)

	if len(fields) > 0 {
		return Connection{}, httpx.ValidationError(fields)
	}
	item.credential = previous.credential
	return item, nil
}

func awsManagedEndpoint(base *url.URL, auth Auth) bool {
	if base.Port() != "" && base.Port() != "443" {
		return false
	}
	var names []string
	switch auth.Service {
	case "aps":
		names = []string{"aps-workspaces", "aps-workspaces-fips"}
	case "monitoring":
		names = []string{"monitoring", "monitoring-fips"}
	}
	for _, name := range names {
		for _, suffix := range []string{"amazonaws.com", "amazonaws.com.cn", "api.aws", "api.amazonwebservices.com.cn"} {
			if strings.EqualFold(base.Hostname(), name+"."+auth.Region+"."+suffix) {
				return true
			}
		}
	}
	return false
}

func (item Connection) needsCredential() bool {
	return item.Auth.Mode == authBasic || item.Auth.Mode == authBearer ||
		item.Auth.Mode == authSigV4 && item.Auth.Credentials == awsStatic
}

func credentialJSON(auth Auth, in Credentials) ([]byte, error) {
	fields := make(map[string]string)
	var out Credentials
	switch auth.Mode {
	case authBasic:
		out.Password = in.Password
		if out.Password == "" {
			fields["password"] = "Enter the password."
		}
	case authBearer:
		out.Token = strings.TrimSpace(in.Token)
		if out.Token == "" || strings.ContainsAny(out.Token, " \t\r\n") {
			fields["token"] = "Enter a bearer token without whitespace."
		}
	case authSigV4:
		out.AccessKeyID = strings.TrimSpace(in.AccessKeyID)
		out.SecretAccessKey = strings.TrimSpace(in.SecretAccessKey)
		out.SessionToken = strings.TrimSpace(in.SessionToken)
		if out.AccessKeyID == "" || strings.ContainsAny(out.AccessKeyID, " \t\r\n,=/") {
			fields["accessKeyId"] = "Enter a valid AWS access key ID."
		}
		if out.SecretAccessKey == "" {
			fields["secretAccessKey"] = "Enter the AWS secret access key."
		}
		if strings.ContainsAny(out.SessionToken, " \t\r\n") {
			fields["sessionToken"] = "Enter an AWS session token without whitespace."
		}
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	return json.Marshal(out)
}
