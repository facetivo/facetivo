package domain

import "time"

// ConversationChannel is one way a conversation may send a message. A conversation may have
// several; each carries the condition that tells the agent when that channel is the right one.
// ConnectorID names the channel's credentials and transport; the destination and condition are
// this conversation's own.
type ConversationChannel struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversationId"`
	ChannelID      string    `json:"channelId"`
	ChatType       string    `json:"chatType"`
	ChatID         string    `json:"chatId"`
	Condition      string    `json:"condition"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type ConversationChannelInput struct {
	ChannelID string `json:"channelId"`
	ChatType  string `json:"chatType"`
	ChatID    string `json:"chatId"`
	Condition string `json:"condition"`
}
