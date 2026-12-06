// Package protocol implements the transport and wire adapters for registered external operations.
package protocol

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/connectors/webhook"
	"github.com/facetivo/facetivo/server/internal/business/externals/credential"
)

const (
	maxResponse = 1 << 20
	maxInput    = 128 << 10
	maxOps      = 250
	flowTimeout = 45 * time.Second
)

var (
	ErrDestination  = errors.New("external endpoint is outside the configured network policy")
	ErrResponseSize = errors.New("external response exceeds the size limit")
	metadataAddress = netip.MustParseAddr("100.100.100.200")
	errRequest      = errors.New("external request could not be completed")
	errRequestEnd   = errors.New("external request was cancelled or did not finish in time")
	errResponseRead = errors.New("external response could not be read")
)

// Auth is resolved on the server. None of these values belongs to an operation or its arguments.
type Auth struct {
	Basic              bool
	Username, Password string
	BearerToken        string
	Certificate        *tls.Certificate
	RootCAs            *x509.CertPool
}

// Client allows public HTTPS on port 443, plus exact deployment-approved HTTPS hosts and ports.
// Hostnames are rechecked at dial time and the request connects to the vetted IP, with TLS SNI
// and certificate verification still using the configured hostname.
type Client struct {
	allowed map[string]bool
	resolve func(context.Context, string, string) ([]netip.Addr, error)
}

func NewClient(privateAllowlist []string) (*Client, error) {
	c := &Client{allowed: make(map[string]bool), resolve: net.DefaultResolver.LookupNetIP}
	for _, entry := range privateAllowlist {
		raw := strings.TrimSpace(entry)
		if raw == "" {
			continue
		}
		u, err := url.Parse("https://" + raw)
		if err != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return nil, errors.New("external private allowlist requires exact hosts or hosts with ports")
		}
		host, port, err := endpointParts(u)
		if err != nil || strings.ContainsAny(host, "*%") {
			return nil, errors.New("external private allowlist requires exact hosts or hosts with ports")
		}
		c.allowed[net.JoinHostPort(host, port)] = true
	}
	return c, nil
}

func endpointParts(u *url.URL) (host, port string, err error) {
	if u == nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Fragment != "" || strings.Contains(u.Host, "@") {
		return "", "", ErrDestination
	}
	host = strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || strings.ContainsAny(host, "%*/\\") {
		return "", "", ErrDestination
	}
	port = u.Port()
	if port == "" {
		if strings.HasSuffix(u.Host, ":") {
			return "", "", ErrDestination
		}
		port = "443"
	}
	value, err := strconv.Atoi(port)
	if err != nil || value < 1 || value > 65535 || strconv.Itoa(value) != port {
		return "", "", ErrDestination
	}
	return host, port, nil
}

func (c *Client) checkURL(u *url.URL) error {
	host, port, err := endpointParts(u)
	if err != nil {
		return err
	}
	if c.allowed[net.JoinHostPort(host, port)] {
		return nil
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if port == "443" && webhook.PublicIP(ip) {
			return nil
		}
		return ErrDestination
	}
	if port != "443" || !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".onion") {
		return ErrDestination
	}
	return nil
}

func (c *Client) ValidateURL(raw string) error {
	if len(raw) > 4096 {
		return ErrDestination
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ErrDestination
	}
	return c.checkURL(u)
}

