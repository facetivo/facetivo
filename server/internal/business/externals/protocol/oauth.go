package protocol

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

type OAuthMetadata struct {
	Resource                 string   `json:"resource"`
	Issuer                   string   `json:"issuer"`
	AuthorizationURL         string   `json:"authorizationUrl"`
	TokenURL                 string   `json:"tokenUrl"`
	Scopes                   []string `json:"scopes,omitempty"`
	TokenEndpointAuthMethods []string `json:"tokenEndpointAuthMethods,omitempty"`
}

// DiscoverOAuth resolves the resource and issuer advertised by an MCP endpoint. Deployments with
// multiple issuers can configure one explicitly. No client credentials are used for discovery.
func (c *Client) DiscoverOAuth(ctx context.Context, endpoint string, challenge *HTTPError, roots ...*x509.CertPool) (OAuthMetadata, error) {
	ctx, cancel := context.WithTimeout(ctx, flowTimeout)
	defer cancel()
	var trust Auth
	if len(roots) > 0 {
		trust.RootCAs = roots[0]
	}
	if err := c.ValidateURL(endpoint); err != nil {
		return OAuthMetadata{}, err
	}
	resource, err := canonicalResource(endpoint)
	if err != nil {
		return OAuthMetadata{}, err
	}
	if challenge == nil {
		probe, probeErr := c.openMCP(ctx, endpoint, trust)
		if probe != nil {
			probe.close(ctx)
		}
		_ = errors.As(probeErr, &challenge)
	}
	var header string
	if challenge != nil && (challenge.StatusCode == http.StatusUnauthorized || challenge.StatusCode == http.StatusForbidden) {
		header = challenge.WWWAuthenticate
	}
	values := bearerAttributes(header)
	resourceInfo, err := c.readResourceMetadata(ctx, resource, values["resource_metadata"], trust)
	if err != nil {
		return OAuthMetadata{}, err
	}
	issuer, err := c.readIssuerMetadata(ctx, resourceInfo.AuthorizationServers[0], trust)
	if err != nil {
		return OAuthMetadata{}, err
	}
	scopes := strings.Fields(values["scope"])
	if len(scopes) == 0 {
		scopes = resourceInfo.ScopesSupported
	}
	return OAuthMetadata{Resource: resourceInfo.Resource, Issuer: issuer.Issuer, AuthorizationURL: issuer.AuthorizationEndpoint,
		TokenURL: issuer.TokenEndpoint, Scopes: scopes, TokenEndpointAuthMethods: issuer.TokenEndpointAuthMethods}, nil
}

type protectedResourceMetadata struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
	ScopesSupported      []string `json:"scopes_supported"`
}

func (c *Client) readResourceMetadata(ctx context.Context, resource *url.URL, advertised string, trust Auth) (protectedResourceMetadata, error) {
	expected := resource.String()
	if advertised != "" {
		// Only the protected resource's origin can advertise a metadata endpoint for its own
		// audience. The authorization server itself may be another HTTPS origin.
		if !sameOrigin(advertised, expected) {
			return protectedResourceMetadata{}, errors.New("MCP resource metadata must be served from the configured endpoint's origin")
		}
		return c.fetchResourceMetadata(ctx, advertised, expected, trust)
	}
	start := prefixedWellKnown(resource, "oauth-protected-resource")
	metadata, err := c.fetchResourceMetadata(ctx, start, expected, trust)
	if err == nil || resource.Path == "" || !metadataAbsent(err) {
		return metadata, err
	}
	origin := *resource
	origin.Path, origin.RawPath = "", ""
	return c.fetchResourceMetadata(ctx, prefixedWellKnown(&origin, "oauth-protected-resource"), origin.String(), trust)
}

func (c *Client) fetchResourceMetadata(ctx context.Context, address, expected string, trust Auth) (protectedResourceMetadata, error) {
	var metadata protectedResourceMetadata
	if err := c.readMetadata(ctx, address, &metadata, trust); err != nil {
		return metadata, err
	}
	canonical, err := canonicalResource(metadata.Resource)
	if err != nil || canonical.String() != expected || len(metadata.AuthorizationServers) != 1 {
		return metadata, errors.New("MCP metadata must identify the configured resource and one authorization server")
	}
	metadata.Resource = canonical.String()
	return metadata, nil
}

type authorizationServerMetadata struct {
	Issuer                   string   `json:"issuer"`
	AuthorizationEndpoint    string   `json:"authorization_endpoint"`
	TokenEndpoint            string   `json:"token_endpoint"`
	PKCEMethods              []string `json:"code_challenge_methods_supported"`
	TokenEndpointAuthMethods []string `json:"token_endpoint_auth_methods_supported"`
}

