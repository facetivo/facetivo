package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/google/uuid"
)

// SessionSummary is one visit to one kind of thing: who, when, how long, and how much of it.
type SessionSummary struct {
	SessionID string `json:"sessionId"`
	Events    int    `json:"events"`
	Views     int    `json:"views"`
	// Touched names the kinds of thing the visit went through, in one line: "dataset conversation".
	Touched   string    `json:"touched"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
	// The leaves, summed. Missing when the visit never said.
	VisibleMs *int `json:"visibleMs"`
}

// SessionEvent is one step of a visit, in order.
type SessionEvent struct {
	OccurredAt time.Time      `json:"occurredAt"`
	Name       string         `json:"name"`
	Entity     string         `json:"entity"`
	EntityID   string         `json:"entityId"`
	Props      map[string]any `json:"props"`
}

// Sessions narrows to one kind of thing, one person, or both.
//
// This is where ids belong. A dashboard counts kinds of thing; "which one" is a question asked about
// a visit, and the answer is the sequence inside it.
func (r *Repo) Sessions(ctx context.Context, entity, actor string, from, to time.Time,
	limit int) ([]SessionSummary, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH visits AS (
			SELECT session_id,
			       count(*) FILTER (WHERE name <> 'session.init') AS events,
			       count(*) FILTER (WHERE name = 'page.view') AS views,
			       string_agg(DISTINCT entity, ' ' ORDER BY entity)
			           FILTER (WHERE name <> 'session.init') AS touched,
			       min(occurred_at) AS started,
			       max(occurred_at) AS ended,
			       sum((props->>'visibleMs')::int) FILTER (WHERE name = 'page.leave') AS visible
			FROM events
			WHERE occurred_at >= $1 AND occurred_at < $2
			  AND ($3 = '' OR entity = $3)
			  AND ($4 = '' OR actor_id = NULLIF($4, '')::uuid)
			  AND session_id IN (
			      SELECT DISTINCT session_id FROM events
			      WHERE occurred_at >= $1 AND occurred_at < $2
			        AND name = 'page.view'
			        AND ($3 = '' OR entity = $3)
			        AND ($4 = '' OR actor_id = NULLIF($4, '')::uuid))
			GROUP BY session_id
		)
		SELECT v.session_id, v.events, v.views, coalesce(v.touched, ''), v.started, v.ended, v.visible
		FROM visits v
		ORDER BY v.started DESC
		LIMIT $5`, from, to, entity, actor, limit)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	out := make([]SessionSummary, 0, 8)
	for rows.Next() {
		var one SessionSummary
		var visible *int
		if err := rows.Scan(&one.SessionID, &one.Events, &one.Views, &one.Touched,
			&one.StartedAt, &one.EndedAt, &visible); err != nil {
			return nil, err
		}
		one.VisibleMs = visible
		out = append(out, one)
	}
	return out, rows.Err()
}

