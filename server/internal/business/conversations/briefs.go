package conversations

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

const maxBriefs = 5

// BriefReader checks access to a published Brief in a specific workspace.
type BriefReader interface {
	Published(ctx context.Context, actor *domain.User, groupID, id string) (*domain.Brief, error)
}

func (s *Service) WithBriefs(reader BriefReader) *Service {
	s.briefs = reader
	return s
}

func briefInputError(message string) error {
	return httpx.ValidationError(map[string]string{"briefIds": message})
}

func normalizeBriefIDs(values []string) ([]string, error) {
	if len(values) > maxBriefs {
		return nil, briefInputError(fmt.Sprintf("Select at most %d briefs for a message.", maxBriefs))
	}
	ids := make([]string, 0, len(values))
	for _, value := range values {
		id, err := uuid.Parse(strings.TrimSpace(value))
		if err != nil {
			return nil, briefInputError("Select published briefs from this workspace.")
		}
		name := id.String()
		if !slices.Contains(ids, name) {
			ids = append(ids, name)
		}
	}
	return ids, nil
}

func sameBriefIDs(refs []domain.BriefReference, ids []string) bool {
	return slices.EqualFunc(refs, ids, func(ref domain.BriefReference, id string) bool { return ref.ID == id })
}

func briefUnavailable(err error) bool {
	return errors.Is(err, httpx.ErrNotFound) || errors.Is(err, httpx.ErrForbidden) || errors.Is(err, platformdb.ErrNotFound)
}

func (s *Service) resolveBriefs(ctx context.Context, actor *domain.User, conversation *domain.Conversation, ids []string) ([]domain.BriefEvidence, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if s.briefs == nil {
		return nil, briefInputError("Briefs are not available in this deployment.")
	}
	evidence := make([]domain.BriefEvidence, 0, len(ids))
	for _, id := range ids {
		item, err := s.briefs.Published(ctx, actor, conversation.GroupID, id)
		if briefUnavailable(err) {
			return nil, briefInputError("One or more selected briefs are no longer available in this workspace.")
		}
		if err != nil {
			return nil, err
		}
		evidence = append(evidence, briefEvidence(item))
	}
	// Keep whole brief content within a conservative share of the selected model's context. In
	// particular, multiple long CJK briefs can take many more tokens than the English estimate.
	if conversation.ContextWindow > 0 && utf8.RuneCountInString(briefContextText(evidence)) > conversation.ContextWindow*2/3 {
		return nil, briefInputError("The selected briefs are too long for this model. Choose fewer briefs or a larger context window.")
	}
	return evidence, nil
}

func briefReference(item *domain.Brief) domain.BriefReference {
	space := "me"
	if item.GroupID != "" {
		space = shortBriefRouteID(item.GroupID)
	}
	return domain.BriefReference{
		ID: item.ID, Title: item.Title, Version: item.Version, Source: item.Source,
		Href: "/s/" + space + "/handbook/" + shortBriefRouteID(item.ID) + "?tab=briefs",
	}
}

// shortBriefRouteID mirrors the Workbench URL encoding for UUIDs.
func shortBriefRouteID(id string) string {
	value, err := uuid.Parse(id)
	if err != nil {
		return id
	}
	encoded := base64.RawURLEncoding.EncodeToString(value[:])
	switch encoded[0] {
	case '-':
		return encoded[21:] + encoded[1:21] + "B"
	case '_':
		return encoded[21:] + encoded[1:21] + "C"
	default:
		return encoded
	}
}

func briefEvidence(item *domain.Brief) domain.BriefEvidence {
	return domain.BriefEvidence{
		BriefReference: briefReference(item), Body: item.Body, Applicability: item.Applicability,
		EffectiveFrom: item.EffectiveFrom, EffectiveUntil: item.EffectiveUntil,
	}
}

func briefContextText(evidence []domain.BriefEvidence) string {
	if len(evidence) == 0 {
		return ""
	}
	data, _ := json.Marshal(evidence) // Only strings and integers are encoded here.
	return "[Handbook evidence for this message]\n" + string(data)
}

func historicalBriefText(refs []domain.BriefReference) string {
	if len(refs) == 0 {
		return ""
	}
	// Past messages keep their citation metadata. The Brief was attached only to that turn.
	data, _ := json.Marshal(refs)
	return "[Handbook references attached to this message]\n" + string(data)
}

func (s *Service) currentBriefContext(ctx context.Context, actor *domain.User, conversation *domain.Conversation, history []domain.Message) (string, error) {
	at := turnInHand(history)
	if at == len(history) || len(history[at].Briefs) == 0 || s.briefs == nil {
		return "", nil
	}
	evidence, err := s.repo.BriefEvidence(ctx, history[at].ID)
	if err != nil {
		return "", err
	}
	var available []domain.BriefEvidence
	var unavailable []domain.BriefReference
	for _, item := range evidence {
		_, err := s.briefs.Published(ctx, actor, conversation.GroupID, item.ID)
		if briefUnavailable(err) {
			unavailable = append(unavailable, item.BriefReference)
			continue
		}
		if err != nil {
			return "", err
		}
		available = append(available, item)
	}
	text := briefContextText(available)
	if len(unavailable) > 0 {
		data, _ := json.Marshal(unavailable)
		text = joinSections([]string{text, "[Handbook references unavailable for this message]\n" + string(data)})
	}
	return text, nil
}