func (c *Client) readIssuerMetadata(ctx context.Context, issuer string, trust Auth) (authorizationServerMetadata, error) {
	var metadata authorizationServerMetadata
	if err := c.ValidateURL(issuer); err != nil {
		return metadata, err
	}
	base, err := url.Parse(issuer)
	if err != nil || base.RawQuery != "" || base.ForceQuery {
		return metadata, errors.New("OAuth issuer URL is invalid")
	}
	addresses := []string{prefixedWellKnown(base, "oauth-authorization-server"), prefixedWellKnown(base, "openid-configuration")}
	if base.Path != "" && base.Path != "/" {
		appended := *base
		appended.RawPath = strings.TrimRight(base.EscapedPath(), "/") + "/.well-known/openid-configuration"
		appended.Path, _ = url.PathUnescape(appended.RawPath)
		addresses = append(addresses, appended.String())
	}
	for _, address := range addresses {
		if err := c.readMetadata(ctx, address, &metadata, trust); err != nil {
			if metadataAbsent(err) {
				continue
			}
			return metadata, err
		}
		if metadata.Issuer != issuer || c.ValidateURL(metadata.AuthorizationEndpoint) != nil || c.ValidateURL(metadata.TokenEndpoint) != nil ||
			!slices.Contains(metadata.PKCEMethods, "S256") {
			return metadata, errors.New("OAuth issuer metadata must match the issuer, use HTTPS and support PKCE S256")
		}
		if !sameOrigin(issuer, metadata.AuthorizationEndpoint) || !sameOrigin(issuer, metadata.TokenEndpoint) {
			return metadata, errors.New("configure OAuth endpoints explicitly when they use a different origin from the issuer")
		}
		return metadata, nil
	}
	return metadata, errors.New("authorization server metadata is unavailable")
}

func (c *Client) readMetadata(ctx context.Context, address string, dst any, trust Auth) error {
	if err := c.ValidateURL(address); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return errors.New("external metadata URL is invalid")
	}
	req.Header.Set("Accept", "application/json")
	res, err := c.Do(req, trust)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := checkStatus(res); err != nil {
		return err
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return errors.New("external metadata is not valid JSON")
	}
	return nil
}

func metadataAbsent(err error) bool {
	var status *HTTPError
	return errors.As(err, &status) && (status.StatusCode == http.StatusNotFound || status.StatusCode == http.StatusMethodNotAllowed)
}

func canonicalResource(value string) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.RawQuery != "" || parsed.ForceQuery {
		return nil, errors.New("OAuth resource URL is invalid")
	}
	host, port, err := endpointParts(parsed)
	if err != nil {
		return nil, errors.New("OAuth resource URL is invalid")
	}
	parsed.Host = net.JoinHostPort(host, port)
	if port == "443" {
		parsed.Host = strings.TrimSuffix(parsed.Host, ":443")
	}
	if parsed.Path == "/" {
		parsed.Path, parsed.RawPath = "", ""
	}
	return parsed, nil
}

func sameOrigin(first, second string) bool {
	left, leftErr := url.Parse(first)
	right, rightErr := url.Parse(second)
	if leftErr != nil || rightErr != nil {
		return false
	}
	leftHost, leftPort, leftErr := endpointParts(left)
	rightHost, rightPort, rightErr := endpointParts(right)
	return leftErr == nil && rightErr == nil && leftHost == rightHost && leftPort == rightPort
}

func prefixedWellKnown(base *url.URL, document string) string {
	address := *base
	address.RawPath = "/.well-known/" + document + base.EscapedPath()
	address.RawPath = strings.TrimSuffix(address.RawPath, "/")
	address.Path, _ = url.PathUnescape(address.RawPath)
	return address.String()
}

// Challenges can contain multiple schemes and quoted parameter values with commas.
func bearerAttributes(header string) map[string]string {
	attributes := make(map[string]string)
	if len(header) > 4096 {
		return attributes
	}
	var bearer, quoted, escaped bool
	start := 0
	for index := 0; index <= len(header); index++ {
		if index < len(header) {
			switch {
			case escaped:
				escaped = false
				continue
			case quoted && header[index] == '\\':
				escaped = true
				continue
			case header[index] == '"':
				quoted = !quoted
				continue
			case quoted || header[index] != ',':
				continue
			}
		}
		piece := strings.TrimSpace(header[start:index])
		start = index + 1
		nameEnd := strings.IndexAny(piece, " =\t")
		if nameEnd < 0 {
			bearer = strings.EqualFold(piece, "Bearer")
			continue
		}
		if rest := strings.TrimSpace(piece[nameEnd:]); !strings.HasPrefix(rest, "=") {
			bearer = strings.EqualFold(piece[:nameEnd], "Bearer")
			piece = rest
		}
		if !bearer {
			continue
		}
		key, value, found := strings.Cut(piece, "=")
		if found {
			key = strings.ToLower(strings.TrimSpace(key))
			value = strings.TrimSpace(value)
			if strings.HasPrefix(value, `"`) {
				var decoded string
				if err := json.Unmarshal([]byte(value), &decoded); err != nil {
					continue
				}
				value = decoded
			}
			attributes[key] = value
		}
	}
	return attributes
}
