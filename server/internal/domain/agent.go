package domain

import "time"

// Agent is a conversation whose settings somebody saved. It is configuration rather than
// execution: starting a thread from one copies these fields into the conversation and records
// where they came from, so the run path stays the one `docs/run.md` describes.
//
// The set is deliberately a conversation's own columns plus the two a thread does not have — a
// name and a tool allowlist. An agent that could say something a conversation cannot would be a
// second run path, and the second path is where the two drift.
type Agent struct {
	ID          string `json:"id"`
	OwnerID     string `json:"ownerId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Icon names a glyph rather than being one: what a bot looks like is the page's business, and
	// a build with a different set of pictures draws the same agent.
	Icon            string          `json:"icon"`
	Provider        string          `json:"providerId"`
	ModelID         string          `json:"modelId"`
	ContextWindow   int             `json:"contextWindow"`
	ReasoningEffort ReasoningEffort `json:"reasoningEffort"`
	SystemPrompt    string          `json:"systemPrompt"`
	// Tools is an allowlist over the registry. Nil means every tool the run could reach anyway,
	// which is the default; an empty list means none. The two are different answers — "I did not
	// narrow anything" and "I narrowed it to nothing" — so the field is not `omitempty`.
	Tools []string `json:"tools"`
	// Asks is whether a run may stop and ask a person. An interactive conversation honours it; an
	// unattended one removes the tool regardless, because nobody is there to answer.
	Asks bool `json:"asks"`
	// Starters are up to four things this agent is good at starting with, shown on a blank thread.
	Starters []string `json:"starters"`

	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
