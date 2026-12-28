package conversations

import (
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// toolResidencyTurns is how long a tool stays callable after it was last read or called.
//
// In turns rather than seconds: what a resident tool costs is room in a request, and a request
// is one turn. Eight is a guess in the safe direction — long enough that a tool used twice in a
// session is not read twice, short enough that a conversation which changed subject stops
// paying for the catalogue it left behind.
const toolResidencyTurns = 8

// ToolRuntime is the run as the harness holds it: the neutral part every domain's tools read, plus
// the catalogue narrowed to this conversation, which only the harness uses.
type ToolRuntime struct {
	tooling.Runtime
	Tools                   *tooling.ToolRegistry
	modelID                 string
	contextWindow           int
	toolInstructions        []string
	integrationInstructions string
	finalAnswer             *finalAnswerStream
}
