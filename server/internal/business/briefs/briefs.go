package briefs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

const MaxImportRows = 500

type Fields struct {
	Title          *string `json:"title"`
	Body           *string `json:"body"`
	Source         *string `json:"source"`
	Applicability  *string `json:"applicability"`
	EffectiveFrom  *string `json:"effectiveFrom"`
	EffectiveUntil *string `json:"effectiveUntil"`
	Published      *bool   `json:"published"`
}

type Input struct {
	Fields
	GroupID         string `json:"groupId"`
	ExpectedVersion int64  `json:"expectedVersion"`
}

type ImportInput struct {
	GroupID string   `json:"groupId"`
	Rows    []Fields `json:"rows"`
	Preview bool     `json:"preview"`
}

type ImportRow struct {
	Index  int               `json:"index"`
	Status string            `json:"status"`
	Errors map[string]string `json:"errors,omitempty"`
}

type ImportResult struct {
	Rows     []ImportRow `json:"rows"`
	Imported int         `json:"imported"`
}

type GroupAccess interface {
	Access(context.Context, *domain.User, string) (*groups.Access, error)
}

type Service struct {
	repo   *Repo
	groups GroupAccess
}

func New(repo *Repo, groups GroupAccess) *Service { return &Service{repo: repo, groups: groups} }

// List exposes draft metadata only to editors of the requested workspace.
func (s *Service) List(ctx context.Context, actor *domain.User, home, query string, published bool, page, pageSize int) (ListResult, error) {
	home, canEdit, err := s.workspace(ctx, actor, home)
	if err != nil {
		return ListResult{}, err
	}
	return s.repo.list(ctx, actor.ID, home, strings.TrimSpace(query), published || !canEdit, page, pageSize)
}

func (s *Service) ListPublished(ctx context.Context, actor *domain.User, home, query string, page, pageSize int) (ListResult, error) {
	return s.List(ctx, actor, home, query, true, page, pageSize)
}

// Published reads a complete brief in one workspace. Dates are applicability metadata and may
// describe past or future business facts, so published briefs stay discoverable by date and title.
func (s *Service) Published(ctx context.Context, actor *domain.User, home, id string) (*domain.Brief, error) {
	key, err := uuid.Parse(id)
	if err != nil {
		return nil, httpx.ErrNotFound
	}
	home, _, err = s.workspace(ctx, actor, home)
	if err != nil {
		return nil, err
	}
	item, err := s.repo.published(ctx, actor.ID, home, key.String())
	return item, publicError(err)
}

func (s *Service) Get(ctx context.Context, actor *domain.User, id string) (*domain.Brief, error) {
	item, _, err := s.accessible(ctx, actor, id)
	return item, err
}

func (s *Service) Create(ctx context.Context, actor *domain.User, in Input) (*domain.Brief, error) {
	home, canEdit, err := s.workspace(ctx, actor, in.GroupID)
	if err != nil {
		return nil, err
	}
	if !canEdit {
		return nil, httpx.ErrForbidden
	}
	item := domain.Brief{ID: platformdb.NewID(), OwnerID: actor.ID, GroupID: home, Published: true}
	if fields := apply(&item, in.Fields); len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	created, err := s.repo.create(ctx, item)
	return created, publicError(err)
}

func (s *Service) Update(ctx context.Context, actor *domain.User, id string, in Input) (*domain.Brief, error) {
	item, canEdit, err := s.accessible(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if !canEdit {
		return nil, httpx.ErrForbidden
	}
	if in.GroupID != "" && in.GroupID != item.GroupID {
		return nil, httpx.ValidationError(map[string]string{"groupId": "A brief stays in its original workspace."})
	}
	if fields := apply(item, in.Fields); len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	if in.ExpectedVersion == 0 {
		in.ExpectedVersion = item.Version
	}
	saved, err := s.repo.update(ctx, *item, in.ExpectedVersion)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrConflict
	}
	return saved, publicError(err)
}

func (s *Service) Delete(ctx context.Context, actor *domain.User, id string, version int64) error {
	item, canEdit, err := s.accessible(ctx, actor, id)
	if err != nil {
		return err
	}
	if !canEdit {
		return httpx.ErrForbidden
	}
	if version == 0 {
		version = item.Version
	}
	return publicError(s.repo.delete(ctx, item.ID, version))
}

func (s *Service) accessible(ctx context.Context, actor *domain.User, id string) (*domain.Brief, bool, error) {
	key, err := uuid.Parse(id)
	if err != nil {
		return nil, false, httpx.ErrNotFound
	}
	item, err := s.repo.get(ctx, key.String())
	if err != nil {
		return nil, false, publicError(err)
	}
	if actor == nil || item.GroupID == "" && item.OwnerID != actor.ID {
		return nil, false, httpx.ErrNotFound
	}
	_, canEdit, err := s.workspace(ctx, actor, item.GroupID)
	if err != nil {
		return nil, false, err
	}
	if !item.Published && !canEdit {
		return nil, false, httpx.ErrNotFound
	}
	return item, canEdit, nil
}

