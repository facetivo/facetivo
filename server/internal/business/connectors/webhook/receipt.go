package webhook

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
)

var ErrUnconfirmed = errors.New("The receiver did not confirm delivery. The message may already have been sent.")

// Rejection is a safe-to-display failure for which the request was refused or never sent.
type Rejection string

func (e Rejection) Error() string { return string(e) }

// Once a connection is handed to the transport, an error can arrive after the
// receiver has consumed the POST. Never include a credential-bearing URL in an error.
func Post(client *http.Client, req *http.Request) (*http.Response, error) {
	var connected atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
	resp, err := client.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err != nil {
		if connected.Load() {
			return nil, ErrUnconfirmed
		}
		return nil, Rejection("The webhook connection could not be established.")
	}
	return resp, nil
}

func StatusError(status int) error {
	if status >= 400 && status < 500 && status != http.StatusRequestTimeout {
		return Rejection(fmt.Sprintf("The webhook rejected the message (HTTP %d).", status))
	}
	return fmt.Errorf("Webhook HTTP %d: %w", status, ErrUnconfirmed)
}
