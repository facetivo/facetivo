package objects

import (
	"context"
	"database/sql"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestObjectBodyDownload(t *testing.T) {
	db, ctx := scratch(t)
	owner := ownerOf(t, db, ctx)
	repo := NewRepo(db)
	const body = `{"columns":["day"],"rows":[["2026-11-01"]]}`
	item, err := repo.Create(ctx, CreateParams{
		OwnerID: owner, Kind: KindUpload, ContentType: "application/json", Body: []byte(body),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repo.Delete(context.Background(), item.ID); err != nil {
			t.Errorf("remove test object: %v", err)
		}
	})
	handler := NewHandler(New(repo, nil))
	for _, tc := range []struct {
		name     string
		filename string
		cached   bool
		stranger bool
	}{
		{name: "preview"},
		{name: "ascii download", filename: "Report.json"},
		{name: "unicode download", filename: "季度报表.json"},
		{name: "query delimiters", filename: "report + summary&notes.json"},
		{name: "cached preview", cached: true},
		{name: "cached download", filename: "report.json", cached: true},
		{name: "private download", filename: "report.json", stranger: true},
		{name: "private cached download", filename: "report.json", cached: true, stranger: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := "/api/objects/" + item.ID + "/body"
			if tc.filename != "" {
				target += "?download=" + url.QueryEscape(tc.filename)
			}
			r := httptest.NewRequest(http.MethodGet, target, nil)
			r.SetPathValue("objectID", item.ID)
			actor := &domain.User{ID: owner}
			if tc.stranger {
				actor.ID = "00000000-0000-0000-0000-000000000000"
			}
			r = r.WithContext(httpx.WithActor(ctx, actor))
			if tc.cached {
				r.Header.Set("If-None-Match", objectTag(item.ID))
			}
			w := httptest.NewRecorder()
			handler.GetObjectBody(w, r)
			if tc.stranger {
				if w.Code != http.StatusNotFound || w.Header().Get("Content-Disposition") != "" || w.Header().Get("ETag") != "" {
					t.Fatalf("private download = %d, %v", w.Code, w.Header())
				}
				return
			}
			status := http.StatusOK
			if tc.cached {
				status = http.StatusNotModified
			}
			if w.Code != status {
				t.Fatalf("status = %d, want %d: %s", w.Code, status, w.Body.String())
			}
			if tc.cached {
				if w.Body.Len() != 0 {
					t.Fatal("cached response contains a body")
				}
			} else if w.Body.String() != body || w.Header().Get("Content-Type") != item.ContentType ||
				w.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("body or content headers changed: %v, %s", w.Header(), w.Body.String())
			}
			if w.Header().Get("ETag") != objectTag(item.ID) ||
				w.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
				t.Fatalf("cache headers changed: %v", w.Header())
			}
			disposition := w.Header().Get("Content-Disposition")
			if tc.filename == "" {
				if disposition != "" {
					t.Fatalf("preview forced a download: %q", disposition)
				}
				return
			}
			kind, params, err := mime.ParseMediaType(disposition)
			if err != nil || kind != "attachment" || params["filename"] != tc.filename {
				t.Fatalf("disposition = %q, parsed %q, %v, %v", disposition, kind, params, err)
			}
		})
	}
}

