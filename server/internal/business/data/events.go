package data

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
	EventClick     = "ui.click"
	EventAPIError  = "api.error"
	// The first row of a visit, written by the server that named it.
	EventSessionInit = "session.init"
)

var eventNames = map[string]bool{
	EventPageView: true, EventPageLeave: true,
	EventClick: true, EventAPIError: true, EventSessionInit: true,
}

// uiClickTargets is the vocabulary a `ui.click` may name. Adding an affordance means adding it here
// first — the moment to ask whether it answers a question worth a row.
var uiClickTargets = map[string]bool{
	"chat.send": true, "chat.stop": true, "chat.artifact.open": true,

	"dataset.create": true, "dataset.update": true, "dataset.delete": true,
	"dataset.preview": true, "dataset.relation.add": true, "dataset.relation.remove": true,

	"dashboard.create": true, "dashboard.delete": true,
	"dashboard.filter.add": true, "dashboard.filter.remove": true,
	"panel.create": true, "panel.update": true, "panel.edit": true, "panel.remove": true,

	"document.create": true, "document.delete": true,

	"agent.create": true, "agent.update": true, "agent.run": true,

	"connector.create": true, "connector.delete": true, "connector.createAgent": true,

	"space.create": true, "member.invite": true,
}

// eventPropsLimit is how much one event may carry: a duration and a name, not something smuggled in.
const eventPropsLimit = 2048

// Event is one thing that happened in a browser.
type Event struct {
	ID         string
	OccurredAt time.Time
	Name       string
	ActorID    string
	SessionID  string
	// Entity is the kind of thing on screen and EntityID which one: `dataset` with an id is one
	// dataset, `dataset` with none is the list. Not a URL — a path is the router's shape of the day.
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
	// No leaves means no dwell: a page opened and left unread is not zero milliseconds, and a zero
	// here would drag every median down.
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

// PruneEvents drops the stream past its window. Rollups are what outlive it.
func (r *Repo) PruneEvents(ctx context.Context, before time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `DELETE FROM events WHERE occurred_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("prune events: %w", err)
	}
	return result.RowsAffected()
}

// EntitySummary reads one window per entity. Dwell comes from `page.leave`; an entity with no leaves
// has none, because a page opened and abandoned is not zero seconds.
func (r *Repo) EntitySummary(ctx context.Context, from, to time.Time, limit int) ([]EntitySummary, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH span AS (
			SELECT entity, entity_id, name, session_id, actor_id, props
			FROM events
			WHERE occurred_at >= $1 AND occurred_at < $2
		),
		views AS (
			SELECT entity,
			       count(*) AS views,
			       count(DISTINCT session_id) AS visits,
			       count(DISTINCT actor_id) AS people
			FROM span WHERE name = 'page.view'
			GROUP BY entity
		),
		dwell AS (
			SELECT entity,
			       percentile_cont(0.5) WITHIN GROUP (ORDER BY (props->>'visibleMs')::int) AS p50,
			       percentile_cont(0.9) WITHIN GROUP (ORDER BY (props->>'visibleMs')::int) AS p90,
			       avg((props->>'visibleMs')::int) AS mean
			FROM span
			WHERE name = 'page.leave' AND props ? 'visibleMs'
			GROUP BY entity
		)
		SELECT v.entity, v.views, v.visits, v.people, d.p50, d.p90, d.mean
		FROM views v LEFT JOIN dwell d ON d.entity = v.entity
		ORDER BY v.views DESC, v.entity
		LIMIT $3`, from, to, limit)
	if err != nil {
		return nil, fmt.Errorf("summarise entities: %w", err)
	}
	defer rows.Close()

	out := make([]EntitySummary, 0, 16)
	for rows.Next() {
		var one EntitySummary
		var p50, p90, mean sql.NullFloat64
		if err := rows.Scan(&one.Entity, &one.Views, &one.Visits, &one.People, &p50, &p90, &mean); err != nil {
			return nil, err
		}
		one.DwellP50, one.DwellP90, one.DwellAvg = rounded(p50), rounded(p90), rounded(mean)
		out = append(out, one)
	}
	return out, rows.Err()
}

// rounded keeps "no answer" and "zero" apart.
func rounded(value sql.NullFloat64) *int {
	if !value.Valid {
		return nil
	}
	out := int(value.Float64)
	return &out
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
func (s *DatasetService) RecordEvents(ctx context.Context, actor *domain.User, in []EventInput) (int, error) {
	if actor == nil {
		return 0, sql.ErrNoRows
	}
	now := time.Now().UTC()
	out := make([]Event, 0, len(in))
	for _, raw := range in {
		name := strings.TrimSpace(raw.Name)
		if !eventNames[name] {
			continue
		}
		entity := normaliseEntity(raw.Entity)
		if entity == "" {
			continue
		}
		if len(raw.EntityID) > 64 {
			continue
		}
		session := strings.TrimSpace(raw.SessionID)
		if session == "" || len(session) > 64 {
			continue
		}
		// A click without a name from the vocabulary is not a question anybody asked.
		if name == EventClick {
			target, _ := raw.Props["target"].(string)
			if !uiClickTargets[target] {
				continue
			}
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
		props := raw.Props
		if props == nil {
			props = map[string]any{}
		}
		if encoded, err := json.Marshal(props); err != nil || len(encoded) > eventPropsLimit {
			continue
		}
		out = append(out, Event{
			ID:         uuid.NewString(),
			OccurredAt: at,
			Name:       name,
			ActorID:    actor.ID,
			SessionID:  session,
			Entity:     entity,
			EntityID:   strings.TrimSpace(raw.EntityID),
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
