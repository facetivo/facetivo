package analytics

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/google/uuid"
)

// Names the platform accepts. Closed: an open list fills with spelling variants and counts that
// cannot be added up.
const (
	EventPageView  = "page.view"
	EventPageLeave = "page.leave"
	EventPageStay  = "page.stay"
	EventClick     = "ui.click"
	EventAPIError  = "api.error"
	// The first row of a visit, written by the server that named it.
	EventSessionInit = "session.init"
)

// Event is one thing that happened in a browser.
type Event struct {
	ID         string
	OccurredAt time.Time
	Name       string
	ActorID    string
	SessionID  string
	// Entity is a page key and EntityID is an optional resource UUID.
	Entity   string
	EntityID string
	Props    map[string]any
}

// EntitySummary is one kind of thing over a window. The kind, not the instance.
type EntitySummary struct {
	Entity string `json:"entity"`
	// Every open; one per visit; one per account. Three numbers that differ by what they count.
	Views  int `json:"views"`
	Visits int `json:"visits"`
	People int `json:"people"`
	// Missing durations are excluded from averages and quantiles.
	DwellP50 *int `json:"dwellP50Ms"`
	DwellP90 *int `json:"dwellP90Ms"`
	DwellAvg *int `json:"dwellAvgMs"`
}

func (r *Repo) AppendEvents(ctx context.Context, events []Event) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin events: %w", err)
	}
	defer tx.Rollback()
	for _, one := range events {
		props := []byte("{}")
		if len(one.Props) > 0 {
			encoded, err := json.Marshal(one.Props)
			if err != nil {
				return fmt.Errorf("encode properties: %w", err)
			}
			props = encoded
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO events (id, occurred_at, name, actor_id, session_id, entity, entity_id, props)
			VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, $7, $8)`,
			one.ID, one.OccurredAt, one.Name, one.ActorID, one.SessionID, one.Entity, one.EntityID,
			props); err != nil {
			return fmt.Errorf("write event %s: %w", one.Name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit events: %w", err)
	}
	return nil
}

// PruneEvents drops the stream past its window. Reports are limited to the same retention window.
func (r *Repo) PruneEvents(ctx context.Context, before time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `DELETE FROM events WHERE occurred_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("prune events: %w", err)
	}
	return result.RowsAffected()
}

// EventInput is one event as it arrives: the client sends a batch of these.
type EventInput struct {
	OccurredAt string         `json:"occurredAt"`
	Name       string         `json:"name"`
	SessionID  string         `json:"sessionId"`
	Entity     string         `json:"entity"`
	EntityID   string         `json:"entityId"`
	Props      map[string]any `json:"props"`
}

// RecordEvents stores what it can. A bad event is dropped rather than failing the batch: the client
// is a page that has moved on.
func (s *Service) RecordEvents(ctx context.Context, actor *domain.User, in []EventInput) (int, error) {
	if actor == nil {
		return 0, sql.ErrNoRows
	}
	now := time.Now().UTC()
	out := make([]Event, 0, len(in))
	for _, raw := range in {
		name := strings.TrimSpace(raw.Name)

		entity := normaliseEntity(raw.Entity)
		if !pageNames[entity] {
			continue
		}
		session := strings.TrimSpace(raw.SessionID)
		if resourceID(session) == "" && !shortID.MatchString(session) {
			continue
		}
		props, ok := eventProps(name, raw.Props)
		if !ok {
			continue
		}
		if entity == "dataset" && raw.EntityID == "sql" && props["viewId"] == nil {
			entity = "dataset_sql"
		}
		at := now
		if raw.OccurredAt != "" {
			if parsed, err := time.Parse(time.RFC3339, raw.OccurredAt); err == nil {
				// The client's clock may be wrong; a week either way is not a clock, it is a
				// different event, and the arrival time is the honest fallback.
				if parsed.After(now.Add(-7*24*time.Hour)) && parsed.Before(now.Add(24*time.Hour)) {
					at = parsed.UTC()
				}
			}
		}
		out = append(out, Event{
			ID:         uuid.NewString(),
			OccurredAt: at,
			Name:       name,
			ActorID:    actor.ID,
			SessionID:  session,
			Entity:     entity,
			EntityID:   resourceID(raw.EntityID),
			Props:      props,
		})
	}
	if err := s.repo.AppendEvents(ctx, out); err != nil {
		return 0, err
	}
	return len(out), nil
}

// normaliseEntity keeps a lowercase word. An entity is not a path and not anything a person typed.
func normaliseEntity(raw string) string {
	entity := strings.TrimSpace(raw)
	if entity == "" || len(entity) > 40 {
		return ""
	}
	for _, letter := range entity {
		if (letter < 'a' || letter > 'z') && letter != '_' {
			return ""
		}
	}
	return entity
}
