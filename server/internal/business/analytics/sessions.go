package analytics

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

// A visit that matched a path. The preview, duration and counts describe the
// whole visit within the window, including the steps before and after a match.
type SessionSummary struct {
	ActorID    string    `json:"actorId,omitempty"`
	Name       string    `json:"name,omitempty"`
	SessionID  string    `json:"sessionId"`
	VisitID    string    `json:"visitId"`
	Events     int       `json:"events"`
	Views      int       `json:"views"`
	Matches    int       `json:"matches"`
	FirstMatch int       `json:"firstMatch"`
	Preview    []string  `json:"preview"`
	StartedAt  time.Time `json:"startedAt"`
	EndedAt    time.Time `json:"endedAt"`
	VisibleMs  *int64    `json:"visibleMs"`
}

type SessionEvent struct {
	OccurredAt time.Time      `json:"occurredAt"`
	Name       string         `json:"name"`
	Entity     string         `json:"entity"`
	EntityID   string         `json:"entityId,omitempty"`
	Props      map[string]any `json:"props"`
	Matched    bool           `json:"matched"`
	InPath     bool           `json:"inPath"`
}

type PersonSummary struct {
	ActorID  string    `json:"actorId"`
	Name     string    `json:"name"`
	Views    int       `json:"views"`
	Visits   int       `json:"visits"`
	Clicks   int       `json:"clicks"`
	Matches  int       `json:"matches"`
	LastSeen time.Time `json:"lastSeen"`
}

