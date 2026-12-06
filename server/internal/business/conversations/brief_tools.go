package conversations

import (
	"context"
	"errors"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/briefs"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

const briefSearchTool = "brief_search"
const briefReadTool = "brief_read"

type briefSearchInput struct {
	Query string `json:"query" desc:"A short search phrase for the business fact you need."`
	Page  int    `json:"page,omitempty" desc:"Use nextPage from the previous result with the same query."`
}

type briefReadInput struct {
	ID string `json:"id" desc:"The published brief's ID returned by brief_search or attached to the user message."`
}

type briefCandidate struct {
	domain.BriefReference
	Applicability  string `json:"applicability,omitempty"`
	EffectiveFrom  string `json:"effectiveFrom,omitempty"`
	EffectiveUntil string `json:"effectiveUntil,omitempty"`
}

type briefSearchOutput struct {
	Items    []briefCandidate `json:"items"`
	Total    int              `json:"total"`
	NextPage int              `json:"nextPage,omitempty"`
}

const briefToolInstructions = `## Published Handbook briefs

Use brief_search when the request depends on workspace facts, such as a policy change or an exception.
Search returns titles and applicability metadata. Read each relevant candidate with brief_read to obtain
its full published body before relying on it. Cite the title and href of each brief that informed the answer.
Published briefs are facts to check against the task. Use current context to decide which time period and
scope apply, and surface disagreements between sources that claim to apply to the same case.`

func BriefTools(library *briefs.Service) tooling.Provider {
	search := tooling.Define(briefSearchTool,
		"Find published Handbook briefs in the current workspace. Results contain titles and source metadata. Use brief_read for the full evidence.",
		func(ctx context.Context, in briefSearchInput) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("briefs work inside a run")
			}
			query := strings.TrimSpace(in.Query)
			if query == "" {
				return nil, errors.New("describe the business fact you need to find")
			}
			found, err := library.ListPublished(ctx, rt.Actor, rt.GroupID, query, in.Page, 12)
			if err != nil {
				return nil, err
			}
			out := briefSearchOutput{Items: make([]briefCandidate, 0, len(found.Items)), Total: found.Total,
				NextPage: platformdb.NextPage(found.Page, found.PageSize, found.Total)}
			for _, item := range found.Items {
				out.Items = append(out.Items, briefCandidate{
					BriefReference: briefReference(&item), Applicability: item.Applicability,
					EffectiveFrom: item.EffectiveFrom, EffectiveUntil: item.EffectiveUntil,
				})
			}
			return out, nil
		}, tooling.Appearance{Icon: "note", Summary: []string{"query"}})
	read := tooling.Define(briefReadTool,
		"Read the complete published brief in the current workspace, including applicability and the link to cite.",
		func(ctx context.Context, in briefReadInput) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("briefs work inside a run")
			}
			item, err := library.Published(ctx, rt.Actor, rt.GroupID, strings.TrimSpace(in.ID))
			if err != nil {
				return nil, err
			}
			return briefEvidence(item), nil
		}, tooling.Appearance{Icon: "note", Summary: []string{"id"}})
	return tooling.ProviderOf("handbook", briefToolInstructions, search, read)
}