// SessionSequence is one visit, in the order it happened.
func (r *Repo) SessionSequence(ctx context.Context, sessionID string) ([]SessionEvent, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT occurred_at, name, entity, entity_id, props
		FROM events
		WHERE session_id = $1
		ORDER BY seq
		LIMIT 500`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("read a session: %w", err)
	}
	defer rows.Close()

	out := make([]SessionEvent, 0, 32)
	for rows.Next() {
		var one SessionEvent
		var props []byte
		if err := rows.Scan(&one.OccurredAt, &one.Name, &one.Entity, &one.EntityID, &props); err != nil {
			return nil, err
		}
		if len(props) > 0 {
			_ = json.Unmarshal(props, &one.Props)
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// Sessions is the entity's visits, gated like the rest of the behaviour page.
func (s *DatasetService) Sessions(ctx context.Context, actor *domain.User, entity, who string,
	from, to time.Time) ([]SessionSummary, error) {
	// The visits themselves are detail, and a heavier grant than the person's numbers.
	if err := authorization.Require(ctx, s.authz, actor, domain.PermAnalyticsSessions); err != nil {
		return nil, err
	}
	// One of the two filters has to be there: "every visit ever" is not a page.
	if normaliseEntity(entity) == "" && who == "" {
		return nil, nil
	}
	if to.Before(from) {
		from, to = to, from
	}
	return s.repo.Sessions(ctx, normaliseEntity(entity), who, from, to, insightRows)
}

// SessionSequence is one visit's trail.
func (s *DatasetService) SessionSequence(ctx context.Context, actor *domain.User,
	sessionID string) ([]SessionEvent, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermAnalyticsSessions); err != nil {
		return nil, err
	}
	if len(sessionID) == 0 || len(sessionID) > 64 {
		return nil, nil
	}
	return s.repo.SessionSequence(ctx, sessionID)
}

// PersonSummary is one account in the filter: a name and a count, no more.
type PersonSummary struct {
	ActorID string `json:"actorId"`
	Name    string `json:"name"`
	Views   int    `json:"views"`
}

// People is who used the product in the window.
func (r *Repo) People(ctx context.Context, from, to time.Time, limit int) ([]PersonSummary, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT coalesce(e.actor_id::text, ''), coalesce(u.username, ''),
		       count(*) FILTER (WHERE e.name = 'page.view') AS views
		FROM events e
		LEFT JOIN users u ON u.id = e.actor_id
		WHERE e.occurred_at >= $1 AND e.occurred_at < $2 AND e.actor_id IS NOT NULL
		GROUP BY e.actor_id, u.username
		ORDER BY views DESC, u.username
		LIMIT $3`, from, to, limit)
	if err != nil {
		return nil, fmt.Errorf("list people: %w", err)
	}
	defer rows.Close()

	out := make([]PersonSummary, 0, 8)
	for rows.Next() {
		var one PersonSummary
		if err := rows.Scan(&one.ActorID, &one.Name, &one.Views); err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// People is the filter's list.
func (s *DatasetService) People(ctx context.Context, actor *domain.User, from, to time.Time) ([]PersonSummary, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermAnalyticsPeople); err != nil {
		return nil, err
	}
	if to.Before(from) {
		from, to = to, from
	}
	return s.repo.People(ctx, from, to, insightRows)
}