func TestObjectBodyFailureIsNotCached(t *testing.T) {
	db, ctx := scratch(t)
	owner := ownerOf(t, db, ctx)
	_, endpoint := newLocalGateway(t, "facetivo-objects")
	bucket, err := NewS3Bucket(ctx, S3Config{
		Bucket: "facetivo-objects", Endpoint: endpoint, AccessKey: "local", SecretKey: "local-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(db).Storing(bucket, 1)
	item, err := repo.Create(ctx, CreateParams{
		OwnerID: owner, Kind: KindUpload, ContentType: "text/plain", Body: []byte("report"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repo.Delete(context.Background(), item.ID); err != nil {
			t.Errorf("remove test object: %v", err)
		}
	})
	for _, query := range []string{"", "?download=report.txt"} {
		r := httptest.NewRequest(http.MethodGet, "/api/objects/"+item.ID+"/body"+query, nil)
		r.SetPathValue("objectID", item.ID)
		r = r.WithContext(httpx.WithActor(ctx, &domain.User{ID: owner}))
		w := httptest.NewRecorder()
		NewHandler(New(NewRepo(db), nil)).GetObjectBody(w, r)
		if w.Code != http.StatusInternalServerError || w.Header().Get("Content-Disposition") != "" ||
			w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("failed body read = %d, %v, %s", w.Code, w.Header(), w.Body.String())
		}
		w = httptest.NewRecorder()
		NewHandler(New(repo, nil)).GetObjectBody(w, r)
		if w.Code != http.StatusOK || w.Body.String() != "report" || w.Header().Get("ETag") != objectTag(item.ID) {
			t.Fatalf("recovered body read = %d, %v, %s", w.Code, w.Header(), w.Body.String())
		}
	}
}

// scratch opens the database these tests write to, or ends the test.
//
// They write rows, so they are skipped without a database and refuse any database but the scratch
// one — the same shape as the upgrade test in platform/db.
func scratch(t *testing.T) (*sql.DB, context.Context) {
	t.Helper()
	dsn := os.Getenv("OBJECTS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set OBJECTS_TEST_DATABASE_URL to exercise the repository")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || strings.TrimPrefix(parsed.Path, "/") != "facetivo_objects" {
		t.Fatal("this test writes objects, so it only runs against facetivo_objects")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	// A cleanup rather than a defer: the rows are removed by cleanups registered later, and those run
	// before this one, while the connection is still open.
	t.Cleanup(func() { _ = db.Close() })
	return db, ctx
}

// ownerOf is a real account to write rows under. An object has an owner and cannot have none.
func ownerOf(t *testing.T, db *sql.DB, ctx context.Context) string {
	t.Helper()
	var owner string
	if err := db.QueryRowContext(ctx, `SELECT id FROM users LIMIT 1`).Scan(&owner); err != nil {
		t.Skipf("no user to own a test object: %v", err)
	}
	return owner
}

// The prefix a row sits under and the pairs naming what it is are the only parts of a row that are
// not the body, and they are what a page asks by. This checks they survive a write and come back from
// the exact query a page makes — including one prefix shorter than another, which is how a page asks
// for everything it holds.
func TestPrefixRoundTrip(t *testing.T) {
	db, ctx := scratch(t)
	owner := ownerOf(t, db, ctx)

	repo := NewRepo(db)
	const page = "document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/"
	const prefix = page + "revenue/"
	write := func(name string) *domain.Object {
		item, err := repo.Create(ctx, CreateParams{
			OwnerID:     owner,
			Kind:        "dataset_ask",
			ContentType: "application/json",
			Body:        []byte(`{"columns":["k"],"rows":[[1]]}`),
			Prefix:      prefix,
			Meta:        map[string]string{"report": "revenue", "part": name},
		})
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		t.Cleanup(func() {
			if err := repo.Delete(context.Background(), item.ID); err != nil {
				t.Logf("could not remove %s: %v", item.ID, err)
			}
		})
		return item
	}

	first := write("one")
	second := write("two")

	// The pairs are read back with the prefix, and the prefix it was given is the caller's plus the
	// name the store generated: nothing else was asked for, and nothing was invented in the middle.
	if want := prefix + strings.ReplaceAll(first.ID, "-", ""); first.Prefix != want {
		t.Fatalf("read back prefix=%q, want %q", first.Prefix, want)
	}
	if first.Meta["report"] != "revenue" || first.Meta["part"] != "one" {
		t.Fatalf("read back meta=%v", first.Meta)
	}

	// Newest first, which is what a page draws: the second write is what "revenue" means now.
	revenue := map[string]string{"report": "revenue"}
	newest, err := repo.ListReadable(ctx, prefix, revenue, owner, time.Time{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(newest.Items) != 1 || newest.Items[0].ID != second.ID {
		t.Fatalf("newest for a part = %+v, want %s", newest.Items, second.ID)
	}
	// Two rows fit a limit of one, and saying so is what saves the page a request to find out.
	if !newest.More {
		t.Error("the first page claims to be the last one")
	}

	// The cursor is the row already read, not a count: the next page starts after it.
	next, err := repo.ListReadable(ctx, prefix, revenue, owner, newest.Items[0].CreatedAt, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Items) != 1 || next.Items[0].ID != first.ID {
		t.Fatalf("page after the cursor = %+v, want %s", next.Items, first.ID)
	}
	if next.More {
		t.Error("the second page claims there is a third")
	}

	// A pair narrows; a value nobody wrote finds nothing rather than everything.
	none, err := repo.ListReadable(ctx, prefix, map[string]string{"report": "margin"}, owner, time.Time{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(none.Items) != 0 {
		t.Fatalf("a value nobody wrote returned %d rows", len(none.Items))
	}

	// Every pair asked for has to be there, and nothing else has to be: one part out of two still
	// finds its row.
	only, err := repo.ListReadable(ctx, prefix,
		map[string]string{"report": "revenue", "part": "one"}, owner, time.Time{}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(only.Items) != 1 || only.Items[0].ID != first.ID {
		t.Fatalf("two pairs, one row each = %+v", only.Items)
	}

	// A shorter prefix is more rows: asking for the page returns what was written anywhere under it,
	// which is how one call draws everything a document holds.
	under, err := repo.ListReadable(ctx, page, nil, owner, time.Time{}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(under.Items) != 2 || under.Items[0].ID != second.ID || under.Items[1].ID != first.ID {
		t.Fatalf("everything under the page = %+v", under.Items)
	}
	// And a sibling that was never written to is a different string, not a wider one.
	sibling, err := repo.ListReadable(ctx, page+"costs/", nil, owner, time.Time{}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(sibling.Items) != 0 {
		t.Fatalf("a prefix nobody wrote to returned %d rows", len(sibling.Items))
	}

	// The prefix narrows and does not grant: the same pair without one finds the same rows, newest
	// first, which is what a page that decided not to name its own prefix relies on.
	anywhere, err := repo.ListReadable(ctx, "", revenue, owner, time.Time{}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(anywhere.Items) != 2 || anywhere.Items[0].ID != second.ID ||
		anywhere.Items[1].ID != first.ID {
		t.Fatalf("newest for a part without a prefix = %+v", anywhere.Items)
	}

	// Somebody else's rows are not theirs to read, whether or not they know the prefix.
	for _, named := range []string{"", prefix} {
		stranger, err := repo.ListReadable(ctx, named, revenue,
			"00000000-0000-0000-0000-000000000000", time.Time{}, 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(stranger.Items) != 0 {
			t.Fatalf("another reader saw %d rows of prefix %q", len(stranger.Items), named)
		}
	}
}

// A job that runs every morning writes under the same prefix every morning, and nothing is
// overwritten: each run gets a name of its own, so the run from yesterday is the next entry in the
// list rather than a value that is gone.
func TestARunThatRepeatsKeepsItsHistory(t *testing.T) {
	db, ctx := scratch(t)
	owner := ownerOf(t, db, ctx)

	repo := NewRepo(db)
	const prefix = "tasks/11111111-2222-3333-4444-555555555555/daily-revenue/"
	write := func(period string) *domain.Object {
		item, err := repo.Create(ctx, CreateParams{
			OwnerID:     owner,
			Kind:        "dataset_ask",
			ContentType: "application/json",
			Body:        []byte(`{"columns":["day"],"rows":[]}`),
			Prefix:      prefix,
			Meta:        map[string]string{"report": "revenue", "period": period},
		})
		if err != nil {
			t.Fatalf("create %s: %v", period, err)
		}
		t.Cleanup(func() {
			if err := repo.Delete(context.Background(), item.ID); err != nil {
				t.Logf("could not remove %s: %v", item.ID, err)
			}
		})
		return item
	}

	older := write("2026-11-04")
	newer := write("2026-11-05")

	// This morning's run is what the prefix means right now.
	latest, err := repo.ListReadable(ctx, prefix, nil, owner, time.Time{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(latest.Items) != 1 || latest.Items[0].ID != newer.ID {
		t.Fatalf("the newest run = %+v, want %s", latest.Items, newer.ID)
	}
	// Yesterday's is still there, one page on.
	before, err := repo.ListReadable(ctx, prefix, nil, owner, latest.Items[0].CreatedAt, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Items) != 1 || before.Items[0].ID != older.ID {
		t.Fatalf("the run before = %+v, want %s", before.Items, older.ID)
	}
	// And a single run can still be named by the pair it wrote down.
	named, err := repo.ListReadable(ctx, prefix,
		map[string]string{"period": "2026-11-04"}, owner, time.Time{}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(named.Items) != 1 || named.Items[0].ID != older.ID {
		t.Fatalf("one period by name = %+v", named.Items)
	}
}

// A prefix is stored as it was written, so the two characters LIKE gives a meaning to are characters
// here: a report called `2026_10` finds itself and not `2026-10`, which is the whole difference
// between a prefix and a pattern.
func TestAWildcardInAPrefixIsACharacter(t *testing.T) {
	db, ctx := scratch(t)
	owner := ownerOf(t, db, ctx)
	repo := NewRepo(db)

	write := func(prefix string) *domain.Object {
		item, err := repo.Create(ctx, CreateParams{
			OwnerID:     owner,
			Kind:        "dataset_ask",
			ContentType: "application/json",
			Body:        []byte(`{}`),
			Prefix:      prefix,
		})
		if err != nil {
			t.Fatalf("create under %q: %v", prefix, err)
		}
		t.Cleanup(func() {
			if err := repo.Delete(context.Background(), item.ID); err != nil {
				t.Logf("could not remove %s: %v", item.ID, err)
			}
		})
		return item
	}

	under := write("reports/2026_10/")
	// Written so that a wildcard would find it: if `_` still meant one character, this row comes back
	// with the one above and the count says so.
	write("reports/2026-11/")

	found, err := repo.ListReadable(ctx, "reports/2026_1", nil, owner, time.Time{}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Items) != 1 || found.Items[0].ID != under.ID {
		t.Fatalf("an underscore matched %d rows, want the one written with an underscore",
			len(found.Items))
	}
}

// A tool result arrives with the words that place it, and the row is written with all of them: this
// is the seam between a call that asked to put its answer away and the table that holds it. Nothing
// in the body is read — the bytes are stored as they were handed over.
func TestAToolResultIsWrittenWhereItSays(t *testing.T) {
	db, ctx := scratch(t)
	owner := ownerOf(t, db, ctx)

	service := New(NewRepo(db), nil)
	const prefix = "document/6d2b1f44-0c9e-4a7d-8f31-5b8e2a9c4d10/revenue"

	id, err := service.PutObject(ctx, &domain.User{ID: owner}, tooling.StoredObject{
		Kind:   "dataset_ask",
		Origin: "c1a7d0f2-3b4e-4f5a-9c81-2e6b0d4a7f13",
		Prefix: prefix,
		// Written the way a model writes them, folded the way the table stores them.
		Meta: map[string]string{"Report": " Revenue "},
		Body: []byte(`{"columns":["k"],"rows":[[1]],"sql":"select 1"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := service.Delete(context.Background(), &domain.User{ID: owner}, id); err != nil {
			t.Logf("could not remove %s: %v", id, err)
		}
	})

	item, err := NewRepo(db).Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if want := prefix + strings.ReplaceAll(id, "-", ""); item.Prefix != want {
		t.Fatalf("written prefix=%q, want %q", item.Prefix, want)
	}
	if item.Meta["report"] != "revenue" {
		t.Fatalf("written meta=%v", item.Meta)
	}
	// The bytes come back as they went in, unread: this is a store, and what a body means is the
	// producing domain's business.
	body, err := service.Body(ctx, item)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"columns":["k"],"rows":[[1]],"sql":"select 1"}` {
		t.Errorf("body = %s, want the bytes it was given", body)
	}
}

// The sweep asks a row's origin whether it is still there: a call that is no longer in the transcript
// is a reason to stop holding what came out of it, and that is the only coordinate this table can
// check. A prefix says where a row sits and nothing about who holds it, so rows under a page are not
// the sweep's to take — what a reader stops asking for is not the same as what no longer exists.
func TestTheSweepFindsWhatLostItsCall(t *testing.T) {
	db, ctx := scratch(t)
	owner := ownerOf(t, db, ctx)
	repo := NewRepo(db)

	write := func(prefix, origin string) *domain.Object {
		kind := ""
		if origin != "" {
			kind = OriginToolCall
		}
		item, err := repo.Create(ctx, CreateParams{
			OwnerID:     owner,
			Kind:        "dataset_ask",
			ContentType: "application/json",
			Body:        []byte(`{"columns":["k"],"rows":[[1]]}`),
			Prefix:      prefix,
			OriginKind:  kind,
			OriginID:    origin,
		})
		if err != nil {
			t.Fatalf("create under %q: %v", prefix, err)
		}
		t.Cleanup(func() {
			if err := repo.Delete(context.Background(), item.ID); err != nil {
				t.Logf("could not remove %s: %v", item.ID, err)
			}
		})
		return item
	}

	// A call that is no longer in the transcript; bytes written under a prefix with no call behind
	// them; and bytes tied to nothing at all.
	called := write("document/55555555-5555-5555-5555-555555555555/revenue/",
		"c1a7d0f2-3b4e-4f5a-9c81-2e6b0d4a7f13")
	prefixed := write("document/66666666-6666-6666-6666-666666666666/revenue/", "")
	free := write("", "")

	if _, err := repo.MarkOrphans(ctx); err != nil {
		t.Fatal(err)
	}

	orphaned := func(item *domain.Object) bool {
		var at sql.NullTime
		if err := db.QueryRowContext(ctx,
			`SELECT orphaned_at FROM objects WHERE id = $1`, item.ID).Scan(&at); err != nil {
			t.Fatalf("read %s: %v", item.ID, err)
		}
		return at.Valid
	}

	for _, want := range []struct {
		item *domain.Object
		lost bool
		why  string
	}{
		{called, true, "the call it came from is gone"},
		{prefixed, false, "a prefix nothing knows how to check"},
		{free, false, "bytes written with no coordinate at all"},
	} {
		if got := orphaned(want.item); got != want.lost {
			t.Errorf("orphaned = %v for %s, want %v", got, want.why, want.lost)
		}
	}
}
