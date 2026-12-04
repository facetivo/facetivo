package im

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/business/connectors/webhook"
)

const wecomWebhookHost = "qyapi.weixin.qq.com"

// A Webhook URL is a bearer credential. Restrict it to WeCom's HTTPS endpoint
// to prevent SSRF, credentials in redirects, and storing arbitrary URLs.
func ValidWecomWebhookURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != wecomWebhookHost || u.User != nil ||
		u.Path != "/cgi-bin/webhook/send" || u.RawPath != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	values, err := url.ParseQuery(u.RawQuery)
	return err == nil && len(values) == 1 && len(values["key"]) == 1 &&
		len(values.Get("key")) >= 8 && len(values.Get("key")) <= 256
}

// SplitWecomPush keeps a long answer inside WeCom's 4000-byte limit without
// cutting a UTF-8 rune in half.
func SplitWecomPush(text string) []string {
	const maxBytes = 4000
	parts := make([]string, 0, 1+len(text)/maxBytes)
	for len(text) > maxBytes {
		end := maxBytes
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		parts = append(parts, text[:end])
		text = text[end:]
	}
	return append(parts, text)
}

// Caller supplies only a validated WeCom endpoint. Never return a raw HTTP
// error or response body: either may contain the webhook key.
func SendWebhookRequest(ctx context.Context, client *http.Client, endpoint, content string) error {
	body, err := json.Marshal(map[string]any{"msgtype": "markdown", "markdown": map[string]string{"content": content}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid WeCom message push request")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := webhook.Post(client, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return webhook.StatusError(resp.StatusCode)
	}
	var result struct {
		ErrCode *int `json:"errcode"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result); err != nil || result.ErrCode == nil {
		return webhook.ErrUnconfirmed
	}
	if *result.ErrCode != 0 {
		return webhook.Rejection(fmt.Sprintf("WeCom rejected the message (error %d).", *result.ErrCode))
	}
	return nil
}