type Result[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

// Count and rows use one statement and snapshot, including an empty page
// reached via a stale bookmark.
func readPage[T any](ctx context.Context, r *Repo, w Window, query string, args ...any) (Result[T], error) {
	var out Result[T]
	var data []byte
	err := r.db.QueryRowContext(ctx, pathSQL+query+`
 SELECT (SELECT count(*) FROM results), coalesce(json_agg(page),'[]')
 FROM (SELECT * FROM results ORDER BY ordinal LIMIT $9 OFFSET $10) page`,
		append(append(w.args(), w.Limit, w.Offset), args...)...).Scan(&out.Total, &data)
	if err != nil {
		return out, fmt.Errorf("read activity: %w", err)
	}
	err = json.Unmarshal(data, &out.Items)
	return out, err
}

func (s *Service) Sessions(ctx context.Context, actor *domain.User, w Window) (Result[SessionSummary], error) {
	if err := s.authorize(ctx, actor, w, domain.PermAnalyticsSessions); err != nil {
		return Result[SessionSummary]{}, err
	}
	names := false
	if w.Actor == "" {
		var err error
		names, err = authorization.Allow(ctx, s.authz, actor, domain.PermAnalyticsPeople)
		if err != nil {
			return Result[SessionSummary]{}, err
		}
	}
	return readPage[SessionSummary](ctx, s.repo, w, `,
 selected AS (
   SELECT actor_id,session_id,count(*) AS matches,min(seq) AS first_match
   FROM matched GROUP BY actor_id,session_id
 ), results AS (
   SELECT session_id AS "sessionId", (array_agg(id ORDER BY seq))[1] AS "visitId",
          CASE WHEN $11::boolean THEN actor_id END AS "actorId",
          CASE WHEN $11::boolean THEN (SELECT username FROM users WHERE users.id=steps.actor_id) END AS name,
          count(*) AS events,count(*) FILTER (WHERE name='page.view') AS views,
          matches,count(*) FILTER (WHERE seq<first_match) AS "firstMatch",
          (array_agg(step ORDER BY seq))[1:5] AS preview,
          min(occurred_at) AS "startedAt",max(occurred_at) AS "endedAt",sum(ms) AS "visibleMs",
          row_number() OVER (ORDER BY min(occurred_at) DESC,session_id,actor_id) AS ordinal
   FROM steps JOIN selected USING(actor_id,session_id)
   GROUP BY actor_id,session_id,matches,first_match
 )`, names)
}

func (s *Service) SessionSequence(ctx context.Context, actor *domain.User, w Window, session, visit string) (Result[SessionEvent], error) {
	if err := s.authorize(ctx, actor, w, domain.PermAnalyticsSessions); err != nil {
		return Result[SessionEvent]{}, err
	}
	if len(session) == 0 || len(session) > 64 || (visit != "" && resourceID(visit) == "") {
		return Result[SessionEvent]{}, httpx.ValidationError(map[string]string{"visit": "Choose a visit."})
	}
	// A copied tab, or a previously shared browser, can reuse the session key.
	// Resolve the account from a matching event without disclosing its identity.
	// The old session-only URL works only when it identifies a single account.
	w.session = session
	result, err := readPage[SessionEvent](ctx, s.repo, w, `,
 owner AS (
   SELECT min(actor_id::text)::uuid AS actor_id FROM steps
   WHERE $11='' OR id=NULLIF($11,'')::uuid
   HAVING count(DISTINCT actor_id)=1
 ), results AS (
  SELECT s.occurred_at AS "occurredAt",s.name,s.entity,s.entity_id AS "entityId",
         CASE WHEN s.name='ui.click' THEN json_build_object('target',s.step)
              WHEN s.ms IS NOT NULL THEN json_build_object('visibleMs',s.ms) ELSE '{}'::json END AS props,
         (m.seq IS NOT NULL AND $4<>'') AS matched,
         ($4<>'' AND bool_or(m.seq IS NOT NULL) OVER (
           ORDER BY s.seq ROWS BETWEEN CURRENT ROW AND
           greatest(cardinality(string_to_array($4,'>'))-1,0) FOLLOWING)) AS "inPath",
         s.seq AS ordinal
  FROM steps s JOIN owner USING(actor_id) LEFT JOIN matched m ON m.seq=s.seq
 )`, visit)
	for i := range result.Items {
		item := &result.Items[i]
		item.EntityID = resourceID(item.EntityID)
	}
	return result, err
}

func (s *Service) People(ctx context.Context, actor *domain.User, w Window, search string) (Result[PersonSummary], error) {
	if err := s.authorize(ctx, actor, w, domain.PermAnalyticsPeople); err != nil {
		return Result[PersonSummary]{}, err
	}
	return readPage[PersonSummary](ctx, s.repo, w, `,
 selected AS (
   SELECT actor_id,session_id,count(*) AS matches FROM matched GROUP BY actor_id,session_id
 ), visits AS (
   SELECT actor_id,session_id,count(*) FILTER (WHERE name='page.view') AS views,
     count(*) FILTER (WHERE name='ui.click') AS clicks,max(occurred_at) AS last_seen
   FROM steps GROUP BY actor_id,session_id
 ), results AS (
   SELECT actor_id AS "actorId",coalesce(u.username,'') AS name,sum(views) AS views,sum(clicks) AS clicks,
     count(*) AS visits,sum(matches) AS matches,max(last_seen) AS "lastSeen",
     row_number() OVER (ORDER BY sum(matches) DESC,max(last_seen) DESC,actor_id) AS ordinal
   FROM visits JOIN selected USING(actor_id,session_id) LEFT JOIN users u ON u.id=actor_id
   WHERE $11='' OR position(lower($11) IN lower(u.username))>0
   GROUP BY actor_id,u.username
 )`, search)
}

// Personal aggregates use the same step and dwell definitions as the dashboard.
type PersonDetail struct {
	ActorID  string          `json:"actorId"`
	Name     string          `json:"name"`
	Sessions int             `json:"sessions"`
	Views    int             `json:"views"`
	ReadMs   *int64          `json:"readMs"`
	Totals   Totals          `json:"totals"`
	Days     []Day           `json:"days"`
	Journey  Journey         `json:"journey"`
	Actions  []ActionSummary `json:"actions"`
	Entities []EntitySummary `json:"entities"`
}

func (s *Service) PersonDetail(ctx context.Context, actor *domain.User, w Window) (PersonDetail, error) {
	var out PersonDetail
	if err := s.authorize(ctx, actor, w, domain.PermAnalyticsPeople); err != nil {
		return out, err
	}
	if w.Actor == "" {
		return out, httpx.ValidationError(map[string]string{"actor": "Choose an account."})
	}
	out.ActorID = w.Actor
	if err := s.repo.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id=$1`, w.Actor).Scan(&out.Name); err != nil && err != sql.ErrNoRows {
		return out, err
	}
	var report Insights
	if err := s.repo.usage(ctx, w, &report); err != nil {
		return out, err
	}
	out.Totals, out.Days, out.Journey, out.Actions, out.Entities = report.Totals, report.Days, report.Journey, report.Actions, report.Entities
	out.Sessions, out.Views, out.ReadMs = report.Totals.Visits, report.Totals.Views, report.Totals.VisibleMs
	return out, nil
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
func (s *Service) StartSession(ctx context.Context, actor *domain.User) (string, error) {
	if actor == nil {
		return "", sql.ErrNoRows
	}
	return s.repo.StartSession(ctx, actor.ID, time.Now().UTC())
}
