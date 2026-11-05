package webhook

import (
	"bytes"
	"context"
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
)

type Credential struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

// Webhook URLs are bearer credentials. Limit them to public HTTPS endpoints
// and reject redirects, DNS rebinding and private IPs at connection time.
func ValidURL(raw string) bool {
	if len(raw) > 2048 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port != 443 {
			return false
		}
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".test") || strings.HasSuffix(host, ".invalid") ||
		strings.HasSuffix(host, ".onion") || !strings.Contains(host, ".") {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return PublicIP(ip)
	}
	return true
}

var blockedWebhookNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001:db8::/32"),
}

func PublicIP(ip netip.Addr) bool {
	if !ip.IsValid() || ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, network := range blockedWebhookNetworks {
		if network.Contains(ip) {
			return false
		}
	}
	return true
}

func ValidHeaders(headers map[string]string) bool {
	if len(headers) > 20 {
		return false
	}
	total := 0
	for key, value := range headers {
		total += len(key) + len(value)
		if total > 4096 || key == "" || len(key) > 100 || len(value) > 1024 ||
			strings.ContainsAny(value, "\r\n\x00") {
			return false
		}
		for i := 0; i < len(key); i++ {
			ch := key[i]
			if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') ||
				strings.ContainsRune("!#$%&'*+-.^_`|~", rune(ch))) {
				return false
			}
		}
		switch strings.ToLower(key) {
		case "host", "content-type", "content-length", "connection", "transfer-encoding", "proxy-authorization", "proxy-connection", "upgrade", "te", "trailer", "accept-encoding":
			return false
		}
	}
	return true
}

func UpdateCredential(credential *Credential, newURL string, headers *map[string]string) error {
	if newURL != "" {
		if credential.URL != "" && newURL != credential.URL && headers == nil && len(credential.Headers) > 0 {
			return errors.New("changing the URL requires explicitly setting or clearing existing headers")
		}
		credential.URL = newURL
	}
	if headers != nil {
		credential.Headers = *headers
	}
	return nil
}

// DNS resolution is pinned to the dial attempt; no system proxy or redirect can
// bypass the public-IP check. TLS still authenticates the original hostname.
func NewClient() *http.Client {
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != "443" {
			return nil, errors.New("invalid webhook destination")
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("webhook DNS lookup failed")
		}
		for _, ip := range ips {
			if !PublicIP(ip) {
				return nil, errors.New("webhook destination is not public")
			}
		}
		var dialer net.Dialer
		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}}
	return &http.Client{Timeout: 10 * time.Second, Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// Payload is the channel's own wire format. Callers pass a title and the text;
// the event that produced them belongs to the caller, not to the connector.
type Payload struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

func Send(ctx context.Context, client *http.Client, credential Credential, payload Payload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, credential.URL, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid custom webhook request")
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range credential.Headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("custom webhook request failed")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("custom webhook HTTP %d", resp.StatusCode)
	}
	return nil
}
