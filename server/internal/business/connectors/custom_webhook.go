package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

type customWebhookCredential struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

// Webhook URLs are bearer credentials. Limit them to public HTTPS endpoints
// and reject redirects, DNS rebinding and private IPs at connection time.
func validCustomWebhookURL(raw string) bool {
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
		return publicWebhookIP(ip)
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

func publicWebhookIP(ip netip.Addr) bool {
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

func validCustomWebhookHeaders(headers map[string]string) bool {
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

func updateCustomWebhookCredential(credential *customWebhookCredential, newURL string, headers *map[string]string) error {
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

func (s *IMConnectorService) saveCustomWebhook(ctx context.Context, actor *domain.User, prev *domain.IMConnector, in IMConnectorInput) (*domain.IMConnector, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.WebhookURL = strings.TrimSpace(in.WebhookURL)
	fields := map[string]string{}
	if in.Name == "" || len(in.Name) > 120 {
		fields["name"] = "Enter a connection name (up to 120 characters)."
	}
	if in.WebhookURL != "" && !validCustomWebhookURL(in.WebhookURL) {
		fields["webhookUrl"] = "Enter a public HTTPS URL (port 443 only)."
	}
	if in.Headers != nil && !validCustomWebhookHeaders(*in.Headers) {
		fields["headers"] = "Enter up to 20 valid headers (without Content-Type), at most 4 KB total."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	credential := customWebhookCredential{Headers: map[string]string{}}
	if prev != nil {
		sealed, err := s.store.ConnectorSecret(ctx, prev.ID)
		if err != nil {
			return nil, err
		}
		plaintext, err := s.cipher.Open(sealed)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(plaintext, &credential); err != nil {
			return nil, errors.New("invalid stored webhook configuration")
		}
		for i := range plaintext {
			plaintext[i] = 0
		}
	}
	if err := updateCustomWebhookCredential(&credential, in.WebhookURL, in.Headers); err != nil {
		return nil, httpx.ValidationError(map[string]string{"headers": err.Error()})
	}
	if !validCustomWebhookURL(credential.URL) {
		return nil, httpx.ValidationError(map[string]string{"webhookUrl": "Enter a public HTTPS URL."})
	}
	if !validCustomWebhookHeaders(credential.Headers) {
		return nil, httpx.ValidationError(map[string]string{"headers": "Invalid webhook headers."})
	}
	plaintext, err := json.Marshal(credential)
	if err != nil {
		return nil, err
	}
	sealed, err := s.cipher.Seal(plaintext)
	for i := range plaintext {
		plaintext[i] = 0
	}
	if err != nil {
		return nil, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	c := domain.IMConnector{ID: uuid.NewString(), OwnerID: actor.ID, Kind: "custom_webhook", Name: in.Name,
		SecretHint: "configured", AllowedUsers: []string{}, AllowedChats: []string{}, Enabled: enabled}
	if prev != nil {
		c.ID = prev.ID
	}
	if err := s.store.SaveConnector(ctx, c, sealed); err != nil {
		return nil, err
	}
	if err := s.store.RevokeIMDeliveries(ctx, c.ID); err != nil {
		return nil, err
	}
	s.sync(ctx)
	return s.Get(ctx, actor, c.ID)
}

// DNS resolution is pinned to the dial attempt; no system proxy or redirect can
// bypass the public-IP check. TLS still authenticates the original hostname.
func customWebhookClient() *http.Client {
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
			if !publicWebhookIP(ip) {
				return nil, errors.New("webhook destination is not public")
			}
		}
		var dialer net.Dialer
		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}}
	return &http.Client{Timeout: 10 * time.Second, Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type customWebhookPayload struct {
	Event          string `json:"event"`
	TaskName       string `json:"taskName"`
	RunID          string `json:"runId"`
	ConversationID string `json:"conversationId,omitempty"`
	Result         string `json:"result"`
}

func sendCustomWebhook(ctx context.Context, client *http.Client, credential customWebhookCredential, payload customWebhookPayload) error {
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

func (s *IMConnectorService) deliverCustomWebhook(ctx context.Context, c domain.IMConnector, raw string) {
	var credential customWebhookCredential
	if err := json.Unmarshal([]byte(raw), &credential); err != nil || !validCustomWebhookURL(credential.URL) || !validCustomWebhookHeaders(credential.Headers) {
		slog.Error("invalid saved custom webhook", "connector_id", c.ID)
		return
	}
	client := customWebhookClient()
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		delivery, err := s.store.ClaimDelivery(ctx, c.ID)
		if err != nil {
			slog.Warn("claim custom webhook delivery", "connector_id", c.ID, "error", err)
			continue
		}
		if delivery == nil {
			continue
		}
		payload := customWebhookPayload{Event: "scheduled_task.completed", TaskName: delivery.TaskName,
			RunID: delivery.RunID, ConversationID: delivery.ConversationID, Result: delivery.Content}
		err = sendCustomWebhook(ctx, client, credential, payload)
		finishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err == nil {
			if recordErr := s.store.FinishDelivery(finishCtx, delivery.RunID, delivery.Attempt); recordErr != nil {
				slog.Error("finish custom webhook delivery", "run_id", delivery.RunID, "error", recordErr)
			}
		} else {
			if recordErr := s.store.FailDelivery(finishCtx, delivery.RunID, delivery.Attempt, err.Error()); recordErr != nil {
				slog.Error("record custom webhook failure", "run_id", delivery.RunID, "error", recordErr)
			}
			slog.Warn("custom webhook delivery failed", "run_id", delivery.RunID, "error", err)
		}
		cancel()
	}
}
