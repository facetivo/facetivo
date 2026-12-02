package compiler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

func (c *queryCompiler) keepLegacyCTE(name, written string, asked queryplan.Bound) string {
	if c.legacy == nil {
		c.legacy = map[string]string{}
	}
	final := name
	for at := 2; ; at++ {
		previous, taken := c.legacy[final]
		_, named := c.ctes[final]
		if !taken && !named {
			break
		}
		if taken && previous == written {
			return final
		}
		final = fmt.Sprintf("%s_%d", name, at)
	}
	c.legacy[final] = written
	c.withs = append(c.withs, queryplan.With[*queryplan.Expr]{Name: final, Body: asked})
	return final
}

// queryFingerprint gives an inline CTE a stable identity within the statement.
func queryFingerprint(question *domain.Question) string {
	encoded, err := json.Marshal(question)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}
