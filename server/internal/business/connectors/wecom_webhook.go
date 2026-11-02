package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

const wecomWebhookHost = "qyapi.weixin.qq.com"

// A Webhook URL is a bearer credential. Restrict it to WeCom's HTTPS endpoint
// to prevent SSRF, credentials in redirects, and storing arbitrary URLs.
func validWecomWebhookURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != wecomWebhookHost || u.User != nil ||
		u.Path != "/cgi-bin/webhook/send" || u.RawPath != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	values, err := url.ParseQuery(u.RawQuery)
	return err == nil && len(values) == 1 && len(values["key"]) == 1 &&
		len(values.Get("key")) >= 8 && len(values.Get("key")) <= 256
}

func (s *IMConnectorService) saveWebhook(ctx context.Context, actor *domain.User, prev *domain.IMConnector, in IMConnectorInput) (*domain.IMConnector, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.WebhookURL = strings.TrimSpace(in.WebhookURL)
	fields := map[string]string{}
	if in.Name == "" || len(in.Name) > 120 {
		fields["name"] = "Enter a connection name (up to 120 characters)."
	}
	if in.WebhookURL == "" && prev == nil {
		fields["webhookUrl"] = "Enter the WeCom group message push URL."
	} else if in.WebhookURL != "" && !validWecomWebhookURL(in.WebhookURL) {
		fields["webhookUrl"] = "Enter an HTTPS WeCom webhook/send URL containing only its key."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	var sealed []byte
	if in.WebhookURL != "" {
		var err error
		sealed, err = s.cipher.Seal([]byte(in.WebhookURL))
		if err != nil {
			return nil, err
		}
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	c := domain.IMConnector{
		ID: "", OwnerID: actor.ID, Kind: "wecom_webhook", Name: in.Name,
		SecretHint: "configured", AllowedUsers: []string{}, AllowedChats: []string{}, Enabled: enabled,
	}
	if prev != nil {
		c.ID = prev.ID
	} else {
		c.ID = uuid.NewString()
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

// The webhook accepts only outbound requests. A database lease ensures one
// delivery worker per connector across API replicas; run claims survive restarts.
func (s *IMConnectorService) deliverWebhook(ctx context.Context, c domain.IMConnector, endpoint string) {
	if !validWecomWebhookURL(endpoint) {
		slog.Error("invalid saved WeCom webhook", "connector_id", c.ID)
		return
	}
	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	ticker := time.NewTicker(4 * time.Second) // at most 15/minute (WeCom limit: 20/minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		delivery, err := s.store.ClaimDelivery(ctx, c.ID)
		if err != nil {
			slog.Warn("claim WeCom message push", "connector_id", c.ID, "error", err)
			continue
		}
		if delivery == nil {
			continue
		}
		content := limitWecomPush(fmt.Sprintf("**%s**\n\n%s", delivery.TaskName, delivery.Content))
		err = sendWebhookRequest(ctx, client, endpoint, content)
		finishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err == nil {
			if recordErr := s.store.FinishDelivery(finishCtx, delivery.RunID, delivery.Attempt); recordErr != nil {
				slog.Error("finish WeCom message push", "run_id", delivery.RunID, "error", recordErr)
			}
		} else {
			if recordErr := s.store.FailDelivery(finishCtx, delivery.RunID, delivery.Attempt, err.Error()); recordErr != nil {
				slog.Error("record WeCom message push failure", "run_id", delivery.RunID, "error", recordErr)
			}
			slog.Warn("WeCom message push failed", "run_id", delivery.RunID, "error", err)
		}
		cancel()
	}
}

// Caller supplies only a validated WeCom endpoint. Never return a raw HTTP
// error or response body: either may contain the webhook key.
func sendWebhookRequest(ctx context.Context, client *http.Client, endpoint, content string) error {
	body, err := json.Marshal(map[string]any{"msgtype": "markdown", "markdown": map[string]string{"content": content}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid WeCom message push request")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("WeCom message push request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("WeCom message push HTTP %d", resp.StatusCode)
	}
	var result struct {
		ErrCode *int `json:"errcode"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result); err != nil || result.ErrCode == nil {
		return errors.New("invalid WeCom message push response")
	}
	if *result.ErrCode != 0 {
		return fmt.Errorf("WeCom message push error %d", *result.ErrCode)
	}
	return nil
}
