package domain

import "time"

// PresetKind says how a preset is installed. A playbook is a flow — what to do, in what order — and a
// context holds at most one. A guideline is a constraint — how the answer must look — and a context
// holds as many as it is given.
type PresetKind string

const (
	PresetPlaybook  PresetKind = "playbook"
	PresetGuideline PresetKind = "guideline"
)

func (k PresetKind) Valid() bool {
	return k == PresetPlaybook || k == PresetGuideline
}

// Preset is a piece of text a conversation installs: written once, in somebody's space or a group's,
// and read into the prompt by id.
//
// Key is what a person and a model call it by; ID is what an assembly holds, so renaming one never
// breaks a conversation that already installed it.
type Preset struct {
	ID      string `json:"id"`
	OwnerID string `json:"ownerId"`
	// GroupID empty means personal: visible to its owner and to nobody else, the same rule pages
	// follow.
	GroupID   string     `json:"groupId,omitempty"`
	Key       string     `json:"key"`
	Kind      PresetKind `json:"kind"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Enabled   bool       `json:"enabled"`
	Version   int64      `json:"version"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// Assembly is what one conversation has installed, by preset id.
//
// Playbook is a value because a flow cannot be multiplied. Guidelines is a list and keeps its order,
// because the last constraint in the prompt is the one the model weighs most — order is how a person
// says which one wins, without the platform having to judge what conflicts.
type Assembly struct {
	Playbook   string   `json:"playbook,omitempty"`
	Guidelines []string `json:"guidelines,omitempty"`
}

func (a Assembly) Empty() bool {
	return a.Playbook == "" && len(a.Guidelines) == 0
}

// Holds is what makes installing idempotent: a step that asks for what is already there must not
// change the assembly. A rewritten assembly is a rewritten prompt prefix, and a prompt prefix that
// moves every turn is a cache that never hits.
func (a Assembly) Holds(id string) bool {
	if a.Playbook == id {
		return true
	}
	for _, one := range a.Guidelines {
		if one == id {
			return true
		}
	}
	return false
}