func (s *Service) workspace(ctx context.Context, actor *domain.User, home string) (string, bool, error) {
	if actor == nil || actor.ID == "" {
		return "", false, httpx.ErrForbidden
	}
	if strings.TrimSpace(home) == "" {
		return "", true, nil
	}
	key, err := uuid.Parse(strings.TrimSpace(home))
	if err != nil {
		return "", false, httpx.ErrNotFound
	}
	access, err := s.groups.Access(ctx, actor, key.String())
	if err != nil {
		return "", false, err
	}
	if !access.CanEnter {
		return "", false, httpx.ErrNotFound
	}
	return key.String(), access.CanEdit, nil
}

func (s *Service) Import(ctx context.Context, actor *domain.User, in ImportInput) (ImportResult, error) {
	home, canEdit, err := s.workspace(ctx, actor, in.GroupID)
	if err != nil {
		return ImportResult{}, err
	}
	if !canEdit {
		return ImportResult{}, httpx.ErrForbidden
	}
	if len(in.Rows) == 0 || len(in.Rows) > MaxImportRows {
		return ImportResult{}, httpx.ValidationError(map[string]string{"rows": fmt.Sprintf("Provide 1 to %d rows.", MaxImportRows)})
	}
	result := ImportResult{Rows: make([]ImportRow, len(in.Rows))}
	entries := make([]importEntry, 0, len(in.Rows))
	positions := make([]int, 0, len(in.Rows))
	keys := make([]string, 0, len(in.Rows))
	seen := map[string]bool{}
	invalid := false
	for index, fields := range in.Rows {
		row := &result.Rows[index]
		row.Index = index
		item := domain.Brief{ID: platformdb.NewID(), Published: true}
		if problems := apply(&item, fields); len(problems) > 0 {
			row.Status, row.Errors = "invalid", problems
			invalid = true
			continue
		}
		key := hex.EncodeToString(fingerprint(item))
		if seen[key] {
			row.Status = "duplicate"
			continue
		}
		seen[key] = true
		row.Status = "ready"
		keys = append(keys, key)
		positions = append(positions, index)
		entries = append(entries, importEntry{Brief: item, Fingerprint: key})
	}
	if len(entries) == 0 {
		return result, nil
	}
	if in.Preview || invalid {
		existing, err := s.repo.existing(ctx, actor.ID, home, keys)
		if err != nil {
			return ImportResult{}, err
		}
		for i, key := range keys {
			if existing[key] {
				result.Rows[positions[i]].Status = "duplicate"
			}
		}
		return result, nil
	}
	inserted, err := s.repo.importBatch(ctx, actor.ID, home, entries)
	if err != nil {
		return ImportResult{}, err
	}
	for i, entry := range entries {
		status := "duplicate"
		if inserted[entry.ID] {
			status = "imported"
			result.Imported++
		}
		result.Rows[positions[i]].Status = status
	}
	return result, nil
}

func apply(item *domain.Brief, in Fields) map[string]string {
	for _, pair := range []struct{ from, to *string }{
		{in.Title, &item.Title}, {in.Source, &item.Source}, {in.Applicability, &item.Applicability},
		{in.EffectiveFrom, &item.EffectiveFrom}, {in.EffectiveUntil, &item.EffectiveUntil},
	} {
		if pair.from != nil {
			*pair.to = strings.TrimSpace(*pair.from)
		}
	}
	if in.Body != nil {
		item.Body = strings.ReplaceAll(strings.ReplaceAll(*in.Body, "\r\n", "\n"), "\r", "\n")
	}
	if in.Published != nil {
		item.Published = *in.Published
	}
	fields := map[string]string{}
	for _, field := range []struct {
		name, value string
		limit       int
		required    bool
	}{
		{"title", item.Title, 200, true}, {"body", item.Body, 20000, true},
		{"source", item.Source, 2048, false}, {"applicability", item.Applicability, 1000, false},
	} {
		switch {
		case field.required && strings.TrimSpace(field.value) == "":
			fields[field.name] = "This field is required."
		case strings.ContainsRune(field.value, 0):
			fields[field.name] = "Remove invalid control characters."
		case utf8.RuneCountInString(field.value) > field.limit:
			fields[field.name] = fmt.Sprintf("Use at most %d characters.", field.limit)
		}
	}
	for key, raw := range map[string]string{"effectiveFrom": item.EffectiveFrom, "effectiveUntil": item.EffectiveUntil} {
		if raw != "" {
			date, err := time.Parse(time.DateOnly, raw)
			if err != nil || date.Year() < 1 || date.Format(time.DateOnly) != raw {
				fields[key] = "Use a valid date in YYYY-MM-DD format."
			}
		}
	}
	if fields["effectiveFrom"] == "" && fields["effectiveUntil"] == "" &&
		item.EffectiveFrom != "" && item.EffectiveUntil != "" && item.EffectiveFrom > item.EffectiveUntil {
		fields["effectiveUntil"] = "The end date must be on or after the start date."
	}
	return fields
}

// Publication status is excluded so importing the same material does not create a second entry.
func fingerprint(item domain.Brief) []byte {
	value := strings.Join([]string{item.Title, item.Body, item.Source, item.Applicability,
		item.EffectiveFrom, item.EffectiveUntil}, "\x00")
	digest := sha256.Sum256([]byte(value))
	return digest[:]
}

func publicError(err error) error {
	switch {
	case errors.Is(err, platformdb.ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, platformdb.ErrConflict):
		return httpx.ErrConflict
	case platformdb.IsUniqueViolation(err):
		return httpx.NewError(http.StatusConflict, "brief_duplicate", "An identical brief already exists in this workspace.")
	default:
		return err
	}
}
