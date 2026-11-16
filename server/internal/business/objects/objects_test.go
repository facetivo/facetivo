package objects

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// A prefix is whatever the caller writes. Nothing about its shape is refused — no case, no number of
// slashes, no slash on the end — because the only two things that happen to it are that a generated
// name goes on the end and that a listing matches it with LIKE. The one rule is length: it is an
// index entry, not a place to put a document.
func TestAPrefixIsWhateverIsWritten(t *testing.T) {
	for _, accepted := range []string{
		"document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/revenue/",
		"document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/",
		"Document/Revenue/",
		"weekly report/",
		"revenue",
		"reports/2026/Q4/",
	} {
		if err := checkPrefix(accepted); err != nil {
			t.Errorf("%q was refused: %v", accepted, err)
		}
	}

	err := checkPrefix(strings.Repeat("a", maxPrefixBytes+1))
	var refused *httpx.Error
	if !errors.As(err, &refused) || refused.Status != http.StatusBadRequest {
		t.Fatalf("a prefix over the limit was accepted: %v", err)
	}
}

// A space is somebody's, and putting bytes into one is publishing them to it. A run comes with a
// space it was already working in; a client that names one is stating a membership, and a space it is
// not in is answered the way a space that does not exist is.
func TestPuttingIntoASpaceNeedsMembership(t *testing.T) {
	groups := &stubGroups{members: map[string]bool{}}
	service := New(nil, groups)
	actor := &domain.User{ID: "u-1"}

	_, err := service.Put(context.Background(), actor, PutInput{
		Kind: KindUpload, Body: []byte("x"), GroupID: "team-a",
	})
	if !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("a space it is not in answered %v", err)
	}
	if groups.calls != 1 {
		t.Fatalf("membership was asked %d times, want once", groups.calls)
	}

	// A build with no spaces at all answers the same way rather than storing into one nobody checked.
	_, err = New(nil, nil).Put(context.Background(), actor, PutInput{
		Kind: KindUpload, Body: []byte("x"), GroupID: "team-a",
	})
	if !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("a space with nothing to check it against answered %v", err)
	}
}

type stubGroups struct {
	members map[string]bool
	// open is a space open to everyone: readable without joining it.
	open  map[string]bool
	calls int
}

func (s *stubGroups) IsMember(_ context.Context, groupID, _ string) (bool, error) {
	s.calls++
	return s.members[groupID], nil
}

func (s *stubGroups) CanSee(_ context.Context, groupID, _ string) (bool, error) {
	s.calls++
	return s.members[groupID] || s.open[groupID], nil
}

// A pair is a name and a value, not a spelling of either: a page asks whether this is one of its own
// parts, and a pair that differs only in case or in padding is the same part with a bug. A pair with
// nothing on one side names nothing, and is dropped rather than stored.
func TestMetaIsNamesNotSpellings(t *testing.T) {
	got := cleanMeta(map[string]string{
		" Report ": " Revenue ",
		"period":   "WEEK 42",
		"":         "orphan",
		"empty":    " ",
	})
	want := map[string]string{"report": "revenue", "period": "week 42"}
	if len(got) != len(want) {
		t.Fatalf("cleaned %v, want %v", got, want)
	}
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("cleaned %v, want %v", got, want)
		}
	}
	if cleanMeta(nil) != nil || cleanMeta(map[string]string{" ": " "}) != nil {
		t.Error("no useful pair means none, and nil is what none looks like")
	}
}

// A pair on the wire is `key:value`, and everything after the first colon is the value: a page naming
// a span writes a timestamp with colons in it, and cutting at the last one would lose the key.
func TestMetaOnTheWireIsKeyValue(t *testing.T) {
	got, err := parseMeta([]string{"report:revenue", "window:2026-11-01T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	if got["report"] != "revenue" || got["window"] != "2026-11-01T00:00:00Z" {
		t.Fatalf("parsed %v", got)
	}
	if meta, err := parseMeta(nil); meta != nil || err != nil {
		t.Fatalf("no pairs = %v, %v", meta, err)
	}
	if _, err := parseMeta([]string{"revenue"}); err == nil {
		t.Error("a pair with no separator was accepted")
	}
}

// A space open to everyone is read without a membership row: that is what "everyone" means, and a
// grant that reaches the space should reach the people in it.
func TestReadingFromAnOpenSpaceNeedsNoMembership(t *testing.T) {
	groups := &stubGroups{members: map[string]bool{}, open: map[string]bool{"team-a": true}}
	service := New(nil, groups)
	actor := &domain.User{ID: "u-1"}

	seen, err := service.readable(context.Background(), actor, &domain.Object{GroupID: "team-a"})
	if err != nil {
		t.Fatal(err)
	}
	if !seen {
		t.Fatal("an object in a space open to everyone was not readable")
	}
	// A closed space still asks the membership question.
	seen, err = service.readable(context.Background(), actor, &domain.Object{GroupID: "team-b"})
	if err != nil {
		t.Fatal(err)
	}
	if seen {
		t.Fatal("an object in a closed space was readable without membership")
	}
}
