package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/google/uuid"
)

type mockMCPChannel struct{ tooling.Tool }

func (mockMCPChannel) DestinationNames() map[string]string {
	return map[string]string{"inbox": "Test inbox"}
}

func TestMCPChannelRetriesUsePersistedReceipt(t *testing.T) {
	svc, _, actor, conversation := serviceTurnFixture(t, "http://127.0.0.1:1")
	ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{Actor: actor, ConversationID: conversation.ID})
	send := func(t *testing.T, tool tooling.Tool, requestID, content string) (any, error) {
		t.Helper()
		args, err := json.Marshal(mcpChannelInput{ChannelID: "inbox", RequestID: requestID, Content: content})
		if err != nil {
			t.Fatal(err)
		}
		return mcpChannelSend(svc, mockMCPChannel{Tool: tool}).Invoke(ctx, args)
	}
	for _, tc := range []struct {
		name    string
		failure *httpx.Error
	}{
		{name: "acknowledged"},
		{name: "unconfirmed", failure: httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryUnconfirmed, "No acknowledgement")},
		{name: "rejected", failure: httpx.NewError(http.StatusConflict, domain.ToolErrorDeliveryRejected, "Rejected")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts := 0
			tool := tooling.Define("channel_send", "Test channel", func(_ context.Context, _ mcpChannelMessage) (any, error) {
				attempts++
				if tc.failure != nil {
					return nil, tc.failure
				}
				return map[string]bool{"delivered": true}, nil
			})
			requestID := uuid.NewString()
			for range 2 {
				result, err := send(t, tool, requestID, "Test message")
				if tc.failure != nil {
					var got *httpx.Error
					if !errors.As(err, &got) || got.Code != tc.failure.Code {
						t.Fatalf("expected receipt code %q, got %v", tc.failure.Code, err)
					}
				} else if receipt, ok := result.(map[string]bool); err != nil || !ok || !receipt["delivered"] {
					t.Fatalf("expected successful delivery, got %v (%v)", result, err)
				}
			}
			if _, err := send(t, tool, requestID, "Changed message"); !errors.Is(err, httpx.ErrConflict) {
				t.Fatalf("expected an idempotency conflict, got %v", err)
			}
			if attempts != 1 {
				t.Fatalf("expected a single underlying send, got %d", attempts)
			}
		})
	}
}
