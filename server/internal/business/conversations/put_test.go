package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type stubPutter struct {
	id     string
	err    error
	stored tooling.StoredObject
	calls  int
}

func (s *stubPutter) PutObject(_ context.Context, _ *domain.User,
	object tooling.StoredObject) (string, error) {
	s.calls++
	s.stored = object
	return s.id, s.err
}

// A call that asks for its answer to be kept gets an id back and keeps everything else it returned.
func TestAStoredAnswerSaysWhereItWent(t *testing.T) {
	putter := &stubPutter{id: "obj-1"}
	service := &Service{putter: putter}
	rt := ToolRuntime{Runtime: tooling.Runtime{GroupID: "team"}}

	got := service.putIfAsked(context.Background(), rt, "dataset_ask", "call-1",
		`{"sql":"select 1","put":{"prefix":"document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/revenue"}}`,
		[]byte(`{"columns":["a"],"rows":[[1]]}`))

	var envelope map[string]any
	if err := json.Unmarshal(got, &envelope); err != nil {
		t.Fatalf("a stored answer is not JSON: %v", err)
	}
	if envelope["objectId"] != "obj-1" {
		t.Fatalf("objectId = %v, want the id the store returned", envelope["objectId"])
	}
	if _, ok := envelope["rows"]; !ok {
		t.Error("storing an answer must not take anything out of it")
	}
	if putter.stored.Kind != "dataset_ask" || putter.stored.GroupID != "team" {
		t.Errorf("stored as %q in %q, want the tool that produced it and the space it ran in",
			putter.stored.Kind, putter.stored.GroupID)
	}
	// The origin is what a sweep months later reads to decide whether anybody still wants these
	// bytes: a row that cannot name its call is a row that outlives its reason.
	if putter.stored.Origin != "call-1" {
		t.Errorf("origin = %q, want the call it came from", putter.stored.Origin)
	}
	// The prefix is what the call wrote, passed through untouched: this layer knows what was said, and
	// what a prefix means is the store's business.
	if putter.stored.Prefix != "document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/revenue" {
		t.Errorf("prefix = %q, want what put.prefix said", putter.stored.Prefix)
	}
}

// Where the answer is going is said in the same arguments, because the model knows both when it
// asks: a page stores its own figures, and saying so here is what stops an id having to be copied
// into a page that will be written again.
func TestAStoredAnswerSaysWhereItBelongs(t *testing.T) {
	putter := &stubPutter{id: "obj-1"}
	service := &Service{putter: putter}

	service.putIfAsked(context.Background(), ToolRuntime{}, "dataset_ask", "call-1",
		`{"put":{"prefix":"document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/revenue",
		  "meta":{"report":"revenue","period":"week-42"}}}`,
		[]byte(`{"rows":[[1]]}`))

	if putter.stored.Prefix != "document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/revenue" {
		t.Errorf("prefix = %q, want the prefix the call named", putter.stored.Prefix)
	}
	if putter.stored.Meta["report"] != "revenue" || putter.stored.Meta["period"] != "week-42" {
		t.Errorf("meta = %v, want the pairs the call named", putter.stored.Meta)
	}
}

// The decision is the nesting. A prefix inside `put` is enough to store — the object is addressable
// by the id that comes back — while the same prefix written beside `sql` and outside `put` is not a
// decision to store at all.
func TestAPrefixInsidePutIsEnoughToStore(t *testing.T) {
	putter := &stubPutter{id: "obj-1"}
	service := &Service{putter: putter}

	got := service.putIfAsked(context.Background(), ToolRuntime{}, "dataset_ask", "call-1",
		`{"put":{"prefix":"tasks/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/daily"}}`,
		[]byte(`{"rows":[[1]]}`))
	if envelope := string(got); envelope == `{"rows":[[1]]}` {
		t.Fatalf("a put with nothing but a prefix stored nothing: %s", envelope)
	}
	if putter.calls != 1 || putter.stored.Prefix == "" {
		t.Fatalf("stored %d times with prefix %q, want once with the prefix",
			putter.calls, putter.stored.Prefix)
	}

	loose := &stubPutter{id: "obj-2"}
	(&Service{putter: loose}).putIfAsked(context.Background(), ToolRuntime{}, "dataset_ask", "call-1",
		`{"prefix":"document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/revenue"}`, []byte(`{"rows":[[1]]}`))
	if loose.calls != 0 {
		t.Error("a prefix outside put is not a decision to store")
	}
}

// A call that did not ask is handed back exactly as it was.
func TestAnAnswerNobodyAskedToStoreIsUntouched(t *testing.T) {
	putter := &stubPutter{id: "obj-1"}
	service := &Service{putter: putter}

	got := service.putIfAsked(context.Background(), ToolRuntime{}, "dataset_ask", "call-1",
		`{"sql":"select 1"}`, []byte(`{"rows":[[1]]}`))
	if string(got) != `{"rows":[[1]]}` {
		t.Fatalf("result changed without being asked: %s", got)
	}
	if putter.calls != 0 {
		t.Error("nothing should have been stored")
	}
}

// An empty `put` is still a decision to store: the object exists and is addressable by its id, and a
// prefix is what makes it findable without one, not a condition on being kept.
func TestAnEmptyPutStillStores(t *testing.T) {
	putter := &stubPutter{id: "obj-1"}
	service := &Service{putter: putter}

	got := service.putIfAsked(context.Background(), ToolRuntime{}, "dataset_ask", "call-1",
		`{"put":{}}`, []byte(`{"rows":[[1]]}`))
	if string(got) == `{"rows":[[1]]}` {
		t.Fatal("an empty put stored nothing")
	}
	if putter.calls != 1 {
		t.Fatalf("stored %d times, want once", putter.calls)
	}
}

// A build with no store answers every question and keeps none of the answers.
func TestStoringIsOptional(t *testing.T) {
	service := &Service{}
	got := service.putIfAsked(context.Background(), ToolRuntime{}, "dataset_ask", "call-1",
		`{"put":{"prefix":"document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/revenue"}}`,
		[]byte(`{"rows":[[1]]}`))
	if string(got) != `{"rows":[[1]]}` {
		t.Fatalf("result changed with no store: %s", got)
	}
}

// An answer that cannot hold an id is left alone rather than stored and mislabelled.
func TestOnlyAnObjectCanSayWhatItWasStoredAs(t *testing.T) {
	putter := &stubPutter{id: "obj-1"}
	service := &Service{putter: putter}
	for _, payload := range []string{`[1,2]`, `"done"`, `null`} {
		got := service.putIfAsked(context.Background(), ToolRuntime{}, "dataset_ask", "call-1",
			`{"put":{"prefix":"document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/revenue"}}`, []byte(payload))
		if string(got) != payload {
			t.Errorf("%s was changed to %s", payload, got)
		}
	}
	if putter.calls != 0 {
		t.Error("a body with nowhere to name itself must not be stored")
	}
}

// A store that fails costs the answer its id, not its contents.
func TestAFailedStoreStillAnswers(t *testing.T) {
	putter := &stubPutter{err: errors.New("no room")}
	service := &Service{putter: putter}
	got := service.putIfAsked(context.Background(), ToolRuntime{}, "dataset_ask", "call-1",
		`{"put":{"prefix":"document/3f1c9a52-8f6b-4f5e-9a51-0c6a2d7e1b40/revenue"}}`,
		[]byte(`{"rows":[[1]]}`))
	if string(got) != `{"rows":[[1]]}` {
		t.Fatalf("a failed store changed the answer: %s", got)
	}
}
