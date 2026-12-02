package data

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// rowsSummary is what the trail records about a table's content: how many rows, and a digest of
// them. The content stays where it is — an audit table that copies the data is a second copy of it.
func rowsSummary(rows [][]any) string {
	if len(rows) == 0 {
		return ""
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		return fmt.Sprintf("%d rows", len(rows))
	}
	digest := sha256.Sum256(encoded)
	return fmt.Sprintf("%d rows · %x", len(rows), digest[:4])
}
