package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

// A column is a name the engine will accept back inside an expression, so the shape is checked
// here rather than left to whichever dialect is on the other end.

// A slug usually comes from a table name, and table names carry underscores: `orders_2024` is a
// slug. Datasource and provider slugs stay dash-only — those are typed, not derived.
var datasetSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,38}[a-z0-9]$`)

// maxDatasetLabelRunes is how long a display name may be. A header is a word or two, and the
// sentence explaining a column is the description — the two are different fields because they are
// different lengths and different readers.
const maxDatasetLabelRunes = 80

// maxDatasetDescriptionRunes matches an agent's description: a couple of sentences saying what the
// column means, not a document.
const maxDatasetDescriptionRunes = 500

// DatasetService is the semantic layer: what a table means, in terms a question can use.
//
// It owns no data. Every row it describes lives in a database the platform does not own, reached
// through a connection it does own — which is why a dataset is scoped to a data source and why
// describing one requires the capability to query it.
type DatasetService struct {
	repo    *Repo
	authz   authorization.Overrides
	groups  groupScope
	sources *SourceService
	// reach is how one question gets to another dataset — a join or a subquery reads a second one.
	// It is a field rather than a direct call so that the resolution can be answered in a test
	// without a database, and in a build it is `loadDataset`.
	reach func(ctx context.Context, actor *domain.User, slug string) (*domain.Dataset, error)
}

func NewDatasets(repo *Repo, authz authorization.Overrides, groups groupScope,
	sources *SourceService) *DatasetService {
	found := &DatasetService{repo: repo, authz: authz, groups: groups, sources: sources}
	found.reach = func(ctx context.Context, actor *domain.User, slug string) (*domain.Dataset, error) {
		return found.loadDatasetMetadata(ctx, actor, slug, "")
	}
	return found
}

// DatasetInput is the whole of a dataset as a page edits it. The children travel with it because
// a column's meaning and the column are one decision: saving the name without the flags would be
// saving half a sentence. A table dataset's rows travel the same way: a grid sends what it holds, not
// a diff, because the row that disappeared is as much a part of the edit as the one that was typed.
type DatasetInput struct {
	// Omitted on update preserves membership. An empty string makes the dataset standalone.
	DomainID     *string            `json:"domainId"`
	Slug         string             `json:"slug"`
	Name         string             `json:"name"`
	DataSourceID string             `json:"dataSourceId"`
	Kind         domain.DatasetKind `json:"kind"`
	Schema       string             `json:"schema"`
	Table        string             `json:"table"`
	Statement    string             `json:"statement"`
	// Rows is the content of a table dataset: what a form edits and a question inlines.
	Rows        [][]any `json:"rows"`
	Description string  `json:"description"`
	// DefaultLocale is the language the columns' display names are written in; empty keeps the
	// platform's, which is what a form that never asked about languages sends.
	DefaultLocale string `json:"defaultLocale"`
	Enabled       *bool  `json:"enabled"`
	Restricted    bool   `json:"restricted"`
	// GroupID files the dataset in a group, which is what the catalogue reads it by and whose
	// conversations are offered it. Empty means personal: its maker's, and offered everywhere they
	// work. It is context rather than access — `restricted` and the grants decide who may ask.
	GroupID *string `json:"groupId"`
	// QueryTimeoutSeconds and AnswerTTLSeconds are this dataset's own bounds. Left out — or zero, which
	// is what an emptied box sends — means the platform's default, and on an update it is also how
	// an override is taken off.
	QueryTimeoutSeconds *int `json:"queryTimeoutSeconds"`
	AnswerTTLSeconds    *int `json:"answerTtlSeconds"`
	// RefreshSeconds is seconds an answer may be served before a refresh is started behind it.
	RefreshSeconds *int `json:"refreshSeconds"`
	// Columns and Measures are pointers because a write may say nothing about them: absent means
	// "leave what is there", an empty list means "there are none". Without the distinction an update
	// that only renames a dataset would silently delete its columns, or its measures if it forgot
	// to send them.
	Columns  *[]domain.DatasetColumn  `json:"columns"`
	Measures *[]domain.DatasetMeasure `json:"measures"`
}

type UpdateDatasetInput struct {
	DatasetInput
	ExpectedVersion int64 `json:"expectedVersion"`
}

// SuggestDatasetInput asks what to prefill: a table to describe, or a statement to ask about.
type SuggestDatasetInput struct {
	DataSourceID string             `json:"dataSourceId"`
	Kind         domain.DatasetKind `json:"kind"`
	Schema       string             `json:"schema"`
	Table        string             `json:"table"`
	Statement    string             `json:"statement"`
}

// List is the catalogue. Whoever may edit datasets sees all of them — a page that manages them
// cannot hide the switched off or the restricted — and everybody else sees what they may ask, which
// is the same rule a question is held to.
func (s *DatasetService) List(ctx context.Context, actor *domain.User,
	p DatasetListParams) (DatasetListResult, error) {
	p, err := s.catalogScope(ctx, actor, p)
	if err != nil {
		return DatasetListResult{}, err
	}
	visible := p.VisibleGroups
	result, err := s.repo.ListDatasets(ctx, p)
	if err != nil {
		return result, err
	}
	ids := make([]string, 0, len(result.Items))
	for _, one := range result.Items {
		ids = append(ids, one.ID)
	}
	groups := visible
	home := ""
	if p.Home != nil {
		home = *p.Home
		groups = nil
		if home != "" {
			groups = []string{home}
		}
	}
	direct, viaGroup, err := s.repo.DatasetReach(ctx, ids, actor.ID, groups)
	if err != nil {
		return result, err
	}
	names, err := s.repo.DatasetGroupNames(ctx, ids)
	if err != nil {
		return result, err
	}
	for index := range result.Items {
		one := &result.Items[index]
		one.GrantedToMe, one.GrantedToGroup = direct[one.ID], viaGroup[one.ID]
		grant := direct[one.ID]
		if home != "" {
			grant = viaGroup[one.ID]
		}
		one.CanQuery = datasetCanQuery(one, actor.ID, visible, grant)
		one.Provenance = datasetProvenance(one, actor.ID, home, names[one.ID])
	}
	return result, nil
}

func (s *DatasetService) catalogScope(ctx context.Context, actor *domain.User, p DatasetListParams) (DatasetListParams, error) {
	if actor == nil {
		return p, httpx.ErrForbidden
	}
	manages, err := authorization.Allow(ctx, s.authz, actor, domain.PermDatasetsUpdate)
	if err != nil {
		return p, err
	}
	if p.Home != nil {
		home := strings.TrimSpace(*p.Home)
		p.Home = &home
		if err := s.requireQueryGroup(ctx, actor, home); err != nil {
			return p, err
		}
	}
	visible, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return p, err
	}
	p.VisibleTo, p.VisibleGroups = "", visible
	if !manages || p.Home != nil {
		p.VisibleTo = actor.ID
	}
	return p, nil
}

func datasetCanQuery(item *domain.Dataset, actorID string, visible []string, grant bool) bool {
	if !item.Enabled {
		return false
	}
	if !item.Restricted || item.CreatedBy == actorID || grant {
		return true
	}
	if item.GroupID != nil {
		for _, id := range visible {
			if *item.GroupID == id {
				return true
			}
		}
	}
	return false
}

func datasetProvenance(item *domain.Dataset, actorID, home, groupName string) *domain.DatasetProvenance {
	owned := home == "" && item.GroupID == nil && item.CreatedBy == actorID
	if item.GroupID != nil {
		owned = home != "" && *item.GroupID == home
	}
	return &domain.DatasetProvenance{GroupName: groupName, Owned: owned}
}

func (s *DatasetService) Get(ctx context.Context, id string) (*domain.Dataset, error) {
	item, err := s.repo.GetDatasetMetadata(ctx, id)
	return item, translateDataset(err)
}

func (s *DatasetService) Read(ctx context.Context, actor *domain.User, id, groupID string,
	management bool) (*domain.Dataset, error) {
	if err := s.requireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, err
	}
	manages, err := authorization.Allow(ctx, s.authz, actor, domain.PermDatasetsUpdate)
	if err != nil {
		return nil, err
	}
	if management && !manages {
		return nil, httpx.ErrForbidden
	}
	var item *domain.Dataset
	if management {
		item, err = s.repo.GetDataset(ctx, id)
	} else {
		item, err = s.repo.GetDatasetMetadata(ctx, id)
	}
	if err != nil {
		return nil, translateDataset(err)
	}
	visible, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	direct, viaGroup, err := s.repo.DatasetReach(ctx, []string{id}, actor.ID, visible)
	if err != nil {
		return nil, err
	}
	if !manages && !datasetCanQuery(item, actor.ID, visible, direct[id] || viaGroup[id]) {
		return nil, httpx.ErrForbidden
	}
	grant := direct[id]
	if groupID != "" {
		_, current, err := s.repo.DatasetReach(ctx, []string{id}, actor.ID, []string{groupID})
		if err != nil {
			return nil, err
		}
		grant, viaGroup = current[id], current
	}
	item.GrantedToMe, item.GrantedToGroup = direct[id], viaGroup[id]
	item.CanQuery = datasetCanQuery(item, actor.ID, visible, grant)
	names, err := s.repo.DatasetGroupNames(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	item.Provenance = datasetProvenance(item, actor.ID, groupID, names[id])
	return item, nil
}

func (s *DatasetService) Create(ctx context.Context, actor *domain.User,
	in DatasetInput) (*domain.Dataset, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	// Column, measure and source declarations govern access; workbench origin does not bypass capabilities.
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDatasetsCreate); err != nil {
		return nil, err
	}
	// A new dataset has to say what it carries; an update may say nothing and mean "unchanged".
	if in.Columns == nil || len(*in.Columns) == 0 {
		return nil, httpx.ValidationError(map[string]string{
			"columns": "A dataset with no columns has nothing to ask about.",
		})
	}
	write, err := s.resolve(ctx, in)
	if err != nil {
		return nil, err
	}
	// Where it was made decides what it will ever be — the console describes a dataset for the
	// platform, which can be granted on later; the workbench builds one for its maker, which is
	// theirs alone. It used to be derived from whether the caller happens to hold the platform's
	// capability, so an owner describing a dataset in the workbench got a platform dataset, and the
	// catalogue could not tell where anything was made.
	write.CreatedBy = actor.ID
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDatasetsCreate); err != nil {
		return nil, err
	}
	// This is the one moment the connection's grant list is consulted: binding a dataset to a
	// connection is a decision about who may read it, and the side that has to hold the grant is
	// the dataset's owner — its group, or the person it belongs to. Afterwards the dataset is the
	// door: readers of it are not asked about the connection again.
	if err := s.bindConnection(ctx, write.DataSourceID, actor.ID, write.GroupID); err != nil {
		return nil, err
	}
	item, err := s.repo.CreateDataset(ctx, write)
	if err != nil {
		return nil, translateDataset(err)
	}
	recordAudit(ctx, s.repo, actor, domain.AuditDataset, item.ID, item.Slug, domain.AuditCreate,
		diff(
			fieldChange{"slug", "", item.Slug},
			fieldChange{"groupId", "", item.GroupID},
			fieldChange{"domainId", "", item.DomainID},
			fieldChange{"restricted", false, item.Restricted},
			fieldChange{"queryTimeoutSeconds", nil, item.QueryTimeoutSeconds},
			fieldChange{"answerTtlSeconds", nil, item.AnswerTTLSeconds},
			fieldChange{"refreshSeconds", nil, item.RefreshSeconds},
		))
	return item, nil
}

func (s *DatasetService) Update(ctx context.Context, actor *domain.User, id string,
	in UpdateDatasetInput) (*domain.Dataset, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	// Ownership grants no declaration edits; updates require management capability.
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDatasetsUpdate); err != nil {
		return nil, err
	}
	existing, err := s.repo.GetDataset(ctx, id)
	if err != nil {
		return nil, translateDataset(err)
	}
	if in.DomainID == nil && existing.DomainID != "" {
		in.DomainID = &existing.DomainID
	}
	write, err := s.resolve(ctx, in.DatasetInput)
	if err != nil {
		return nil, err
	}
	write.CreatedBy = existing.CreatedBy
	// Moving a dataset to another connection is a new binding, and is checked like the first one:
	// against its owner, which is the group it belongs to or the person it was made by — never
	// whoever happens to be holding the pen.
	if err := s.bindConnection(ctx, write.DataSourceID, existing.CreatedBy, write.GroupID); err != nil {
		return nil, err
	}
	item, err := s.repo.UpdateDataset(ctx, id, write, in.ExpectedVersion)
	if err != nil {
		return nil, translateDataset(err)
	}
	// The trail records what the row says now against what it said before: the difference is the
	// change, and a field the editor sent unchanged is not a change.
	recordAudit(ctx, s.repo, actor, domain.AuditDataset, item.ID, item.Slug, domain.AuditUpdate,
		diff(
			fieldChange{"slug", existing.Slug, item.Slug},
			fieldChange{"name", existing.Name, item.Name},
			fieldChange{"kind", existing.Kind, item.Kind},
			fieldChange{"dataSourceId", existing.DataSourceID, item.DataSourceID},
			fieldChange{"schema", existing.Schema, item.Schema},
			fieldChange{"table", existing.Table, item.Table},
			fieldChange{"statement", existing.Statement, item.Statement},
			fieldChange{"description", existing.Description, item.Description},
			fieldChange{"enabled", existing.Enabled, item.Enabled},
			fieldChange{"restricted", existing.Restricted, item.Restricted},
			fieldChange{"groupId", existing.GroupID, item.GroupID},
			fieldChange{"domainId", existing.DomainID, item.DomainID},
			fieldChange{"rows", rowsSummary(existing.Rows), rowsSummary(item.Rows)},
			fieldChange{"queryTimeoutSeconds", existing.QueryTimeoutSeconds, item.QueryTimeoutSeconds},
			fieldChange{"answerTtlSeconds", existing.AnswerTTLSeconds, item.AnswerTTLSeconds},
			fieldChange{"refreshSeconds", existing.RefreshSeconds, item.RefreshSeconds},
		))
	return item, nil
}

func (s *DatasetService) Delete(ctx context.Context, actor *domain.User, id string,
	expectedVersion int64) error {
	if actor == nil {
		return httpx.ErrForbidden
	}
	existing, err := s.repo.GetDataset(ctx, id)
	if err != nil {
		return translateDataset(err)
	}
	owns, err := s.ownsDataset(ctx, existing, actor)
	if err != nil {
		return err
	}
	if !owns {
		if err := authorization.Require(ctx, s.authz, actor, domain.PermDatasetsDelete); err != nil {
			return err
		}
	}
	if err := s.repo.DeleteDataset(ctx, id, expectedVersion); err != nil {
		return translateDataset(err)
	}
	recordAudit(ctx, s.repo, actor, domain.AuditDataset, existing.ID, existing.Slug, domain.AuditDelete, nil)
	return nil
}

func (s *DatasetService) Suggest(ctx context.Context, actor *domain.User,
	in SuggestDatasetInput) ([]domain.DatasetColumn, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesUpdate); err != nil {
		return nil, err
	}
	item, err := s.repo.GetDataSource(ctx, in.DataSourceID)
	if err != nil {
		return nil, err
	}

	var columns []datasource.Column
	switch in.Kind {
	case domain.DatasetVirtual:
		if strings.TrimSpace(in.Statement) == "" {
			return nil, httpx.ValidationError(map[string]string{
				"statement": "A virtual dataset is a query: write it first.",
			})
		}
		columns, err = s.sources.StatementColumns(ctx, actor, item.Slug, in.Statement)
	case domain.DatasetPhysical:
		table := strings.TrimSpace(in.Table)
		if table == "" {
			return nil, httpx.ValidationError(map[string]string{
				"table": "A physical dataset is a table: name it first.",
			})
		}
		if schema := strings.TrimSpace(in.Schema); schema != "" {
			table = schema + "." + table
		}
		columns, err = s.sources.TableColumns(ctx, actor, item.Slug, table)
	default:
		return nil, httpx.ValidationError(map[string]string{
			"kind": "A dataset is either a table or a query.",
		})
	}
	if err != nil {
		return nil, err
	}

	return suggestDatasetColumns(columns)
}

func suggestDatasetColumns(columns []datasource.Column) ([]domain.DatasetColumn, error) {
	if len(columns) > maxDatasetColumnNodes {
		return nil, fmt.Errorf("Column schemas may contain at most %d nodes.", maxDatasetColumnNodes)
	}
	suggested := make([]domain.DatasetColumn, 0, len(columns))
	nodes := 0
	for position, column := range columns {
		shape := column.Shape
		if shape == nil {
			shape = &datasource.TypeShape{Kind: column.DataType, NativeType: column.Type}
		}
		suggestion, err := suggestTypeShape(*shape, false, 1, &nodes)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", column.Name, err)
		}
		suggestion.Name, suggestion.NativeType, suggestion.Position = column.Name, column.Type, position
		suggested = append(suggested, suggestion)
	}
	return suggested, nil
}

// Saving must preserve the user's declarations rather than reapply type-based suggestions.
func suggestTypeShape(shape datasource.TypeShape, key bool, depth int, nodes *int) (domain.DatasetColumn, error) {
	if depth > maxDatasetColumnDepth || *nodes >= maxDatasetColumnNodes {
		return domain.DatasetColumn{}, fmt.Errorf("Column schema exceeds %d levels or %d nodes.", maxDatasetColumnDepth, maxDatasetColumnNodes)
	}
	*nodes++
	column := domain.DatasetColumn{NativeType: shape.NativeType, DataType: shape.Kind, Format: []byte("{}")}
	if key {
		return column, nil
	}
	column.Temporal, column.Dimension, column.Aggregatable = meaningOf(shape.Kind)
	column.Filterable = column.Temporal || column.Dimension || column.Aggregatable || isSet(shape.Kind)
	if shape.Fields != nil {
		if len(shape.Fields) > maxDatasetColumnNodes-*nodes {
			return column, fmt.Errorf("Column schemas may contain at most %d nodes.", maxDatasetColumnNodes)
		}
		column.Fields = make([]domain.DatasetColumn, 0, len(shape.Fields))
		for position, field := range shape.Fields {
			child, err := suggestTypeShape(field.Type, false, depth+1, nodes)
			if err != nil {
				return column, err
			}
			child.Name, child.Position = field.Name, position
			column.Fields = append(column.Fields, child)
		}
	}
	for _, child := range []struct {
		source *datasource.TypeShape
		dest   **domain.DatasetColumn
		key    bool
	}{
		{shape.Element, &column.Element, false}, {shape.Key, &column.Key, true}, {shape.Value, &column.Value, false},
	} {
		if child.source == nil {
			continue
		}
		nested, err := suggestTypeShape(*child.source, child.key, depth+1, nodes)
		if err != nil {
			return column, err
		}
		*child.dest = &nested
	}
	return column, nil
}

// PreviewInput asks what a dataset would return, before it exists: a table, or a query.
type PreviewInput struct {
	DataSourceID string             `json:"dataSourceId"`
	Kind         domain.DatasetKind `json:"kind"`
	Schema       string             `json:"schema"`
	Table        string             `json:"table"`
	Statement    string             `json:"statement"`
	Limit        int                `json:"limit"`
}

// previewRow is what one look at a dataset may return: the first rows, and nothing kept.
const previewRows = 20

// Preview runs the dataset as the platform would — the table, or the query wrapped as a subquery —
// and hands back the first rows. It exists so a virtual dataset can be seen before it is saved:
// reading the columns proves the SQL parses, not that it returns what somebody meant.
func (s *DatasetService) Preview(ctx context.Context, actor *domain.User,
	in PreviewInput) (*domain.QueryResult, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesUpdate); err != nil {
		return nil, err
	}
	item, err := s.repo.GetDataSource(ctx, in.DataSourceID)
	if err != nil {
		return nil, translateDataset(err)
	}
	limit := in.Limit
	if limit <= 0 || limit > 200 {
		limit = previewRows
	}

	var statement string
	switch in.Kind {
	case domain.DatasetPhysical:
		table := strings.TrimSpace(in.Table)
		if schema := strings.TrimSpace(in.Schema); schema != "" {
			table = schema + "." + table
		}
		if !previewTablePattern.MatchString(table) {
			return nil, httpx.ValidationError(map[string]string{
				"table": "That is not a table name this platform will read.",
			})
		}
		statement = fmt.Sprintf("SELECT * FROM %s LIMIT %d", table, limit)
	case domain.DatasetVirtual:
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(in.Statement), ";"))
		if inner == "" {
			return nil, httpx.ValidationError(map[string]string{
				"statement": "There is nothing to preview yet.",
			})
		}
		statement = fmt.Sprintf("SELECT * FROM (%s) AS dataset_preview LIMIT %d", inner, limit)
	default:
		return nil, httpx.ValidationError(map[string]string{
			"kind": "A dataset is either a table or a query.",
		})
	}
	result, err := s.sources.Query(ctx, actor, "", sourceUser, item.Slug, statement)
	if err != nil {
		// The engine's words, not ours: "relation \"nowhere\" does not exist" is the answer somebody
		// editing a query needs, and it is the same refusal the query itself would get.
		return nil, httpx.NewError(http.StatusBadRequest, "preview_failed", err.Error())
	}
	return result, nil
}

// Reachable is what this person may ask, which is the list `dataset_list` hands a run.
//
// The capability comes first for the same reason it does on a question: asking a dataset is one
// door, and the list of what is behind it is not a way of opening it.
func (s *DatasetService) Reachable(ctx context.Context,
	actor *domain.User, groupID string) ([]domain.DatasetSummary, error) {
	visible, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	return s.repo.ReachableDatasets(ctx, actor.ID, groupID, visible)
}

// Describe reads one dataset as a question author needs it: the meaning of its columns and the
// numbers it declares. The same two checks a question goes through, because a description of a
// dataset somebody may not ask is a description of somebody else's table.
func (s *DatasetService) Describe(ctx context.Context, actor *domain.User,
	slug string) (*domain.Dataset, error) {
	if err := s.requireQueryGroup(ctx, actor, ""); err != nil {
		return nil, err
	}
	item, err := s.reach(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	metadata := *item
	metadata.Rows = nil
	return &metadata, nil
}

// Grants is who may query one dataset, on top of who may reach its connection.
func (s *DatasetService) Grants(ctx context.Context, actor *domain.User,
	id string) ([]domain.DatasourceGrant, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDatasetsUpdate); err != nil {
		return nil, err
	}
	if _, err := s.repo.GetDataset(ctx, id); err != nil {
		return nil, translateDataset(err)
	}
	return s.repo.DatasetGrants(ctx, id)
}

// SetGrants writes the whole list. Same shape as the connection's, for the same reason: a page
// showing four names and a request that says "these four" is one decision.
func (s *DatasetService) SetGrants(ctx context.Context, actor *domain.User, id string,
	grants []domain.DatasourceGrant) ([]domain.DatasourceGrant, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDatasetsUpdate); err != nil {
		return nil, err
	}
	item, err := s.repo.GetDataset(ctx, id)
	if err != nil {
		return nil, translateDataset(err)
	}

	users, groups := make([]string, 0, len(grants)), make([]string, 0, len(grants))
	for _, grant := range grants {
		if strings.TrimSpace(grant.PrincipalID) == "" {
			return nil, httpx.ValidationError(map[string]string{
				"grants": "Every grant needs somebody to grant it to.",
			})
		}
		switch grant.PrincipalType {
		case domain.PrincipalUser:
			users = append(users, grant.PrincipalID)
		case domain.PrincipalGroup:
			groups = append(groups, grant.PrincipalID)
		default:
			return nil, httpx.ValidationError(map[string]string{
				"grants": "A grant goes to a person or to a group.",
			})
		}
	}
	found, err := s.groups.PrincipalsExist(ctx, users, groups)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, httpx.ValidationError(map[string]string{
			"grants": "One of those accounts or groups does not exist.",
		})
	}

	before, err := s.repo.DatasetGrants(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReplaceDatasetGrants(ctx, item.ID, actor.ID, grants); err != nil {
		return nil, err
	}
	after, err := s.repo.DatasetGrants(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	// Grants are their own action: who may read a dataset is a decision, and folding it into "the
	// fields changed" would bury the one change somebody is most likely to be asked about.
	recordAudit(ctx, s.repo, actor, domain.AuditDataset, item.ID, item.Slug, domain.AuditGrants,
		diff(fieldChange{"grants", before, after}))
	return after, nil
}

// bindConnection decides whether a dataset may live on a connection: the dataset's owner has to be
// able to read that connection, because from then on the dataset is what stands in for it.
//
// The owner and not the editor: a group's dataset carries the group's grant, and a person who
// happens to have a grant of their own does not lend it to the group by editing the dataset. That
// is the difference between a dataset that reflects who it belongs to and one that quietly widens
// as people pass through.
func (s *DatasetService) bindConnection(ctx context.Context, datasourceID, createdBy, groupID string) error {
	// A table dataset keeps its rows here, so there is no connection to hold a grant for.
	if strings.TrimSpace(datasourceID) == "" {
		return nil
	}
	source, err := s.repo.GetDataSource(ctx, datasourceID)
	if err != nil {
		return translateDataset(err)
	}
	if !source.Restricted {
		return nil
	}
	owner := ownerOf(groupID, createdBy)
	allowed, err := s.repo.CanQueryDatasourceFor(ctx, source.ID, owner.kind, owner.id)
	if err != nil {
		return err
	}
	if allowed {
		return nil
	}
	return httpx.ValidationError(map[string]string{
		"dataSourceId": fmt.Sprintf("this dataset belongs to a side that may not read data source "+
			"%q, so it cannot be built on it", source.Slug),
	})
}

// ownsDataset grants deletion, not declaration edits: the maker, or a member of the space it was
// made in.
func (s *DatasetService) ownsDataset(ctx context.Context, item *domain.Dataset,
	actor *domain.User) (bool, error) {
	if item == nil || actor == nil {
		return false, nil
	}
	if item.CreatedBy == actor.ID {
		return true, nil
	}
	// A dataset made for a group belongs to that group, so its members look after it too.
	if item.GroupID == nil {
		return false, nil
	}
	return s.groups.IsMember(ctx, *item.GroupID, actor.ID)
}

// noZero turns a cleared box into no override: zero is not a wall clock and not a lifetime, it is the
// absence of one, and a row that stored it would be a row that refused to run or never reused.
// groupOf is the group a write names, as the store wants it: empty rather than nil for "personal".
// An empty string would be read as an id, and the column would refuse it as a malformed uuid.
func groupOf(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func noZero(value *int) *int {
	if value == nil || *value == 0 {
		return nil
	}
	return value
}

// resolve checks one dataset's whole state and turns it into what the store writes.
func (s *DatasetService) resolve(ctx context.Context, in DatasetInput) (DatasetWrite, error) {
	fields := map[string]string{}
	slug := strings.TrimSpace(in.Slug)
	if !datasetSlugPattern.MatchString(slug) {
		fields["slug"] = "Three to forty characters: lowercase letters, digits, dots, dashes and underscores."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		fields["name"] = "Give it a name somebody would say out loud."
	}
	domainID := ""
	if in.DomainID != nil && strings.TrimSpace(*in.DomainID) != "" {
		id, err := uuid.Parse(strings.TrimSpace(*in.DomainID))
		if err != nil {
			return DatasetWrite{}, httpx.ValidationError(map[string]string{"domainId": "Select a dataset domain."})
		}
		domainID = id.String()
		source, err := s.domainConnection(ctx, domainID)
		if errors.Is(err, sql.ErrNoRows) {
			return DatasetWrite{}, httpx.ValidationError(map[string]string{"domainId": "That dataset domain no longer exists."})
		}
		if err != nil {
			return DatasetWrite{}, err
		}
		if in.Kind != domain.DatasetTable {
			if in.DataSourceID != "" && in.DataSourceID != source {
				return DatasetWrite{}, httpx.ValidationError(map[string]string{"dataSourceId": "Use the dataset domain's connection."})
			}
			in.DataSourceID = source
		}
	}
	// The connection is read here for two reasons: to refuse an id that names nothing, and to know
	// whether it has a default database for the dataset to lean on. A connection may leave that name
	// empty and cover a whole cluster, and then every table it describes has to say which database it
	// lives in — a statement with no qualifier on such a connection has nothing to resolve against.
	var connection *domain.DataSource
	if in.Kind == domain.DatasetTable {
		// Rows of its own: there is no connection to pick and nothing to resolve a table name against.
	} else if strings.TrimSpace(in.DataSourceID) == "" {
		fields["dataSourceId"] = "Pick the connection this dataset lives in."
	} else if item, err := s.repo.GetDataSource(ctx, in.DataSourceID); err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			fields["dataSourceId"] = "That connection does not exist."
		} else {
			return DatasetWrite{}, err
		}
	} else {
		connection = item
	}

	write := DatasetWrite{
		DomainID:     domainID,
		Slug:         slug,
		Name:         name,
		DataSourceID: in.DataSourceID,
		Kind:         in.Kind,
		Schema:       strings.TrimSpace(in.Schema),
		Table:        strings.TrimSpace(in.Table),
		Statement:    strings.TrimSpace(in.Statement),
		Rows:         in.Rows,
		Description:  strings.TrimSpace(in.Description),
		Enabled:      in.Enabled == nil || *in.Enabled,
		Restricted:   in.Restricted,

		GroupID:             groupOf(in.GroupID),
		QueryTimeoutSeconds: noZero(in.QueryTimeoutSeconds),
		AnswerTTLSeconds:    noZero(in.AnswerTTLSeconds),
		RefreshSeconds:      noZero(in.RefreshSeconds),
	}
	// Two bounds, checked here rather than at the database so the sentence names the field. Zero is
	// not an error: it is the same answer as an empty box, which is "whatever the platform says".
	if in.QueryTimeoutSeconds != nil && *in.QueryTimeoutSeconds != 0 &&
		(*in.QueryTimeoutSeconds < 1 || *in.QueryTimeoutSeconds > 3600) {
		fields["queryTimeoutSeconds"] = "A wall clock between one second and one hour, in seconds; leave it out for the platform's default."
	}
	if in.AnswerTTLSeconds != nil && *in.AnswerTTLSeconds != 0 &&
		(*in.AnswerTTLSeconds < 1 || *in.AnswerTTLSeconds > 86_400) {
		fields["answerTtlSeconds"] = "Seconds an answer may be reused, at most a day; leave it out for the platform's default."
	}
	if in.RefreshSeconds != nil && *in.RefreshSeconds != 0 && (*in.RefreshSeconds < 1 || *in.RefreshSeconds > 86_400) {
		fields["refresh"] = "Seconds an answer may be served before it is refreshed, at most a day; leave it out to never refresh."
	}
	// The language the display names are written in. Defaulted rather than required, because a
	// dataset with no labels in any language has nothing to be written in, and a form that has
	// never heard of languages should not have to answer the question.
	write.DefaultLocale = strings.ToLower(strings.TrimSpace(in.DefaultLocale))
	if write.DefaultLocale == "" {
		write.DefaultLocale = domain.DefaultContentLocale
	}
	if !domain.IsContentLocale(write.DefaultLocale) {
		fields["defaultLocale"] = "Pick one of the interface languages this build supports."
	}

	switch in.Kind {
	case domain.DatasetPhysical:
		switch {
		case write.Table == "":
			fields["table"] = "A physical dataset is a table: name it."
		case write.Schema == "" && connection != nil && connection.Database == "":
			fields["schema"] = "This connection has no default database, so the table has to say which one it lives in."
		}
		write.Statement = ""
	case domain.DatasetVirtual:
		if write.Statement == "" {
			fields["statement"] = "A virtual dataset is a query: write it."
		}
		write.Table, write.Schema = "", ""
	case domain.DatasetTable:
		write.DataSourceID, write.Table, write.Schema, write.Statement = "", "", "", ""
		// The rows are checked against what the caller declared, not against the normalised columns:
		// names and formats are settled further down, but the count and the kinds are already known.
		columns := []domain.DatasetColumn{}
		if in.Columns != nil {
			columns = *in.Columns
		}
		for field, message := range checkTableRows(columns, write.Rows) {
			fields[field] = message
		}
	default:
		fields["kind"] = "A dataset is either a table or a query."
	}

	if in.Columns != nil && len(*in.Columns) == 0 {
		fields["columns"] = "A dataset with no columns has nothing to ask about."
	}
	given := []domain.DatasetColumn{}
	if in.Columns != nil {
		given = *in.Columns
	}
	columns, err := normalizeDatasetColumns(given)
	if err != nil {
		fields["columns"] = err.Error()
	}

	givenMeasures := []domain.DatasetMeasure{}
	if in.Measures != nil {
		givenMeasures = *in.Measures
	}
	measures := make([]domain.DatasetMeasure, 0, len(givenMeasures))
	seenMeasure := make(map[string]bool, len(givenMeasures))
	for position, measure := range givenMeasures {
		measure.Name = strings.TrimSpace(measure.Name)
		measure.Expression = strings.TrimSpace(measure.Expression)
		switch {
		case !dialect.PlainName(measure.Name):
			fields["measures"] = fmt.Sprintf("%q is not a measure name.", measure.Name)
			continue
		case seenMeasure[strings.ToLower(measure.Name)]:
			fields["measures"] = fmt.Sprintf("Two measures are both called %q.", measure.Name)
			continue
		case measure.Expression == "":
			fields["measures"] = fmt.Sprintf("Measure %q has no expression.", measure.Name)
			continue
		}
		seenMeasure[strings.ToLower(measure.Name)] = true
		labels, problem := domain.NormalizeContent(measure.Labels, maxDatasetLabelRunes)
		if problem != "" {
			fields["measures"] = fmt.Sprintf("%q: %s", measure.Name, problem)
			continue
		}
		measure.Labels = labels
		description, problem := domain.NormalizeContent(measure.Description, maxDatasetDescriptionRunes)
		if problem != "" {
			fields["measures"] = fmt.Sprintf("%q: %s", measure.Name, problem)
			continue
		}
		measure.Description = description
		measure.Position = position
		measures = append(measures, measure)
	}

	if len(fields) > 0 {
		return DatasetWrite{}, httpx.ValidationError(fields)
	}
	// Only what the write named is written: a body without `columns` does not mean "no columns".
	if in.Columns != nil {
		write.Columns = &columns
	}
	if in.Measures != nil {
		write.Measures = &measures
	}
	return write, nil
}

const (
	maxDatasetColumnDepth = 64
	maxDatasetColumnNodes = 4096
)

func hasColumnSchema(column domain.DatasetColumn) bool {
	return column.Fields != nil || column.Element != nil || column.Key != nil || column.Value != nil
}

func normalizeDatasetColumns(given []domain.DatasetColumn) ([]domain.DatasetColumn, error) {
	if len(given) > maxDatasetColumnNodes {
		return nil, fmt.Errorf("Column schemas may contain at most %d nodes.", maxDatasetColumnNodes)
	}
	columns := make([]domain.DatasetColumn, 0, len(given))
	seen := make(map[string]bool, len(given))
	nodes := 0
	for position, column := range given {
		name := strings.TrimSpace(column.Name)
		if seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("Two columns are both called %q.", name)
		}
		seen[strings.ToLower(name)] = true
		explicit := hasColumnSchema(column) || column.DataType == "struct" || column.DataType == "map"
		normalized, err := normalizeDatasetColumn(column, "column", name, explicit, 1, &nodes)
		if err != nil {
			return nil, err
		}
		normalized.Position = position
		columns = append(columns, normalized)
	}
	return columns, nil
}

// Roles constrain local names and usage; explicit types must not restore disabled permissions.
func normalizeDatasetColumn(column domain.DatasetColumn, role, location string,
	explicit bool, depth int, nodes *int) (domain.DatasetColumn, error) {
	if depth > maxDatasetColumnDepth {
		return column, fmt.Errorf("%s: Column schemas may have at most %d levels.", location, maxDatasetColumnDepth)
	}
	*nodes++
	if *nodes > maxDatasetColumnNodes {
		return column, fmt.Errorf("%s: Column schemas may contain at most %d nodes.", location, maxDatasetColumnNodes)
	}
	column.Name = strings.TrimSpace(column.Name)
	column.NativeType = strings.TrimSpace(column.NativeType)
	column.DataType = strings.TrimSpace(column.DataType)
	column.Expression = strings.TrimSpace(column.Expression)
	// A null round-trips through JSON as `null`, so both shapes mean "nothing was said".
	if noFormat(column.Format) {
		column.Format = []byte("{}")
	}
	if role == "column" || role == "field" {
		if !dialect.PlainName(column.Name) {
			return column, fmt.Errorf("%s: %q is not a column name.", location, column.Name)
		}
	} else if column.Name != "" {
		return column, fmt.Errorf("%s: %s nodes must be anonymous.", location, role)
	}
	if role != "column" && column.Expression != "" {
		return column, fmt.Errorf("%s: Child nodes cannot declare Expression.", location)
	}
	if column.DataType != "struct" && column.DataType != "map" && !datasource.KnownType(column.DataType) {
		return column, fmt.Errorf("%s: %q has no kind. One of %s, struct, map.",
			location, column.Name, strings.Join(datasource.Types(), ", "))
	}
	if role == "key" {
		format, err := readFormat(column.Format)
		if err != nil {
			return column, fmt.Errorf("%s: Key format is invalid: %w", location, err)
		}
		if format == nil {
			return column, fmt.Errorf("%s: Key format must be a JSON object.", location)
		}
		if column.Temporal || column.Dimension || column.Filterable || column.Aggregatable || column.AllowMapKeys ||
			len(format) > 0 || len(column.Labels) > 0 || len(column.Description) > 0 ||
			len(column.Tags) > 0 || column.Position != 0 || hasColumnSchema(column) {
			return column, fmt.Errorf("%s: Key nodes accept only types, not usage, permission or display declarations.", location)
		}
		switch column.DataType {
		case datasource.TypeText, datasource.TypeNumber, datasource.TypeBoolean,
			datasource.TypeDate, datasource.TypeTime, datasource.TypeDateTime, datasource.TypeInstant:
			column.Format = []byte("{}")
			return column, nil
		default:
			return column, fmt.Errorf("%s: Map Key must be a scalar type.", location)
		}
	}

	structured := hasColumnSchema(column)
	switch column.DataType {
	case "struct":
		if (column.Fields != nil && len(column.Fields) == 0) || column.Element != nil || column.Key != nil || column.Value != nil {
			return column, fmt.Errorf("%s: Struct Fields must be nonempty or entirely unknown; structs cannot declare Element, Key or Value.", location)
		}
	case "array":
		if column.Fields != nil || column.Key != nil || column.Value != nil {
			return column, fmt.Errorf("%s: Array accepts only Element.", location)
		}
	case "map":
		if column.Fields != nil || column.Element != nil || (column.Key == nil) != (column.Value == nil) {
			return column, fmt.Errorf("%s: Map Key and Value must both be declared or both be unknown.", location)
		}
	default:
		if structured {
			return column, fmt.Errorf("%s: %s cannot declare Fields, Element, Key or Value.", location, column.DataType)
		}
	}
	// Missing metadata is opaque, not a license to infer children from NativeType.
	unknown := !structured && (column.DataType == "struct" || column.DataType == "map" ||
		(column.DataType == "array" && (explicit || role != "column")))
	if unknown && (column.Temporal || column.Dimension || column.Filterable || column.Aggregatable || column.AllowMapKeys) {
		return column, fmt.Errorf("%s: Unknown container schemas cannot declare temporal, dimension, filterable, aggregatable or AllowMapKeys.", location)
	}
	if explicit {
		_, legacyMap := datasource.MapShapeOf(column.DataType)
		if column.AllowMapKeys && column.DataType != "map" && !legacyMap {
			return column, fmt.Errorf("%s: AllowMapKeys applies only to maps.", location)
		}
		if column.Temporal && (column.DataType == "struct" || column.DataType == "array" || column.DataType == "map" || legacyMap) {
			return column, fmt.Errorf("%s: Containers cannot be declared temporal.", location)
		}
	} else if message := mapFlagConflict(column); message != "" {
		return column, fmt.Errorf("%s: %s", location, message)
	}
	if message := stateFlagConflict(column); message != "" {
		return column, fmt.Errorf("%s: %s", location, message)
	}
	format, err := readFormat(column.Format)
	if err != nil {
		return column, fmt.Errorf("%s: the format is not a JSON object: %w", location, err)
	}
	if explicit && format == nil {
		return column, fmt.Errorf("%s: format must be a JSON object.", location)
	}
	switch {
	case isMoment(column.DataType):
		if !explicit {
			column.Temporal = true
		}
		if message := checkZone(column, format); message != "" {
			return column, fmt.Errorf("%s: %s", location, message)
		}
	case !column.Temporal:
		column.Format = []byte("{}")
	default:
		if message := checkTimeFormat(column, format); message != "" {
			return column, fmt.Errorf("%s: %s", location, message)
		}
	}
	if !explicit {
		column = flagsThatFollow(column)
	}
	labels, problem := domain.NormalizeContent(column.Labels, maxDatasetLabelRunes)
	if problem != "" {
		return column, fmt.Errorf("%s: %s", location, problem)
	}
	column.Labels = labels
	description, problem := domain.NormalizeContent(column.Description, maxDatasetDescriptionRunes)
	if problem != "" {
		return column, fmt.Errorf("%s: %s", location, problem)
	}
	column.Description = description

	if column.Fields != nil {
		if len(column.Fields) > maxDatasetColumnNodes-*nodes {
			return column, fmt.Errorf("%s: Column schemas may contain at most %d nodes.", location, maxDatasetColumnNodes)
		}
		children := make([]domain.DatasetColumn, 0, len(column.Fields))
		seen := make(map[string]bool, len(column.Fields))
		for position, child := range column.Fields {
			name := strings.TrimSpace(child.Name)
			if seen[strings.ToLower(name)] {
				return column, fmt.Errorf("%s: Two STRUCT fields are both called %q.", location, name)
			}
			seen[strings.ToLower(name)] = true
			normalized, err := normalizeDatasetColumn(child, "field", location+".fields."+name, true, depth+1, nodes)
			if err != nil {
				return column, err
			}
			normalized.Position = position
			children = append(children, normalized)
		}
		column.Fields = children
	}
	for _, child := range []struct {
		role string
		node **domain.DatasetColumn
	}{
		{"element", &column.Element}, {"key", &column.Key}, {"value", &column.Value},
	} {
		if *child.node == nil {
			continue
		}
		normalized, err := normalizeDatasetColumn(**child.node, child.role, location+"."+child.role, true, depth+1, nodes)
		if err != nil {
			return column, err
		}
		*child.node = &normalized
	}
	return column, nil
}

// translateDataset is the one place store errors become answers: a slug somebody already took is
// a field to fix, a version that moved is a reload, and a row that is gone is a 404.
func translateDataset(err error) error {
	switch {
	case errors.Is(err, ErrDatasetSlugTaken):
		return httpx.ValidationError(map[string]string{"slug": "This slug is already in use."})
	case errors.Is(err, platformdb.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return httpx.ErrNotFound
	default:
		return err
	}
}

// How a time is stored in a column whose type does not say. A layout is a Go layout — written the
// way the value looks, so `20060102` needs no vocabulary to read — and an epoch needs its unit.
const (
	timeKindLayout = "layout"
	timeKindEpoch  = "epoch"
)

// A preview reads a table by name, so the name is checked the same way the schema statements check
// theirs: letters, digits, underscores, dollars and a single dot.
var previewTablePattern = regexp.MustCompile(`^[A-Za-z0-9_$]+(\.[A-Za-z0-9_$]+)?$`)

var (
	epochUnits = map[string]bool{"s": true, "ms": true, "us": true, "ns": true}
	// Any of these makes a layout a layout rather than a piece of text: they are Go's reference
	// values, and one of them being present is what says "this describes a time".
	layoutParts = []string{"2006", "06", "01", "02", "15", "03", "04", "05", "Jan", "January",
		"Mon", "Monday", "PM", "pm", "Z07", "-0700", ".000", ".999"}
)

// hasLayoutPart says whether a string is a layout at all. Deliberately not a full parser: whether
// the fields run in time order is the editor's to warn about — out of order, a range filter returns
// the wrong rows, which is a correctness question and not one this check can settle — and the
// person may have a reason the platform does not know.
func hasLayoutPart(layout string) bool {
	for _, part := range layoutParts {
		if strings.Contains(layout, part) {
			return true
		}
	}
	return false
}

// isMoment is whether a column holds a point in time, by its classification rather than by the
// spelling of the engine's name for it. `timestamptz`, `DATETIME` and a Go layout on a varchar all
// answer yes; `int8` and `varchar` answer no until somebody says the value is one.
func isMoment(dataType string) bool {
	switch dataType {
	case datasource.TypeDate, datasource.TypeTime, datasource.TypeDateTime, datasource.TypeInstant:
		return true
	}
	return false
}

// readFormat is the bag, or an error when it is not an object at all.
func readFormat(raw json.RawMessage) (map[string]any, error) {
	format := map[string]any{}
	if len(raw) == 0 {
		return format, nil
	}
	if err := json.Unmarshal(raw, &format); err != nil {
		return nil, err
	}
	return format, nil
}

// checkTimeFormat is what a declared time has to say: how it is stored, and in which zone it is
// meant. The zone is optional — a warehouse often stores UTC and means UTC — but a layout or a
// unit is not, because that is the shape every filter on the column has to be written in.
func checkTimeFormat(column domain.DatasetColumn, format map[string]any) string {
	kind, _ := format["kind"].(string)
	switch kind {
	case timeKindLayout:
		layout, _ := format["layout"].(string)
		if !hasLayoutPart(layout) {
			return fmt.Sprintf(
				"%q is a time stored as %q: write the layout it is stored in, for instance 2006-01-02.",
				column.Name, column.NativeType)
		}
	case timeKindEpoch:
		unit, _ := format["unit"].(string)
		if !epochUnits[unit] {
			return fmt.Sprintf(
				"%q is an epoch: say whether it counts seconds, milliseconds, microseconds or nanoseconds.",
				column.Name)
		}
	default:
		return fmt.Sprintf(
			"%q is a time stored as %q: say whether it is a layout or an epoch.",
			column.Name, column.NativeType)
	}
	return ""
}

// checkZone is what a reading still has to answer once its type is known: which clock wrote it. A
// zone is a name — `Asia/Shanghai`, `UTC` — because that is what every engine is given and what the
// platform can look up. An offset is not a name: an engine reads `+08:00` as a POSIX zone and moves
// the value the other way, which is a wrong answer nobody sees.
func checkZone(column domain.DatasetColumn, format map[string]any) string {
	zone, _ := format["tz"].(string)
	if strings.TrimSpace(zone) == "" {
		return ""
	}
	if _, err := time.LoadLocation(strings.TrimSpace(zone)); err != nil {
		return fmt.Sprintf(
			"%q is a reading written by a clock: name that zone, for instance Asia/Shanghai.", column.Name)
	}
	return ""
}

// meaningOf is what a type suggests, before anybody says otherwise. Deliberately one-sided:
// a numeric column is offered as a quantity and not as a dimension, because an amount in a result
// is rarely the answer, and the flag is editable — the stored answer always wins.
//
// A time suggests all three: a point in time is filtered by, shown raw and aggregated (min, max)
// as a matter of course. The grain it is bucketed into is a query-time decision, not a property.
func meaningOf(dataType string) (temporal, dimension, aggregatable bool) {
	switch dataType {
	case datasource.TypeDate, datasource.TypeTime, datasource.TypeDateTime, datasource.TypeInstant:
		return true, true, true
	case datasource.TypeNumber:
		return false, false, true
	case datasource.TypeText, datasource.TypeBoolean:
		return false, true, false
	}
	// An aggregate state is not a value, and json/array are not things a group is made of: all of
	// them are listed and described, and none of them may be picked.
	return false, false, false
}

// mapFlagConflict keeps the value kind's decision from silently rewriting a form. A map's flags
// describe what a lookup releases, so the reader has no flag to set; saying so is better than
// ticking three boxes and finding them changed after a save.
func mapFlagConflict(column domain.DatasetColumn) string {
	shape, ok := datasource.MapShapeOf(column.DataType)
	if !ok {
		if column.AllowMapKeys {
			return fmt.Sprintf("%q is not a map, so it has no keys to list.", column.Name)
		}
		return ""
	}
	want := flagsThatFollow(domain.DatasetColumn{DataType: column.DataType})
	// A tick that the value kind would clear is a lost opinion; a flag it adds is only an implied
	// one, and filling those in is what lets a column read from the engine be saved unchanged.
	lost := (column.Temporal && !want.Temporal) ||
		(column.Dimension && !want.Dimension) || (column.Filterable && !want.Filterable) ||
		(column.Aggregatable && !want.Aggregatable)
	if lost {
		return fmt.Sprintf(
			"%q is a map of %s values: its flags follow that value kind (dimension=%t, filterable=%t, aggregatable=%t), not the form.",
			column.Name, shape.Value, want.Dimension, want.Filterable, want.Aggregatable)
	}
	return ""
}

// stateFlagConflict is what a form must be told when it asks an aggregate state to be a value.
// flagsThatFollow still clears those flags for a row read back from the engine; this is only about
// an opinion somebody actually sent, which must never be dropped without saying so.
func stateFlagConflict(column domain.DatasetColumn) string {
	if !isState(column.DataType) {
		return ""
	}
	asked := make([]string, 0, 4)
	if column.Temporal {
		asked = append(asked, "temporal")
	}
	if column.Dimension {
		asked = append(asked, "dimension")
	}
	// A set's size is a statistic of its own: counting a bitmap column is what its authorization
	// means, so `aggregatable` is not a conflict for a bitmap. The other two states still are.
	if column.Aggregatable && !isSet(column.DataType) {
		asked = append(asked, "aggregatable")
	}
	if !isSet(column.DataType) && column.Filterable {
		asked = append(asked, "filterable")
	}
	if len(asked) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"%q is a %s; %s cannot be set on it. To count it, declare a measure that merges the state.",
		column.Name, column.DataType, strings.Join(asked, ", "))
}

// flagsThatFollow is what a column's flags end as, once its type has had its say. A form sends an
// opinion; two kinds of type overrule it, and both are overruled the same way every time so that a
// saved dataset cannot hold a column nobody can reason about.
//
// It is a function of the column alone, which is why it is here rather than inline: the rule is the
// interesting part, and the rules in this file are tested without a database.
func flagsThatFollow(column domain.DatasetColumn) domain.DatasetColumn {
	if hasColumnSchema(column) || column.DataType == "struct" || column.DataType == "map" {
		return column
	}
	// A map's flags describe what a lookup releases, not the whole map: the map itself is opaque and
	// can never be shown, grouped or compared. Its value kind decides whether `element_at` yields
	// something that may be added up, or something that may be shown as a value.
	if shape, ok := datasource.MapShapeOf(column.DataType); ok {
		column.Temporal = false
		column.Dimension, column.Filterable, column.Aggregatable = false, false, false
		switch shape.Value {
		case datasource.TypeNumber:
			column.Filterable, column.Aggregatable = true, true
		case datasource.TypeText, datasource.TypeBoolean,
			datasource.TypeDate, datasource.TypeTime, datasource.TypeDateTime, datasource.TypeInstant:
			column.Filterable, column.Dimension = true, true
		}
		return column
	}
	// A time carries the other three with it: a temporal column with "aggregatable: false" is a
	// contradiction somebody would later have to reason about.
	if column.Temporal && !isState(column.DataType) {
		column.Filterable, column.Dimension, column.Aggregatable = true, true, true
	}
	// A state is never a value, and the database refuses a row that says otherwise (see the
	// migration's CHECK). A bitmap keeps one thing: it may be compared, because membership is the
	// only question a set can answer — `contains` is how a cohort is asked about, and a column that
	// may not carry a condition is a column the platform stores and cannot ask about. Its size is
	// the second question, which is what `aggregatable` authorizes (`bitmap_count`, intersections).
	// An HLL and a percentile have neither: a measure merges them into a number, and that is all.
	if isState(column.DataType) {
		// A state is never a value. A bitmap keeps one thing — it may be compared, because membership
		// is the only question a set answers; an hll and a percentile keep nothing.
		//
		// Of the three, only a bitmap may be aggregated: counting a set is a statistic of the set,
		// and one a condition may also use. An hll and a percentile are merged by a measure only.
		column.Temporal, column.Dimension = false, false
		column.Format = []byte("{}")
		// A bitmap is the one state with a statistic of its own — its size — so its `aggregatable`
		// is kept as declared. An hll and a percentile are only ever merged by a measure.
		if !isSet(column.DataType) {
			column.Aggregatable, column.Filterable = false, false
		}
	}
	// A dimension is a value a question may name: grouped by and shown — which reveals every value
	// it holds, and therefore reveals more than any predicate on it. So comparison follows: a column
	// that may be printed may be compared. Whether it may be joined is not this column's to say.
	if column.Dimension {
		column.Filterable = true
	}
	return column
}

// isSet is the one state that answers a question about itself: a bitmap may say whether a value
// belongs to it, which is what `contains` asks. The other two are only ever merged into a number.
func isSet(dataType string) bool {
	return dataType == datasource.TypeBitmap
}

// isState is whether a column is an aggregate state rather than a value — the three the platform
// classifies as such. None of them is ever selected or grouped by; what each one may still do is
// decided in flagsThatFollow, because a bitmap can be asked whether it holds a value and the other
// two cannot.
func isState(dataType string) bool {
	switch dataType {
	case datasource.TypeBitmap, datasource.TypeHLL, datasource.TypePercentile:
		return true
	}
	return false
}