// Actions is what people pressed: the named affordances, busiest first.
func (r *Repo) Actions(ctx context.Context, from, to time.Time, limit int) ([]ActionSummary, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT props->>'target' AS target, count(*) AS count, count(DISTINCT actor_id) AS people
		FROM events
		WHERE occurred_at >= $1 AND occurred_at < $2
		  AND name = 'ui.click' AND props ? 'target'
		GROUP BY 1
		ORDER BY count DESC, target
		LIMIT $3`, from, to, limit)
	if err != nil {
		return nil, fmt.Errorf("summarise actions: %w", err)
	}
	defer rows.Close()

	out := make([]ActionSummary, 0, 8)
	for rows.Next() {
		var one ActionSummary
		if err := rows.Scan(&one.Target, &one.Count, &one.People); err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// PersonDetail is one account's own numbers — the aggregate behind a person, not their visits.
type PersonDetail struct {
	ActorID  string          `json:"actorId"`
	Name     string          `json:"name"`
	Sessions int             `json:"sessions"`
	Views    int             `json:"views"`
	ReadMs   int             `json:"readMs"`
	Entities []EntitySummary `json:"entities"`
}

func (r *Repo) PersonDetail(ctx context.Context, actorID string, from, to time.Time) (PersonDetail, error) {
	out := PersonDetail{ActorID: actorID, Entities: make([]EntitySummary, 0, 8)}
	if err := r.db.QueryRowContext(ctx, `SELECT coalesce(username, '') FROM users WHERE id = $1`,
		actorID).Scan(&out.Name); err != nil && err != sql.ErrNoRows {
		return out, fmt.Errorf("read the person: %w", err)
	}

	if err := r.db.QueryRowContext(ctx, `
		-- Only visits that showed a page: a session that opened and left is not a visit this page lists.
		SELECT count(DISTINCT session_id) FILTER (WHERE name = 'page.view'),
		       count(*) FILTER (WHERE name = 'page.view'),
		       coalesce(sum((props->>'visibleMs')::int) FILTER (WHERE name = 'page.leave'), 0)
		FROM events
		WHERE occurred_at >= $1 AND occurred_at < $2 AND actor_id = $3`,
		from, to, actorID).Scan(&out.Sessions, &out.Views, &out.ReadMs); err != nil {
		return out, fmt.Errorf("summarise the person: %w", err)
	}

	rows, err := r.db.QueryContext(ctx, `
		WITH span AS (
			SELECT entity, entity_id, name, session_id, props
			FROM events
			WHERE occurred_at >= $1 AND occurred_at < $2 AND actor_id = $3
		),
		views AS (
			SELECT entity, count(*) AS views, count(DISTINCT session_id) AS visits
			FROM span WHERE name = 'page.view' GROUP BY entity
		),
		dwell AS (
			SELECT entity,
			       percentile_cont(0.5) WITHIN GROUP (ORDER BY (props->>'visibleMs')::int) AS p50,
			       percentile_cont(0.9) WITHIN GROUP (ORDER BY (props->>'visibleMs')::int) AS p90,
			       avg((props->>'visibleMs')::int) AS mean
			FROM span WHERE name = 'page.leave' AND props ? 'visibleMs' GROUP BY entity
		)
		SELECT v.entity, v.views, v.visits, d.p50, d.p90, d.mean
		FROM views v LEFT JOIN dwell d ON d.entity = v.entity
		ORDER BY v.views DESC, v.entity`, from, to, actorID)
	if err != nil {
		return out, fmt.Errorf("summarise the person's entities: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var one EntitySummary
		var p50, p90, mean sql.NullFloat64
		if err := rows.Scan(&one.Entity, &one.Views, &one.Visits, &p50, &p90, &mean); err != nil {
			return out, err
		}
		one.DwellP50, one.DwellP90, one.DwellAvg = rounded(p50), rounded(p90), rounded(mean)
		// One person's own rows: whoever opened this entity, it was them.
		if one.Views > 0 {
			one.People = 1
		}
		out.Entities = append(out.Entities, one)
	}
	return out, rows.Err()
}

// PersonDetail is the aggregate for one person, which is the lighter of the two people grants.
func (s *DatasetService) PersonDetail(ctx context.Context, actor *domain.User, actorID string,
	from, to time.Time) (PersonDetail, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermAnalyticsPeople); err != nil {
		return PersonDetail{}, err
	}
	if len(actorID) != 36 {
		return PersonDetail{}, nil
	}
	if to.Before(from) {
		from, to = to, from
	}
	return s.repo.PersonDetail(ctx, actorID, from, to)
}

// StartSession names a visit and writes its first row.
//
// The id comes from here so that "a visit began" is a fact in the table rather than something read
// back out of the first page view, and so that the client never has to invent one — a page served
// over plain HTTP has no `crypto.randomUUID`, and the browser's own randomness is not a thing the
// shape of a session should depend on.
func (r *Repo) StartSession(ctx context.Context, actorID string, at time.Time) (string, error) {
	id := uuid.NewString()
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO events (id, occurred_at, name, actor_id, session_id, entity, entity_id, props)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, 'session', $5, '{}')`,
		uuid.NewString(), at, EventSessionInit, actorID, id); err != nil {
		return "", fmt.Errorf("start a session: %w", err)
	}
	return id, nil
}

// StartSession is the endpoint a page calls before it reports anything.
func (s *DatasetService) StartSession(ctx context.Context, actor *domain.User) (string, error) {
	if actor == nil {
		return "", sql.ErrNoRows
	}
	return s.repo.StartSession(ctx, actor.ID, time.Now().UTC())
}
