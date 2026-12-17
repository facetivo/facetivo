package analytics

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/audit"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/google/uuid"
)

type grants map[string]bool

func (g grants) RolePermissionOverrides(context.Context, string) (map[string]bool, error) {
	return g, nil
}

func TestJourneyGrants(t *testing.T) {
	actor := &domain.User{Role: domain.RoleMember}
	w := Window{From: time.Now().Add(-time.Hour), To: time.Now(), Zone: "UTC", Actor: uuid.NewString()}
	s := New(nil, grants{domain.PermAnalyticsRead: true})
	if _, err := s.People(t.Context(), actor, w, ""); err == nil {
		t.Fatal("aggregate permission returned people")
	}
	if _, err := s.Sessions(t.Context(), actor, w); err == nil {
		t.Fatal("aggregate permission returned visits")
	}
	if _, err := s.SessionSequence(t.Context(), actor, w, "tab", ""); err == nil {
		t.Fatal("aggregate permission returned a trail")
	}
	s = New(nil, grants{domain.PermAnalyticsSessions: true})
	if _, err := s.Sessions(t.Context(), actor, w); err == nil {
		t.Fatal("visits alone identified a person")
	}
	if _, err := s.PersonDetail(t.Context(), actor, w); err == nil {
		t.Fatal("visits alone returned a person")
	}
	s = New(nil, grants{domain.PermAnalyticsPeople: true})
	if _, err := s.Insights(t.Context(), actor, w); err == nil {
		t.Fatal("people permission returned platform summary")
	}
	if _, err := s.Sessions(t.Context(), actor, w); err == nil {
		t.Fatal("people permission returned visits")
	}
}