func (c *Client) dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, ErrDestination
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	private := c.allowed[net.JoinHostPort(host, port)]
	ip, err := netip.ParseAddr(host)
	addrs := []netip.Addr{ip}
	if err != nil {
		addrs, err = c.resolve(ctx, "ip", host)
		if err != nil || len(addrs) == 0 {
			return nil, errors.New("external endpoint DNS lookup failed")
		}
	}
	for _, ip := range addrs {
		ip = ip.Unmap()
		if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip == metadataAddress || (!private && !webhook.PublicIP(ip)) {
			return nil, ErrDestination
		}
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	for _, ip := range addrs {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, errors.New("external endpoint could not be reached")
}

// HTTPClient exposes the same policy for OAuth discovery and exchanges. Supply credentials only
// from the stored connection, and use a separate uncredentialed client for public discovery.
func (c *Client) HTTPClient(auth Auth) *http.Client {
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: auth.RootCAs}
	if auth.Certificate != nil {
		tlsConfig.Certificates = []tls.Certificate{*auth.Certificate}
	}
	transport := &http.Transport{
		DialContext: c.dial, TLSClientConfig: tlsConfig, DisableKeepAlives: true,
		TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 15 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return &http.Client{
		Transport: guardedTransport{client: c, transport: transport, auth: auth}, Timeout: 25 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type guardedTransport struct {
	client    *Client
	transport *http.Transport
	auth      Auth
}

func (g guardedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := g.client.checkURL(req.URL); err != nil {
		return nil, err
	}
	if req.Host != "" && req.Host != req.URL.Host {
		return nil, ErrDestination
	}
	if req.ContentLength > maxInput {
		return nil, errors.New("external request exceeds the size limit")
	}
	if g.auth.Basic && g.auth.BearerToken != "" {
		return nil, errors.New("choose one external HTTP authorization scheme")
	}
	if g.auth.Basic || g.auth.BearerToken != "" {
		req = req.Clone(req.Context())
		var err error
		if g.auth.Basic {
			err = credential.ApplyBasic(req, g.auth.Username, g.auth.Password)
		} else {
			err = credential.ApplyBearer(req, g.auth.BearerToken)
		}
		if err != nil {
			return nil, err
		}
	}
	res, err := g.transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	res.Body = &boundedBody{ReadCloser: res.Body, remaining: maxResponse}
	return res, nil
}

type boundedBody struct {
	io.ReadCloser
	remaining int
}

func (b *boundedBody) Read(p []byte) (int, error) {
	if b.remaining < 0 {
		return 0, ErrResponseSize
	}
	if len(p) > b.remaining+1 {
		p = p[:b.remaining+1]
	}
	n, err := b.ReadCloser.Read(p)
	if n > b.remaining {
		kept := b.remaining
		b.remaining = -1
		return kept, ErrResponseSize
	}
	b.remaining -= n
	if err != nil && err != io.EOF {
		switch {
		case errors.Is(err, ErrResponseSize):
			err = ErrResponseSize
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			err = errRequestEnd
		default:
			err = errResponseRead
		}
	}
	return n, err
}

func (c *Client) Do(req *http.Request, auth Auth) (*http.Response, error) {
	res, err := c.HTTPClient(auth).Do(req)
	if err != nil {
		// net/http wraps request errors with the URL, including any path or query values.
		// Expose known error categories, never the wrapped transport details.
		switch {
		case errors.Is(err, ErrDestination):
			return nil, ErrDestination
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			return nil, errRequestEnd
		default:
			return nil, errRequest
		}
	}
	return res, nil
}

// HTTPError supplies the trusted caller the upstream status and optional authentication challenge.
// Error deliberately omits upstream headers, body and URL.
type HTTPError struct {
	StatusCode      int
	WWWAuthenticate string
	BeforeOperation bool
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("external endpoint returned HTTP %d", e.StatusCode)
}

func checkStatus(res *http.Response) error {
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return nil
	}
	challenge := ""
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		challenge = strings.Join(res.Header.Values("WWW-Authenticate"), ", ")
		if len(challenge) > 4096 {
			challenge = ""
		}
	}
	return &HTTPError{StatusCode: res.StatusCode, WWWAuthenticate: challenge}
}

func jsonObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(raw) > maxInput {
		return nil, errors.New("operation arguments exceed the size limit")
	}
	var object map[string]json.RawMessage
	if len(raw) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, errors.New("operation arguments must be a JSON object")
	}
	return object, nil
}
