package domain

import (
	"encoding/json"
	"time"
)

// QueryStatus is where one statement got to. `running` is a state a row can be left in by a
// process that died, which is the reason it is stored rather than held in memory: a query the
// platform cannot account for is worse than a slow one.
type QueryStatus string

const (
	QueryRunning QueryStatus = "running"
	QueryOK      QueryStatus = "ok"
	QueryFailed  QueryStatus = "failed"
	// QueryCancelled is a statement the caller stopped waiting for. It is not a failure of the
	// query — it is a decision — and telling them apart is what makes a history readable.
	QueryCancelled QueryStatus = "cancelled"
)

// Query is one statement somebody asked a data source, and what it cost.
//
// The result is not part of it: this is a record of what was asked, not a cache of somebody
// else's rows.
type Query struct {
	ID           string `json:"id"`
	DataSourceID string `json:"dataSourceId"`
	// DataSourceSlug is filled when the record is read back, so a history reads without a join
	// on the page. Empty on a record being written.
	DataSourceSlug string `json:"dataSourceSlug,omitempty"`
	// DatasetID and DatasetSlug are the dataset the statement was written for, when it was one.
	// A statement typed straight at a connection has neither. The slug is copied in so the trail
	// still reads after the dataset is deleted.
	DatasetID   string `json:"datasetId,omitempty"`
	DatasetSlug string `json:"datasetSlug,omitempty"`
	ActorID     string `json:"actorId,omitempty"`
	// ConversationID is the chat turn it was asked in, when it was one. Null for a statement run
	// from anywhere else — the dataset editor today, a dashboard or a document when they exist.
	ConversationID string `json:"conversationId,omitempty"`
	// Source is what typed it: `dataset` for a statement a dataset generated, `agent` for a tool
	// call, `user` for the workbench, `schema` for a description.
	Source    string      `json:"source"`
	Statement string      `json:"statement"`
	Status    QueryStatus `json:"status"`
	Error     string      `json:"error,omitempty"`
	RowCount  int         `json:"rowCount"`
	Truncated bool        `json:"truncated"`
	ElapsedMS int64       `json:"elapsedMs"`

	CreatedAt  time.Time  `json:"createdAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// QueryResult is what the caller of a query is handed: the columns, the rows that fit, and
// whether more existed. Truncated is the answer to "is this all of it" — a page that shows rows
// without saying they were cut is how somebody concludes a table has 50 rows.
type QueryResult struct {
	QueryID string `json:"queryId"`
	// ComputedAt is when these numbers were read, which is not now when the answer came from the
	// cache. A page can print it; a number nobody can date is a number nobody can defend.
	ComputedAt time.Time `json:"computedAt"`
	// Cached says whether this answer was reused. The numbers are the same either way; what
	// differs is how much to trust the gap between ComputedAt and now.
	Cached bool `json:"cached"`
	// SQL is the statement this answer came from, as the engine received it. An answer nobody can
	// read the statement of is an answer nobody can check.
	SQL string `json:"sql"`
	// Source is the dataset it was asked of, by slug — the same name the question used.
	Source  string   `json:"source"`
	Columns []string `json:"columns"`
	// Formats carry the selected measures' display metadata under the answer's aliases.
	Formats   map[string]json.RawMessage `json:"formats,omitempty"`
	Rows      [][]any                    `json:"rows"`
	RowCount  int                        `json:"rowCount"`
	Truncated bool                       `json:"truncated"`
	ElapsedMS int64                      `json:"elapsedMs"`
}
