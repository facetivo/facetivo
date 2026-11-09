package domain

import (
	"strings"
	"time"
)

// ReasoningEffort is the OpenAI-style hint a reasoning model accepts.
type ReasoningEffort string

const (
	ReasoningLow    ReasoningEffort = "low"
	ReasoningMedium ReasoningEffort = "medium"
	ReasoningHigh   ReasoningEffort = "high"
	// Frontier models go beyond high; Astra reaches max and cannot turn reasoning
	// off at all, which is expressed by not listing "" for that model.
	ReasoningXHigh ReasoningEffort = "xhigh"
	ReasoningMax   ReasoningEffort = "max"
)

func (r ReasoningEffort) Valid() bool {
	switch r {
	case "", ReasoningLow, ReasoningMedium, ReasoningHigh, ReasoningXHigh, ReasoningMax:
		return true
	}
	return false
}

// PresetOption is one tier a model can be offered at.
type PresetOption struct {
	Label string `json:"label"`
	Value int    `json:"value"`
}

// What a model may be picked for. `chat` is somebody talking to it; `utility` is the small work —
// naming a conversation, summarising one — which a cheap model is good enough for and should not
// appear in the list a person chooses their assistant from.
const (
	ModelPurposeChat    = "chat"
	ModelPurposeUtility = "utility"
)

// ProviderModel is one model an endpoint serves, as the platform wants to use it.
// The list is curated rather than mirrored: an upstream may expose two hundred
// models and the platform wants twelve, each with the numbers nobody publishes in
// the model list itself.
type ProviderModel struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`

	// ContextWindows is the set of budgets this model can run at. A caller picks
	// one per request — nobody always wants the largest — and compaction reads the
	// largest as the ceiling.
	ContextWindows []PresetOption `json:"contextWindows"`

	// MaxOutputTokens bounds a single completion.
	MaxOutputTokens int `json:"maxOutputTokens"`

	// ReasoningEfforts is the set of efforts this model accepts. Empty means the
	// model has no reasoning mode.
	ReasoningEfforts []ReasoningEffort `json:"reasoningEfforts"`

	Tools bool `json:"tools"`
	// ProgressiveTools is whether this model reads a tool's arguments before it may call it. Small
	// models do not: they call, are refused, spend a step reading, and call again — three steps for a
	// schema that costs a few hundred tokens. False means every allowed tool travels in the request.
	ProgressiveTools *bool `json:"progressiveTools,omitempty"`
	Vision           bool  `json:"vision"`
	Enabled          bool  `json:"enabled"`
	// Purpose is what a model may be picked for. `utility` is a model that answers the small
	// questions — naming a conversation, summarising one — and is not offered as somebody's chat
	// model; empty means `chat`, which is what every model was before this field existed.
	Purpose string `json:"purpose,omitempty"`
}

// ProviderKind is the wire an endpoint speaks. It is the only thing on a provider that decides how a
// call is made, and it is stored rather than guessed from the URL: a Bedrock endpoint and an
// OpenAI-compatible one can both be a hostname.
type ProviderKind string

const (
	// ProviderOpenAI is any endpoint that speaks the OpenAI wire: `POST {base}/chat/completions`.
	ProviderOpenAI ProviderKind = "openai"
	// ProviderBedrock is AWS Bedrock, read through the Converse API. Its region replaces the base URL,
	// and its credential is the SDK's own chain rather than a key in this row.
	ProviderBedrock ProviderKind = "bedrock"
)

// Reasoning is how an endpoint wants an effort written: a YAML fragment merged into the fields the
// request carries beside the conversation, with `{{effort}}` standing where the chosen effort goes.
//
// It is raw because the shapes do not reduce to one another. Nova wants `reasoningConfig` with a
// declared `type` and a word; Claude wants `thinking` with a token budget; the next vendor will want
// something else, and three constants in a switch is not a standard, it is three constants.
type Reasoning string

func (r Reasoning) Empty() bool {
	return strings.TrimSpace(string(r)) == ""
}

func (k ProviderKind) Valid() bool {
	return k == ProviderOpenAI || k == ProviderBedrock
}

// Provider is one model endpoint. Everything else — the vendor, the deployment, whether it lives
// behind a gateway — is data in these fields.
type Provider struct {
	ID        string       `json:"id"`
	Slug      string       `json:"slug"`
	Name      string       `json:"name"`
	Kind      ProviderKind `json:"kind"`
	Reasoning Reasoning    `json:"reasoning"`
	// Cache marks the request prefix worth keeping. Bedrock reads a cache point as "everything up to
	// here", so a conversation that only appends pays for the new turn and reads the rest back.
	Cache   bool            `json:"cache"`
	BaseURL string          `json:"baseUrl"`
	Region  string          `json:"region,omitempty"`
	Enabled bool            `json:"enabled"`
	Version int64           `json:"version"`
	Models  []ProviderModel `json:"models"`

	// CredentialHint is the masked preview; the key itself never leaves the server.
	CredentialHint string `json:"credentialHint"`
	HasCredential  bool   `json:"hasCredential"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// RemoteModel is what the endpoint itself reports, used by discovery.
type RemoteModel struct {
	ID      string `json:"id"`
	OwnedBy string `json:"ownedBy,omitempty"`
}

// ProbeResult is what a connectivity test reports back. A reachable endpoint is
// not enough: the key, the base path and the model id all have to be right, and
// only a real completion proves all three at once.
type ProbeResult struct {
	OK        bool   `json:"ok"`
	Model     string `json:"model"`
	Reply     string `json:"reply"`
	LatencyMS int64  `json:"latencyMs"`
	Error     string `json:"error,omitempty"`
}
