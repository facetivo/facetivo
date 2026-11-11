package objects

import (
	"context"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

const putToolName = "object_put"

// putInput is the bytes themselves, and what the caller wants said about them. The bytes are the
// point: this domain stores them and hands them back, and what they mean is decided by whoever put
// them there.
type putInput struct {
	Body string `json:"body" desc:"The bytes to store, as text. Whatever is passed comes back as it was put, character for character."`
	// What those bytes are. Not sniffed on the way back out: a row that says text/markdown is served
	// as text/markdown, and one that says nothing is octet-stream.
	ContentType string `json:"contentType,omitempty" desc:"What the bytes are, as a MIME type — application/json for an answer, text/markdown for a page. Left out, application/octet-stream."`
	// Prefix is the half a chart fence does not need. A reply draws an id and is finished; a page
	// outlives the conversation that wrote it, so what it draws sits under a string rather than
	// being named by an id somebody has to copy into it.
	Prefix string            `json:"prefix,omitempty" desc:"Where to put it, as a plain string: document/<the documentId a document_* result carries>/revenue/. A name is generated and appended to this, so the same prefix can be written to again and again — each write is another row, and a reader asking for the prefix gets them newest first. Keep the trailing slash if you want the name in a segment of its own."`
	Meta   map[string]string `json:"meta,omitempty" desc:"The rest of what it is, as pairs: {\"report\":\"revenue\",\"period\":\"week-45\"}. A prefix is one dimension and these are the others a reader filters on."`
}

// Tools is this domain as a provider.
//
// Putting is offered rather than done: whether an answer is worth keeping is a judgement about what
// the reply is going to do with it, and the reply is the thing that knows.
func Tools(service *Service) tooling.Provider {
	return tooling.ProviderOf("objects", putInstructions, putToolDef(service))
}

func putToolDef(service *Service) tooling.Tool {
	return tooling.Define(putToolName,
		"Store what it is given under an id, so anything holding that id reads it instead of "+
			"producing it again. Use it when a result is going to be drawn: the picture is then a "+
			"read rather than a query, which is what stops a reply from asking a warehouse every "+
			"time somebody scrolls past it. Give it `prefix` and `meta` when what is stored belongs "+
			"to a page or to a job that runs again: the reader then asks for that prefix and gets "+
			"everything written under it, newest first.",
		func(ctx context.Context, in putInput) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok || rt.ConversationID == "" {
				return nil, fmt.Errorf("objects are not reachable from this run")
			}
			if in.Body == "" {
				return nil, fmt.Errorf("there is nothing to store")
			}
			stored, err := service.Put(ctx, rt.Actor, PutInput{
				GroupID:     rt.GroupID,
				Kind:        putToolName,
				ContentType: in.ContentType,
				Body:        []byte(in.Body),
				Prefix:      in.Prefix,
				Meta:        in.Meta,
			})
			if err != nil {
				return nil, err
			}
			return map[string]string{"objectId": stored.ID}, nil
		},
		tooling.Appearance{Icon: "schema", Summary: []string{"prefix"}})
}

const putInstructions = `## Stored objects

An answer that is going to be referred to later is put away rather than produced twice. A call that
says ` + "`put`" + ` is stored by the run and its result comes back with an ` + "`objectId`" + `; anything else can be
stored with ` + "`object_put`" + `, which takes the bytes and says what they are.

A fence names where its rows come from, and names exactly one thing.

In a reply the rows are usually already in hand — the call that produced them is a few lines up — so
the fence carries them, and it is drawn with no query and no read:

    {"data": {"columns": ["day", "revenue"], "rows": [["2026-11-01", 120]]},
     "viz": {"type": "line", "x": "day", "y": "revenue"}}

That is the first thing to reach for. Storing exists for the other case: rows too long to write out
again, or figures drawn in more than one place, where the fence names the ` + "`objectId`" + ` the call
returned and the picture is taken from what was stored:

    {"objectId": "the objectId the call returned",
     "viz": {"type": "line", "x": "day", "y": "revenue"}}

A fence for figures nobody has read yet carries ` + "`sql`" + `, and it is run when the reply is read. The
three are alternatives: two in one fence is refused, because the panel would then have to pick one
and what it picked would not be what the fence said.

Say what you drew: a fence carries a ` + "`title`" + ` even when the sentence above it already names the
chart. That title is what this conversation keeps of the drawing — on later turns the rows are not
in what you are shown, and a chart from three replies ago reaches you as ` + "`[chart: revenue by day]`" + `.
Ask for the numbers again if you need them; what you cannot do is read them off a picture that is no
longer there.

An id is right for a fence and wrong for something that outlives it: a page is written again and
again, and an id copied into one is stale the moment it is. What such a thing draws is placed rather
than named, so the answer goes under a prefix:

    object_put(body: '{"columns": ["day"], "rows": [["2026-11-01", 120]]}',
               contentType: "application/json",
               prefix: "document/<its documentId>/revenue/", meta: {"period": "week-45"})

A prefix is a string you write, nothing more: ` + "`document/`" + `, the ` + "`documentId`" + ` a ` + "`document_*`" + ` result
carries, and a word for what it is. The name is not yours to choose — the store generates one and
appends it, so the whole key is ` + "`document/<id>/revenue/<generated>`" + `. That is what lets the same
prefix be written again: a job that runs every morning writes to the same prefix every morning, each
run is another name under it, and what it wrote yesterday is still there. Ask for the prefix and the
answer is newest first, so "the run before this one" is a second entry in a list rather than a value
that was overwritten.

Where a prefix orders one way, the pairs carry the other dimensions: ` + "`{\"period\": \"week-45\"}`" + ` on the
same prefix is another week of the same report, and a reader asks for the pairs it wants.

Where it goes can be said in the call that produces it —
` + "`dataset_ask(sql, put: {prefix: \"document/<its documentId>/revenue/\", meta: {\"report\": \"revenue\"}})`" + `
— which is the same thing said once rather than twice. ` + "`object_put`" + ` is for bytes a tool did not
answer: something a reply assembled itself, or something that came from outside a conversation.

Reading it back is a call inside the page, and the documents section is where that is written down.
A prefix and a pair are labels, not permissions: what may be read is decided by the space the object
was put in, so leaving the prefix out widens a listing to everything that reader can see and grants
nothing.

Storing is not free and is not for everything: it is for what the reply is about to show. A result
that is only read, compared or quoted in a sentence does not need one.`
