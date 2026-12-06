package domain

import "time"

// ContentLocales are the interface languages an agent's authored content can be written in. The
// frontend's i18n catalog is the other half of this list; adding a language means adding it in
// both places, which is deliberate: a language the editor cannot show is not a language an author
// can write.
var ContentLocales = []string{"en", "zh"}

// DefaultContentLocale is the language authored content is written in when nobody says otherwise:
// the platform's own interface default, and what the database columns default to.
const DefaultContentLocale = "en"

func IsContentLocale(locale string) bool {
	for _, supported := range ContentLocales {
		if locale == supported {
			return true
		}
	}
	return false
}

// AgentVisibility is who may use an agent beyond its owner, before per-person and per-group
// grants are read. Private means only the owner and the grants; Platform means every active
// account. It is not a role: it is a decision about one agent.
type AgentVisibility string

const (
	AgentPrivate  AgentVisibility = "private"
	AgentPlatform AgentVisibility = "platform"
)

func (v AgentVisibility) Valid() bool {
	return v == AgentPrivate || v == AgentPlatform
}

// AgentAccess is how one reader reached one agent. It is computed, never stored: the same agent
// is Owner to its author, Shared to somebody a grant names, and Platform to everybody else.
type AgentAccess string

const (
	AgentAccessOwner    AgentAccess = "owner"
	AgentAccessShared   AgentAccess = "shared"
	AgentAccessPlatform AgentAccess = "platform"
)

// AgentGrant is one use decision about one agent: this person, or this group, may start a thread
// from it. Name is filled when the grant is read back, so a page draws names rather than uuids.
// A grant is use, never edit; the owner remains the only editor.
type AgentGrant struct {
	PrincipalType PrincipalType `json:"principalType"`
	PrincipalID   string        `json:"principalId"`
	Name          string        `json:"name,omitempty"`
}

// AgentDataScope selects datasets explicitly or by domain. Nil on the agent inherits its group.
type AgentDataScope struct {
	DatasetIDs []string `json:"datasetIds"`
	DomainIDs  []string `json:"domainIds"`
}

// Agent is a conversation whose settings somebody saved. It is configuration rather than
// execution: starting a thread from one copies these fields into the conversation and records
// where they came from, so the run path stays the one `docs/run.md` describes.
//
// The set is deliberately the conversation's own columns plus the decisions a template needs: a
// name, an owner, a tool allowlist, and who may use it. An agent that could say something a
// conversation cannot would be a second run path, and the second path is where the two drift.
type Agent struct {
	ID      string `json:"id"`
	OwnerID string `json:"ownerId"`
	// GroupID is the agent's home; empty is personal.
	GroupID         string `json:"groupId,omitempty"`
	CustomDataScope bool   `json:"customDataScope,omitempty"`
	// Name and Description are keyed by content language. DefaultLocale is one of those languages:
	// it is the reader's fallback, and the value the unique name and a conversation title resolve to
	// when the reader's language has no entry.
	Name          map[string]string `json:"name"`
	Description   map[string]string `json:"description"`
	DefaultLocale string            `json:"defaultLocale"`
	// SystemPrompt is behaviour, not copy: one string shared by every language. The model is asked
	// to answer in the reader's language; it is not a different agent per language.
	SystemPrompt string `json:"systemPrompt"`
	// Icon names a glyph rather than being one: what a bot looks like is the page's business, and
	// a build with a different set of pictures draws the same agent.
	Icon            string          `json:"icon"`
	Provider        string          `json:"providerId"`
	ModelID         string          `json:"modelId"`
	ContextWindow   int             `json:"contextWindow"`
	ReasoningEffort ReasoningEffort `json:"reasoningEffort"`
	// Tools is an allowlist over the registry. Nil means every tool the run could reach anyway,
	// which is the default; an empty list means none. The two are different answers — "I did not
	// narrow anything" and "I narrowed it to nothing" — so the field is not `omitempty`.
	Tools         []string `json:"tools"`
	ExternalTools []string `json:"externalTools"`
	// Asks is whether a run may stop and ask a person. An interactive conversation honours it; an
	// unattended one removes the tool regardless, because nobody is there to answer.
	Asks bool `json:"asks"`
	// Starters are up to four things this agent is good at starting with, shown on a blank thread.
	// The map is from an interface language to the questions written in it; the default locale is
	// the fallback. The page picks a language; the author wrote every word.
	Starters map[string][]string `json:"starters"`
	// Visibility is who may use it beyond the owner: private (grants only) or platform.
	Visibility AgentVisibility `json:"visibility"`
	// Access and OwnerName are computed for the reader, not stored on the row.
	Access    AgentAccess `json:"access"`
	OwnerName string      `json:"ownerName,omitempty"`

	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
