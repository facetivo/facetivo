package messagepush

import (
	"context"
	"errors"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// Queue is the part of this package a tool needs: enqueue one message and let the worker send it.
type Queue interface {
	Push(ctx context.Context, in PushInput) error
}

// ToolProvider offers channel_send to a run. Which channels it can use is decided by the bindings
// on the conversation, not by the model and not by a task-level address.
type ToolProvider struct {
	threads    *conversations.Service
	connectors *connectors.Repo
	queue      Queue
}

func NewToolProvider(threads *conversations.Service, connectorRepo *connectors.Repo) *ToolProvider {
	return &ToolProvider{threads: threads, connectors: connectorRepo}
}

func (p *ToolProvider) SetQueue(queue Queue) { p.queue = queue }

func (p *ToolProvider) Name() string { return "channels" }

func (p *ToolProvider) Instructions() string {
	return `## Channels

A channel is a way this conversation can send a message. Each bound channel has a condition that
says when it is the right one. Call ` + "`channel_send`" + ` only when that condition applies or the person
explicitly asks you to send something. Name the channel by the id shown in the Channels section;
never invent one, and never send every answer by default. The platform owns the credential and the
destination; you provide the text and an optional title.`
}

func (p *ToolProvider) Tools() []tooling.Tool {
	return []tooling.Tool{tooling.Define("channel_send",
		"Send a message through one of the channels bound to this conversation. The channel and its "+
			"condition are listed in the Channels section. The message is queued; the worker delivers it.",
		p.send, tooling.Appearance{Icon: "connector", Summary: []string{"channelId", "content"}})}
}

type sendIn struct {
	ChannelID string `json:"channelId" desc:"The id of the bound channel to send through, from the Channels section. Omit it only when exactly one channel is bound."`
	Title     string `json:"title,omitempty" desc:"A short heading for the message."`
	Content   string `json:"content" desc:"The text to send. Keep it to what the reader needs; do not paste the whole transcript."`
}

func (p *ToolProvider) send(ctx context.Context, in sendIn) (any, error) {
	rt, ok := tooling.RuntimeFrom(ctx)
	if !ok || rt.ConversationID == "" {
		return nil, errors.New("channel_send only works inside a conversation run")
	}
	if p.queue == nil {
		return nil, errors.New("message delivery is not available in this build")
	}
	if strings.TrimSpace(in.Content) == "" {
		return nil, errors.New("write the message before sending it")
	}
	channel, err := p.channel(ctx, rt, in.ChannelID)
	if err != nil {
		return nil, err
	}
	connector, err := p.connectors.Connector(ctx, channel.ChannelID, rt.Actor.ID)
	if err != nil {
		return nil, errors.New("the channel for this binding is not available")
	}
	if !connector.Enabled {
		return nil, errors.New("the channel for this binding is disabled")
	}
	id := rt.CallID
	if id == "" {
		id = platformdb.NewID()
	}
	if err := p.queue.Push(ctx, PushInput{
		ID: id, ConnectorID: channel.ChannelID, Title: strings.TrimSpace(in.Title),
		Content: in.Content, ChatType: channel.ChatType, ChatID: channel.ChatID,
	}); err != nil {
		return nil, err
	}
	return map[string]any{"queued": true, "deliveryId": id, "channelId": channel.ID}, nil
}

func (p *ToolProvider) channel(ctx context.Context, rt tooling.Runtime, id string) (*domain.ConversationChannel, error) {
	items, err := p.threads.Channels(ctx, rt.Actor, rt.ConversationID)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("no channel is bound to this conversation")
	}
	wanted := strings.TrimSpace(id)
	if wanted == "" {
		if len(items) == 1 {
			return &items[0], nil
		}
		names := make([]string, 0, len(items))
		for _, item := range items {
			names = append(names, item.ID)
		}
		return nil, errors.New("name the channel id: " + strings.Join(names, ", "))
	}
	for index := range items {
		if items[index].ID == wanted {
			return &items[index], nil
		}
	}
	return nil, errors.New("no channel with id " + wanted + " is bound to this conversation")
}