func TestJourneys(t *testing.T) {
	dsn := os.Getenv("ANALYTICS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set ANALYTICS_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	ctx := t.Context()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	db, err := platformdb.Open(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewRepo(db)
	s := New(repo, nil)
	a, b := &domain.User{ID: uuid.NewString(), Role: domain.RoleOwner}, &domain.User{ID: uuid.NewString(), Role: domain.RoleOwner}
	at := time.Date(2025, 4, 1, 16, 0, 0, 0, time.UTC)
	win := Window{From: at.Add(-time.Minute), To: at.Add(time.Hour), Zone: "Asia/Shanghai", Limit: 20}
	shared, other, resource := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, actor := range []*domain.User{a, b} {
		_, err = db.ExecContext(ctx, `INSERT INTO users(id,username,name,role_key,status) VALUES($1,$2,'Test account','owner','active')`, actor.ID, "analytics-"+actor.ID[:8])
		if err != nil {
			t.Fatal(err)
		}
		defer db.ExecContext(ctx, `DELETE FROM users WHERE id=$1`, actor.ID)
		defer db.ExecContext(ctx, `DELETE FROM events WHERE actor_id=$1`, actor.ID)
	}
	record := func(u *domain.User, session string, items ...EventInput) {
		t.Helper()
		for i := range items {
			items[i].SessionID = session
			items[i].OccurredAt = at.Format(time.RFC3339)
			if items[i].Entity == "" {
				items[i].Entity = "dataset"
			}
			if items[i].EntityID == "" {
				items[i].EntityID = resource
			}
		}
		n, err := s.RecordEvents(ctx, u, items)
		if err != nil || n != len(items) {
			t.Fatalf("stored %d of %d: %v", n, len(items), err)
		}
	}
	view := EventInput{Name: EventPageView, Props: map[string]any{"viewId": "aabbcc01", "q": "secret phrase"}}
	click := EventInput{Name: EventClick, Props: map[string]any{"target": "dataset.analysis", "sql": "secret phrase"}}
	stay := EventInput{Name: EventPageStay, Props: map[string]any{"viewId": "aabbcc01", "visibleMs": float64(30000)}}
	leave := EventInput{Name: EventPageLeave, Props: map[string]any{"viewId": "aabbcc01", "visibleMs": float64(48000)}}
	record(a, shared, view, stay, click, leave, view, click, stay, EventInput{Name: EventPageView, Entity: "dataset_sql"})
	record(a, other, view, click)
	record(b, shared, EventInput{Name: EventPageView, Entity: "dashboard"}, click)
	// Force a single timestamp after ingest, including on old clocks.
	if _, err := db.ExecContext(ctx, `UPDATE events SET occurred_at=$1 WHERE actor_id IN ($2,$3)`, at, a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	var text string
	if err := db.QueryRowContext(ctx, `SELECT string_agg(props::text,',') FROM events WHERE actor_id=$1`, a.ID).Scan(&text); err != nil || strings.Contains(text, "secret phrase") {
		t.Fatalf("unexpected data in properties: %v", err)
	}
	report, err := s.Insights(ctx, a, win)
	if err != nil {
		t.Fatal(err)
	}
	if report.Totals.People != 2 || report.Totals.Visits != 3 || report.Totals.Views != 5 || report.Totals.Clicks != 4 || report.Totals.VisibleMs == nil || *report.Totals.VisibleMs != 78000 {
		t.Fatalf("totals %+v", report.Totals)
	}
	if len(report.Days) != 1 || report.Days[0].Date != "2025-04-02" || len(report.Entities) != 3 || *report.Entities[0].DwellP50 != 39000 {
		t.Fatalf("daily and page aggregates: %+v", report)
	}
	win.Summary = true
	home, err := s.Insights(ctx, a, win)
	if err != nil || len(home.Days) != 1 || home.Days[0] != report.Days[0] || home.Totals.People != 2 || home.Totals.Visits != 3 || home.Totals.Clicks != 4 || home.Totals.Views != 5 || len(home.Journey.Branches) != 0 {
		t.Fatalf("overview: %+v %v", home, err)
	}
	win.Summary = false
	raw, _ := json.Marshal(report)
	for _, value := range []string{a.ID, b.ID, shared, other, resource, "secret phrase"} {
		if strings.Contains(string(raw), value) {
			t.Fatal("aggregate includes identity or text")
		}
	}
	win.Path = "dataset>dataset.analysis"
	report, err = s.Insights(ctx, a, win)
	if err != nil {
		t.Fatal(err)
	}
	if report.Journey.Count != 3 || report.Journey.Visits != 2 || report.Journey.People != 1 || len(report.Journey.Branches) != 3 {
		t.Fatalf("repeated path: %+v", report.Journey)
	}
	if before := report.Journey.Previous; len(before) != 2 || before[0].Step != "" || before[0].Count != 2 || before[1].Step != "dataset.analysis" || before[1].Count != 1 {
		t.Fatalf("upstream steps: %+v", before)
	}
	win.Start = true
	beginnings, err := s.Sessions(ctx, a, win)
	if err != nil || beginnings.Total != 2 || beginnings.Items[0].Matches != 1 || beginnings.Items[1].Matches != 1 {
		t.Fatalf("only the first occurrence starts the visit: %+v %v", beginnings, err)
	}
	win.Start = false
	win.Limit = 1
	rows, err := s.Sessions(ctx, a, win)
	if err != nil || rows.Total != 2 || len(rows.Items) != 1 {
		t.Fatalf("session page %+v %v", rows, err)
	}
	win.Offset = 1
	second, err := s.Sessions(ctx, a, win)
	if err != nil || len(second.Items) != 1 || rows.Items[0].SessionID == second.Items[0].SessionID {
		t.Fatalf("unstable session order: %v %+v", err, second)
	}
	win.Offset = 0
	win.Limit = 20
	row := rows.Items[0]
	if row.SessionID != shared {
		row = second.Items[0]
	}
	if row.ActorID != a.ID || row.Name != "analytics-"+a.ID[:8] {
		t.Fatalf("owner cannot identify the selected account: %+v", row)
	}
	anonymous := New(repo, grants{domain.PermAnalyticsSessions: true})
	stripped, err := anonymous.Sessions(ctx, &domain.User{Role: domain.RoleMember}, win)
	if err != nil || len(stripped.Items) != 2 {
		t.Fatalf("anonymous visits: %+v %v", stripped, err)
	}
	anonymousJSON, _ := json.Marshal(stripped)
	if strings.Contains(string(anonymousJSON), "actorId") || strings.Contains(string(anonymousJSON), "analytics-") || strings.Contains(string(anonymousJSON), a.ID) {
		t.Fatal("visit permission disclosed account information")
	}
	if row.Views != 3 || row.Events != 5 || row.FirstMatch != 1 || row.Matches != 2 || strings.Join(row.Preview, ",") != "dataset,dataset.analysis,dataset,dataset.analysis,dataset_sql" {
		t.Fatalf("visit context: %+v", row)
	}
	trail, err := s.SessionSequence(ctx, a, win, shared, row.VisitID)
	if err != nil || trail.Total != 5 || !trail.Items[1].Matched || !trail.Items[3].Matched || trail.Items[0].Matched || trail.Items[0].EntityID != resource {
		t.Fatalf("trail: %v %+v", err, trail)
	}
	win.Limit = 1
	first, err := s.SessionSequence(ctx, a, win, shared, row.VisitID)
	if err != nil || first.Total != 5 || len(first.Items) != 1 || !first.Items[0].InPath || first.Items[0].Matched {
		t.Fatalf("matched path crosses a page boundary: %+v %v", first, err)
	}
	win.Limit = 20
	ambiguous, err := s.SessionSequence(ctx, a, win, shared, "")
	if err != nil || ambiguous.Total != 0 {
		t.Fatalf("merged accounts: %v %+v", err, ambiguous)
	}
	win.End = true
	terminal, err := s.Sessions(ctx, a, win)
	if err != nil || terminal.Total != 1 || terminal.Items[0].SessionID != other {
		t.Fatalf("terminal: %v %+v", err, terminal)
	}
	win.End = false
	people, err := s.People(ctx, a, win, "analytics-"+a.ID[:8])
	if err != nil || people.Total != 1 || people.Items[0].Visits != 2 || people.Items[0].Matches != 3 {
		t.Fatalf("people: %v %+v", err, people)
	}
	win.Actor = a.ID
	detail, err := s.PersonDetail(ctx, a, win)
	if err != nil || detail.Sessions != 2 || detail.Views != 4 || detail.Journey.Count != 3 || detail.ReadMs == nil || *detail.ReadMs != 78000 {
		t.Fatalf("person: %v %+v", err, detail)
	}
	win.Path = "dataset>dataset_sql"
	absent, err := s.Sessions(ctx, a, win)
	if err != nil || absent.Total != 0 {
		t.Fatalf("skipped an intervening action: %v %+v", err, absent)
	}
	// Unknown historic keys must not be returned as raw text or turn two
	// separated steps into an apparent transition.
	legacy := uuid.NewString()
	if err := repo.AppendEvents(ctx, []Event{
		{ID: uuid.NewString(), ActorID: a.ID, SessionID: legacy, Name: EventPageView, Entity: "dataset", EntityID: "sql", OccurredAt: at},
		{ID: uuid.NewString(), ActorID: a.ID, SessionID: legacy, Name: EventPageView, Entity: "untrusted_word", OccurredAt: at},
		{ID: uuid.NewString(), ActorID: a.ID, SessionID: legacy, Name: EventPageView, Entity: "dashboard", OccurredAt: at},
	}); err != nil {
		t.Fatal(err)
	}
	win.Path = "dataset_sql>other>dashboard_list"
	older, err := s.SessionSequence(ctx, a, win, legacy, "")
	if err != nil || len(older.Items) != 3 || !older.Items[2].Matched || older.Items[1].Entity != "other" || older.Items[0].EntityID != "" {
		t.Fatalf("legacy trail: %+v %v", older, err)
	}
	win.To = at
	win.Path = ""
	empty, err := s.PersonDetail(ctx, a, win)
	if err != nil || empty.Views != 0 || empty.ReadMs != nil || empty.Journey.Branches == nil {
		t.Fatalf("upper bound and empty response: %+v %v", empty, err)
	}
}

func TestQueriesAndDrillDownUseTheSameCohort(t *testing.T) {
	dsn := os.Getenv("ANALYTICS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set ANALYTICS_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	ctx := t.Context()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	db, err := platformdb.Open(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewRepo(db)
	start := time.Date(2025, 1, 10, 4, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	provider, c1, c2, older := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO providers(id,slug,name,base_url) VALUES($1,$2,'Test','http://localhost')`, provider, "test-"+provider[:8]); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(ctx, `DELETE FROM providers WHERE id=$1`, provider)
	if _, err := db.ExecContext(ctx, `INSERT INTO conversations(id,title,provider_id,model_id,created_at)
 VALUES($1,'a',$4,'test',$5),($2,'b',$4,'test',$5),($3,'c',$4,'test',$6)`, c1, c2, older, provider, start, start.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(ctx, `DELETE FROM conversations WHERE provider_id=$1`, provider)
	for i, c := range []string{c1, c1, older, "", ""} {
		id := uuid.NewString()
		at := start
		if i == 4 {
			at = end
		}
		state := "failed"
		if i == 0 {
			state = "ok"
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO queries(id,statement,status,conversation_id,dataset_slugs,created_at)
    VALUES($1,'SELECT 1',$2,NULLIF($3,'')::uuid,'["orders","accounts"]',$4)`, id, state, c, at); err != nil {
			t.Fatal(err)
		}
		defer db.ExecContext(ctx, `DELETE FROM queries WHERE id=$1`, id)
	}
	facts, err := repo.ConversationFacts(ctx, start, end)
	if err != nil || facts.Conversations != 2 || facts.WithQueries != 1 || facts.SQLPerConversation != 1 || facts.Queries != 4 || facts.Failed != 3 {
		t.Fatalf("cohort %+v %v", facts, err)
	}
	groups, err := repo.DatasetFailures(ctx, start, end)
	if err != nil || len(groups) != 1 || groups[0].Dataset != "accounts, orders" || groups[0].Failed != 3 || groups[0].Total != 4 {
		t.Fatalf("failures %+v %v", groups, err)
	}
	log := audit.NewRepo(db)
	filter := audit.QueryFilter{From: start, To: end, Target: groups[0].Dataset, Status: "failed"}
	if count, err := log.CountQueries(ctx, filter); err != nil || count != 3 {
		t.Fatalf("log total %d %v", count, err)
	}
	if items, err := log.ListQueries(ctx, filter); err != nil || len(items) != 3 {
		t.Fatalf("log rows %d %v", len(items), err)
	}
}
