package data

import (
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/timezones"
)

// The zones a reading may be declared in. A list rather than a text field: every name here is one
// the statement writer can resolve, and what a person recognises is the offset written beside it.
// The offsets are today's, which is what makes a name they cannot spell findable by a clock.
func (h *Handler) ListTimeZones(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{"items": timezones.List(time.Now())})
}
