package domain

import (
	"encoding/json"
	"time"
)

// AuditEntity is what a change was made to. Two for now, because these are the two things whose
// definition someone changes and whose change somebody later has to explain.
type AuditEntity string

const (
	AuditDataset    AuditEntity = "dataset"
	AuditDataSource AuditEntity = "datasource"
)

// AuditAction is what was done to it. `grants` is separate from `update` on purpose: who may read a
// dataset is a decision, and a trail that folded it into "the fields changed" would bury it.
type AuditAction string

const (
	AuditCreate AuditAction = "create"
	AuditUpdate AuditAction = "update"
	AuditDelete AuditAction = "delete"
	AuditGrants AuditAction = "grants"
)

// AuditChange is one field, before and after. Values are JSON so a number stays a number and a list
// of columns stays a list; a reader that wants to know what "changed" means reads the two sides.
type AuditChange struct {
	Field  string          `json:"field"`
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
}

// AuditEvent is one line of the trail.
type AuditEvent struct {
	ID         string        `json:"id"`
	At         time.Time     `json:"at"`
	ActorID    string        `json:"actorId,omitempty"`
	ActorName  string        `json:"actorName"`
	EntityType AuditEntity   `json:"entityType"`
	EntityID   string        `json:"entityId,omitempty"`
	EntityName string        `json:"entityName"`
	Action     AuditAction   `json:"action"`
	Changes    []AuditChange `json:"changes,omitempty"`
	RequestID  string        `json:"requestId,omitempty"`
	Source     string        `json:"source,omitempty"`
}
