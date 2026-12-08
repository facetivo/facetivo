package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/data/sources"

	"github.com/facetivo/facetivo/server/internal/business/data/schema"
	"github.com/facetivo/facetivo/server/internal/business/data/sharding"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/google/uuid"
)

// A column is a name the engine will accept back inside an expression, so the shape is checked
// here rather than left to whichever dialect is on the other end.

// A slug usually comes from a table name, and table names carry underscores: `orders_2024` is a
// slug. Datasource and provider slugs stay dash-only — those are typed, not derived.
var datasetSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,38}[a-z0-9]$`)

// DatasetService owns published declarations, workspace access and governed queries.
type DatasetService struct {
	repo         *Repo
	authz        authorization.Overrides
	groups       groupScope
	sources      *sources.SourceService
	shardScripts sharding.Scripts
}

func NewDatasets(repo *Repo, authz authorization.Overrides, groups groupScope,
	sources *sources.SourceService) *DatasetService {
	return &DatasetService{repo: repo, authz: authz, groups: groups, sources: sources}
}

// PruneAnswers removes cached answers after their lifetime has elapsed.
func (s *DatasetService) PruneAnswers(ctx context.Context) (int, error) {
	return s.repo.answers.PruneAnswers(ctx)
}

// DatasetInput is the whole of a dataset as a page edits it. The children travel with it because
// a column's meaning and the column are one decision: saving the name without the flags would be
// saving half a sentence. A table dataset's rows travel the same way: a grid sends what it holds, not
// a diff, because the row that disappeared is as much a part of the edit as the one that was typed.
type DatasetInput struct {
	ResultMode *domain.DatasetResultMode `json:"resultMode"`
	// Omitted on update preserves membership. An empty string makes the dataset standalone.
	DomainID     *string            `json:"domainId"`
	Slug         string             `json:"slug"`
	Name         string             `json:"name"`
	DataSourceID string             `json:"dataSourceId"`
	Catalog      *string            `json:"catalog"`
	Kind         domain.DatasetKind `json:"kind"`
	Schema       string             `json:"schema"`
	Table        string             `json:"table"`
	Statement    string             `json:"statement"`
	ShardKeys    []string           `json:"shardKeys"`
	ShardRoute   json.RawMessage    `json:"shardRoute"`
	// Rows is the content of a table dataset: what a form edits and a question inlines.
	Rows        [][]any `json:"rows"`
	Description string  `json:"description"`
	// DefaultLocale is the language the columns' display names are written in; empty keeps the
	// platform's, which is what a form that never asked about languages sends.
	DefaultLocale string `json:"defaultLocale"`
	Enabled       *bool  `json:"enabled"`
	Restricted    bool   `json:"restricted"`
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
	for index := range result.Items {
		one := &result.Items[index]
		one.GrantedToMe, one.GrantedToGroup = direct[one.ID], viaGroup[one.ID]
		grant := direct[one.ID]
		if home != "" {
			grant = viaGroup[one.ID]
		}
		one.CanQuery = datasetCanQuery(one, grant)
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
		if err := s.RequireQueryGroup(ctx, actor, home); err != nil {
			return p, err
		}
	}
	if p.Home == nil {
		p.VisibleGroups, err = s.groups.VisibleTo(ctx, actor)
		if err != nil {
			return p, err
		}
	}
	p.VisibleTo = ""
	if !manages || p.Home != nil {
		p.VisibleTo = actor.ID
	}
	return p, nil
}

func datasetCanQuery(item *domain.Dataset, grant bool) bool {
	return item.Enabled && (!item.Restricted || grant)
}

func (s *DatasetService) Get(ctx context.Context, id string) (*domain.Dataset, error) {
	item, err := s.repo.GetDatasetMetadata(ctx, id)
	return item, translateDataset(err)
}

func (s *DatasetService) Read(ctx context.Context, actor *domain.User, id, groupID string,
	management bool) (*domain.Dataset, error) {
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, err
	}
	var item *domain.Dataset
	var err error
	if management {
		if err := authorization.Require(ctx, s.authz, actor, domain.PermDatasetsUpdate); err != nil {
			return nil, err
		}
		item, err = s.repo.GetDataset(ctx, id)
	} else {
		item, err = s.repo.GetDatasetMetadata(ctx, id)
	}
	if err != nil {
		return nil, translateDataset(err)
	}
	var groups []string
	if groupID != "" {
		groups = []string{groupID}
	}
	direct, viaGroup, err := s.repo.DatasetReach(ctx, []string{id}, actor.ID, groups)
	if err != nil {
		return nil, err
	}
	grant := direct[id]
	if groupID != "" {
		grant = viaGroup[id]
	}
	item.GrantedToMe, item.GrantedToGroup = direct[id], viaGroup[id]
	item.CanQuery = datasetCanQuery(item, grant)
	if item.CanQuery && (item.Restricted || groupID != "") {
		item.CanQuery, err = s.repo.CanQueryDataset(ctx, item, actor.ID, groupID)
		if err != nil {
			return nil, err
		}
	}
	if !management && !item.CanQuery {
		return nil, datasetUnavailable()
	}
	return item, nil
}

func (s *DatasetService) Create(ctx context.Context, actor *domain.User,
	in DatasetInput) (*domain.Dataset, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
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
	if err := checkShardKeys(write.Kind, write.ShardKeys, *write.Columns); err != nil {
		return nil, err
	}
	if err := s.bindShardRoute(ctx, actor, write, *write.Columns); err != nil {
		return nil, err
	}
	write.CreatedBy = actor.ID
	if err := s.bindConnection(ctx, write.DataSourceID, actor); err != nil {
		return nil, err
	}
	if err := s.bindPublishedMeasures(ctx, write, nil); err != nil {
		return nil, err
	}
	item, err := s.repo.CreateDataset(ctx, write)
	if err != nil {
		return nil, translateDataset(err)
	}
	s.repo.audit.Record(ctx, actor, domain.AuditDataset, item.ID, item.Slug, domain.AuditCreate,
		audit.Diff(
			audit.FieldChange{Field: "slug", Before: "", After: item.Slug},
			audit.FieldChange{Field: "domainId", Before: "", After: item.DomainID},
			audit.FieldChange{Field: "restricted", Before: false, After: item.Restricted},
			audit.FieldChange{Field: "resultMode", Before: domain.DatasetResultDetail, After: item.ResultMode},
			audit.FieldChange{Field: "shardKeys", Before: []string(nil), After: item.ShardKeys},
			audit.FieldChange{Field: "shardRoute", Before: nil, After: item.ShardRoute},
			audit.FieldChange{Field: "queryTimeoutSeconds", Before: nil, After: item.QueryTimeoutSeconds},
			audit.FieldChange{Field: "answerTtlSeconds", Before: nil, After: item.AnswerTTLSeconds},
			audit.FieldChange{Field: "refreshSeconds", Before: nil, After: item.RefreshSeconds},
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
	if in.Catalog == nil && in.Kind == domain.DatasetPhysical {
		in.Catalog = &existing.Catalog
	}
	if in.ResultMode == nil {
		in.ResultMode = &existing.ResultMode
	}
	write, err := s.resolve(ctx, in.DatasetInput)
	if err != nil {
		return nil, err
	}
	columns := existing.Columns
	if write.Columns != nil {
		columns = *write.Columns
	}
	if err := checkShardKeys(write.Kind, write.ShardKeys, columns); err != nil {
		return nil, err
	}
	if err := s.bindShardRoute(ctx, actor, write, columns); err != nil {
		return nil, err
	}
	if err := s.bindConnection(ctx, write.DataSourceID, actor); err != nil {
		return nil, err
	}
	if err := s.bindPublishedMeasures(ctx, write, existing); err != nil {
		return nil, err
	}
	item, err := s.repo.UpdateDataset(ctx, id, write, in.ExpectedVersion)
	if err != nil {
		return nil, translateDataset(err)
	}
	// The trail records what the row says now against what it said before: the difference is the
	// change, and a field the editor sent unchanged is not a change.
	s.repo.audit.Record(ctx, actor, domain.AuditDataset, item.ID, item.Slug, domain.AuditUpdate,
		audit.Diff(
			audit.FieldChange{Field: "slug", Before: existing.Slug, After: item.Slug},
			audit.FieldChange{Field: "name", Before: existing.Name, After: item.Name},
			audit.FieldChange{Field: "kind", Before: existing.Kind, After: item.Kind},
			audit.FieldChange{Field: "dataSourceId", Before: existing.DataSourceID, After: item.DataSourceID},
			audit.FieldChange{Field: "catalog", Before: existing.Catalog, After: item.Catalog},
			audit.FieldChange{Field: "schema", Before: existing.Schema, After: item.Schema},
			audit.FieldChange{Field: "table", Before: existing.Table, After: item.Table},
			audit.FieldChange{Field: "statement", Before: existing.Statement, After: item.Statement},
			audit.FieldChange{Field: "description", Before: existing.Description, After: item.Description},
			audit.FieldChange{Field: "enabled", Before: existing.Enabled, After: item.Enabled},
			audit.FieldChange{Field: "restricted", Before: existing.Restricted, After: item.Restricted},
			audit.FieldChange{Field: "resultMode", Before: existing.ResultMode, After: item.ResultMode},
			audit.FieldChange{Field: "shardKeys", Before: existing.ShardKeys, After: item.ShardKeys},
			audit.FieldChange{Field: "shardRoute", Before: existing.ShardRoute, After: item.ShardRoute},
			audit.FieldChange{Field: "domainId", Before: existing.DomainID, After: item.DomainID},
			audit.FieldChange{Field: "rows", Before: rowsSummary(existing.Rows), After: rowsSummary(item.Rows)},
			audit.FieldChange{Field: "queryTimeoutSeconds", Before: existing.QueryTimeoutSeconds, After: item.QueryTimeoutSeconds},
			audit.FieldChange{Field: "answerTtlSeconds", Before: existing.AnswerTTLSeconds, After: item.AnswerTTLSeconds},
			audit.FieldChange{Field: "refreshSeconds", Before: existing.RefreshSeconds, After: item.RefreshSeconds},
		))
	return item, nil
}

func (s *DatasetService) Delete(ctx context.Context, actor *domain.User, id string,
	expectedVersion int64) error {
	if actor == nil {
		return httpx.ErrForbidden
	}
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDatasetsDelete); err != nil {
		return err
	}
	existing, err := s.repo.GetDataset(ctx, id)
	if err != nil {
		return translateDataset(err)
	}
	if err := s.repo.DeleteDataset(ctx, id, expectedVersion); err != nil {
		return translateDataset(err)
	}
	s.repo.audit.Record(ctx, actor, domain.AuditDataset, existing.ID, existing.Slug, domain.AuditDelete, nil)
	return nil
}

// Reachable is what this person may ask, which is the list `dataset_list` hands a run.
//
// The capability comes first for the same reason it does on a question: asking a dataset is one
// door, and the list of what is behind it is not a way of opening it.
func (s *DatasetService) Reachable(ctx context.Context,
	actor *domain.User, groupID string) ([]domain.DatasetSummary, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	return s.repo.ReachableDatasets(ctx, actor.ID, groupID)
}

// Describe reads one dataset as a question author needs it: the meaning of its columns and the
// numbers it declares. The same two checks a question goes through, because a description of a
// dataset somebody may not ask is a description of somebody else's table.
func (s *DatasetService) Describe(ctx context.Context, actor *domain.User,
	slug, groupID string) (*domain.Dataset, error) {
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, err
	}
	return s.loadDatasetMetadata(ctx, actor, slug, groupID)
}

// Grants is the explicit Access list for one dataset.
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

	if err := s.validateGrants(ctx, grants); err != nil {
		return nil, err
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
	s.repo.audit.Record(ctx, actor, domain.AuditDataset, item.ID, item.Slug, domain.AuditGrants,
		audit.Diff(audit.FieldChange{Field: "grants", Before: before, After: after}))
	return after, nil
}

// Publishing a declaration on a restricted connection requires a connection grant for its editor.
func (s *DatasetService) bindConnection(ctx context.Context, datasourceID string, actor *domain.User) error {
	// A table dataset keeps its rows here, so there is no connection to hold a grant for.
	if strings.TrimSpace(datasourceID) == "" {
		return nil
	}
	source, err := s.sources.Lookup(ctx, datasourceID)
	if err != nil {
		return translateDataset(err)
	}
	if !source.Restricted {
		return nil
	}
	allowed, err := s.sources.CanPublishOn(ctx, actor, source)
	if err != nil {
		return err
	}
	if allowed {
		return nil
	}
	return httpx.ValidationError(map[string]string{
		"dataSourceId": fmt.Sprintf("You need access to data source %q to publish a dataset on it.", source.Slug),
	})
}

// noZero turns a cleared box into no override: zero is not a wall clock and not a lifetime, it is the
// absence of one, and a row that stored it would be a row that refused to run or never reused.
func noZero(value *int) *int {
	if value == nil || *value == 0 {
		return nil
	}
	return value
}

// resolve checks one dataset's whole state and turns it into what the store writes.
func (s *DatasetService) resolve(ctx context.Context, in DatasetInput) (DatasetWrite, error) {
	fields := map[string]string{}
	if len(in.ShardKeys) > 0 || len(in.ShardRoute) > 0 && string(in.ShardRoute) != "null" {
		return DatasetWrite{}, shardRouteProblem("domainId", "Configure shard keys and routing on the data domain.")
	}
	slug := strings.TrimSpace(in.Slug)
	if !datasetSlugPattern.MatchString(slug) {
		fields["slug"] = "Three to forty characters: lowercase letters, digits, dots, dashes and underscores."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		fields["name"] = "Give it a name somebody would say out loud."
	}
	domainID := ""
	var domainVersion int64
	var route *domain.DatasetShardRoute
	var shardKeys []string
	if in.DomainID != nil && strings.TrimSpace(*in.DomainID) != "" {
		id, err := uuid.Parse(strings.TrimSpace(*in.DomainID))
		if err != nil {
			return DatasetWrite{}, httpx.ValidationError(map[string]string{"domainId": "Select a dataset domain."})
		}
		domainID = id.String()
		binding, err := s.datasetDomainBinding(ctx, domainID)
		if errors.Is(err, sql.ErrNoRows) {
			return DatasetWrite{}, httpx.ValidationError(map[string]string{"domainId": "That dataset domain no longer exists."})
		}
		if err != nil {
			return DatasetWrite{}, err
		}
		domainVersion = binding.Version
		switch {
		case in.Kind == domain.DatasetTable:
		case binding.Kind == domain.DatasetDomainSharded:
			if in.Kind != domain.DatasetPhysical {
				return DatasetWrite{}, shardRouteProblem("kind", "Select a logical table from the sharded domain.")
			}
			route = binding.Sharding.Route(strings.TrimSpace(in.Table))
			if route == nil {
				return DatasetWrite{}, shardRouteProblem("table", "Select a logical table listed in the data domain.")
			}
			shardKeys = binding.Sharding.Keys
			in.DataSourceID, in.Catalog, in.Schema = "", nil, ""
		default:
			if in.DataSourceID != "" && in.DataSourceID != binding.DataSourceID {
				return DatasetWrite{}, httpx.ValidationError(map[string]string{"dataSourceId": "Use the dataset domain's connection."})
			}
			in.DataSourceID = binding.DataSourceID
		}
	}
	// The connection is read here for two reasons: to refuse an id that names nothing, and to know
	// whether it has a default database for the dataset to lean on. A connection may leave that name
	// empty and cover a whole cluster, and then every table it describes has to say which database it
	// lives in — a statement with no qualifier on such a connection has nothing to resolve against.
	var connection *domain.DataSource
	if in.Kind == domain.DatasetTable || route != nil {
		// Rows of its own: there is no connection to pick and nothing to resolve a table name against.
	} else if strings.TrimSpace(in.DataSourceID) == "" {
		fields["dataSourceId"] = "Pick the connection this dataset lives in."
	} else if item, err := s.sources.Lookup(ctx, in.DataSourceID); err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			fields["dataSourceId"] = "That connection does not exist."
		} else {
			return DatasetWrite{}, err
		}
	} else {
		connection = item
	}

	write := DatasetWrite{
		ResultMode:    domain.DatasetResultDetail,
		DomainID:      domainID,
		DomainVersion: domainVersion,
		Slug:          slug,
		Name:          name,
		DataSourceID:  in.DataSourceID,
		Kind:          in.Kind,
		Schema:        strings.TrimSpace(in.Schema),
		Table:         strings.TrimSpace(in.Table),
		Statement:     strings.TrimSpace(in.Statement),
		Rows:          in.Rows,
		ShardRoute:    route,
		ShardKeys:     shardKeys,
		Description:   strings.TrimSpace(in.Description),
		Enabled:       in.Enabled == nil || *in.Enabled,
		Restricted:    in.Restricted,

		QueryTimeoutSeconds: noZero(in.QueryTimeoutSeconds),
		AnswerTTLSeconds:    noZero(in.AnswerTTLSeconds),
		RefreshSeconds:      noZero(in.RefreshSeconds),
	}
	if in.ResultMode != nil {
		write.ResultMode = *in.ResultMode
		if write.ResultMode != domain.DatasetResultDetail && write.ResultMode != domain.DatasetResultAggregate {
			fields["resultMode"] = "Choose Allow detail or Aggregate only."
		}
	}
	if in.Kind != domain.DatasetPhysical && in.Catalog != nil && strings.TrimSpace(*in.Catalog) != "" {
		fields["catalog"] = "Only a physical dataset can select a catalog."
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
		fields["refreshSeconds"] = "Seconds an answer may be served before it is refreshed, at most a day; leave it out to never refresh."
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
		write.Statement = ""
		if route != nil {
			break
		}
		if in.Catalog != nil {
			write.Catalog = strings.TrimSpace(*in.Catalog)
		}
		if connection != nil {
			if message := catalogProblem(connection, write.Catalog, write.Schema); message != "" {
				fields["catalog"] = message
			}
		}
		switch {
		case write.Table == "":
			fields["table"] = "A physical dataset is a table: name it."
		case write.Schema == "" && connection != nil && connection.Database == "":
			fields["schema"] = "This connection has no default database, so the table has to say which one it lives in."
		}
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
	columns, err := schema.Normalize(given)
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
		labels, problem := domain.NormalizeContent(measure.Labels, schema.MaxLabelRunes)
		if problem != "" {
			fields["measures"] = fmt.Sprintf("%q: %s", measure.Name, problem)
			continue
		}
		measure.Labels = labels
		description, problem := domain.NormalizeContent(measure.Description, schema.MaxDescriptionRunes)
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

func checkShardKeys(kind domain.DatasetKind, keys []string, columns []domain.DatasetColumn) error {
	if len(keys) == 0 {
		return nil
	}
	problem := func(message string) error { return httpx.ValidationError(map[string]string{"shardKeys": message}) }
	if kind != domain.DatasetPhysical {
		return problem("Shard keys can only be configured for an existing table dataset.")
	}
	eligible := make(map[string]bool, len(columns))
	for _, column := range columns {
		eligible[column.Name] = column.Expression == "" && column.Filterable && querylang.IsScalar(column.DataType)
	}
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		if !eligible[key] {
			return problem(fmt.Sprintf("Shard key %q must be a declared scalar source column that allows filtering.", key))
		}
		if seen[key] {
			return problem(fmt.Sprintf("List shard key %q only once.", key))
		}
		seen[key] = true
	}
	return nil
}

func catalogProblem(connection *domain.DataSource, catalog, schema string) string {
	if catalog == "" {
		return ""
	}
	if !datasource.SupportsCatalog(datasource.Engine(connection.Engine)) {
		return "This database does not support a dataset catalog."
	}
	if !dialect.PlainName(catalog) {
		return "Use a plain catalog name."
	}
	if !dialect.PlainName(strings.TrimSpace(schema)) {
		return "A dataset catalog requires an explicit database name."
	}
	return ""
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
