package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// ResidentTools is which tools this conversation may still call, and the turn the residency
// clock is on.
//
// A tool is resident for a window of turns after it was last read or called. Permanently
// resident spends the window on tools nobody uses any more; forgetting it the moment it is used
// buys the same schema again next turn. The window is the trade, and it is in turns rather than
// seconds because what it costs is room in a request, not wall time.
//
// The answer keeps both numbers per tool rather than a yes/no: the caller has to order the
// request's tools, and the order that survives a cache is the order they were first disclosed in.
func (r *Repo) ResidentTools(ctx context.Context, conversationID string, window int64) (map[string]domain.ToolDisclosure, int64, error) {
	var (
		raw    []byte
		latest int64
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT c.disclosed_tools,
		       (SELECT COUNT(*) FROM messages
		         WHERE conversation_id = c.id AND role = 'user')
		FROM conversations c WHERE c.id = $1`, conversationID).Scan(&raw, &latest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, 0, fmt.Errorf("read tool residency: %w", err)
	}

	seen, err := decodeDisclosures(raw)
	if err != nil {
		return nil, 0, err
	}

	resident := make(map[string]domain.ToolDisclosure, len(seen))
	for name, seat := range seen {
		if latest-seat.Last <= window {
			resident[name] = seat
		}
	}
	return resident, latest, nil
}

// TouchTool records that a tool was read or called on this turn, and forgets the entries that
// have already fallen out of the window so the map does not grow with the conversation.
//
// The first disclosure is written once and never moved: it is the tool's position in every
// request from then on, and a position that changes is a cache thrown away.
func (r *Repo) TouchTool(ctx context.Context, conversationID, name string, turn, window int64) error {
	var raw []byte
	err := r.db.QueryRowContext(ctx,
		`SELECT disclosed_tools FROM conversations WHERE id = $1`, conversationID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return platformdb.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read tool residency: %w", err)
	}

	seen, err := decodeDisclosures(raw)
	if err != nil {
		return err
	}
	seat, _ := seen[name]
	// Zero rather than "absent", for the same reason the run's own map does it that way: an entry
	// that exists without a turn is not a disclosure, and reading it as one would give the tool a
	// position the run does not know about.
	if seat.First == 0 {
		seat.First = turn
	}
	seat.Last = turn
	seen[name] = seat
	for other, at := range seen {
		if turn-at.Last > window {
			delete(seen, other)
		}
	}

	encoded, err := json.Marshal(seen)
	if err != nil {
		return fmt.Errorf("encode tool residency: %w", err)
	}
	tx, err := r.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx,
		`UPDATE conversations SET disclosed_tools = $2 WHERE id = $1`, conversationID, encoded)
	if err != nil {
		return fmt.Errorf("write tool residency: %w", err)
	}
	return tx.Commit()
}

// decodeDisclosures reads the residency blob, in either shape it has been written in: a turn per
// tool, which is what the first version stored, or the pair of turns it stores now. An old row
// read as a number is a tool disclosed and last touched on that turn, which is exactly what it
// meant — so an upgrade does not fail a run that was in progress.
func decodeDisclosures(raw []byte) (map[string]domain.ToolDisclosure, error) {
	seen := map[string]domain.ToolDisclosure{}
	if len(raw) == 0 {
		return seen, nil
	}
	var seats map[string]json.RawMessage
	if err := json.Unmarshal(raw, &seats); err != nil {
		return nil, fmt.Errorf("decode tool residency: %w", err)
	}
	for name, value := range seats {
		var single int64
		if err := json.Unmarshal(value, &single); err == nil {
			seen[name] = domain.ToolDisclosure{First: single, Last: single}
			continue
		}
		var pair domain.ToolDisclosure
		if err := json.Unmarshal(value, &pair); err != nil {
			return nil, fmt.Errorf("decode tool residency for %s: %w", name, err)
		}
		seen[name] = pair
	}
	return seen, nil
}

// Calibration is the last request the endpoint measured: what it said the prompt cost, the
// characters of conversation that produced it, and the message it was measured on — the last of
// those is what makes an estimate of the next request possible without recounting everything.
type Calibration struct {
	Tokens int
	Chars  int
	Seq    int64
}
