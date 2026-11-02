package db

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// Conn is what a repository opens with: the pool, and the turn lease every write may have to
// prove. A repository that took a bare *sql.DB instead would write during a run that has already
// been superseded, which is the one thing the lease exists to prevent.
type Conn interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	Conn(context.Context) (*sql.Conn, error)
}

var (
	// ErrLeaseLost is a write refused because the turn it belongs to no longer holds its lease.
	ErrLeaseLost = errors.New("turn lease lost")
	// ErrConflict is a write refused because the row moved, or because the turn was cancelled.
	ErrConflict = errors.New("record version conflict")
)

// Lease is the turn a write belongs to: which turn, the token that proves this writer still owns
// it, and how many steps it has taken.
type Lease struct {
	ID    string
	Token string
	Step  int
}

type leaseKey struct{}
type settlementKey struct{}

// WithLease marks the context as writes belonging to this turn.
func WithLease(ctx context.Context, lease Lease) context.Context {
	return context.WithValue(ctx, leaseKey{}, lease)
}

// LeaseOf reads the turn a write belongs to, if it belongs to one.
func LeaseOf(ctx context.Context) (Lease, bool) {
	lease, ok := ctx.Value(leaseKey{}).(Lease)
	return lease, ok
}

// WithoutLease is the context of work that is not part of any turn: a write made beside a run
// rather than inside it, which must not claim the run's lease — by the time it lands the run may
// have ended and released the very lease it would be proving.
func WithoutLease(ctx context.Context) context.Context {
	return context.WithValue(ctx, leaseKey{}, nil)
}

// Settling marks a write that settles a turn rather than working inside one: releasing the lease
// is itself a write, and it cannot be refused for the lease it is releasing.
func Settling(ctx context.Context) context.Context {
	return context.WithValue(ctx, settlementKey{}, true)
}

// IsSettling reports whether this context is settling a turn.
func IsSettling(ctx context.Context) bool {
	return ctx.Value(settlementKey{}) == true
}

// Fenced wraps a pool so that a write carrying a lease proves it first.
func Fenced(pool *sql.DB) Conn { return fenced{pool} }

type fenced struct{ *sql.DB }

func (d fenced) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if _, ok := LeaseOf(ctx); !ok {
		return d.DB.ExecContext(ctx, query, args...)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

func (d fenced) BeginTx(ctx context.Context, options *sql.TxOptions) (*sql.Tx, error) {
	tx, err := d.DB.BeginTx(ctx, options)
	if err != nil {
		return nil, err
	}
	lease, ok := LeaseOf(ctx)
	if !ok || (options != nil && options.ReadOnly) {
		return tx, nil
	}
	_, err = tx.ExecContext(ctx, `SELECT set_config('app.turn_id',$1,true), set_config('app.lease_token',$2,true)`,
		lease.ID, lease.Token)
	if err == nil {
		var conversationID string
		err = tx.QueryRowContext(ctx, `SELECT conversation_id FROM conversation_turns WHERE id=$1`, lease.ID).
			Scan(&conversationID)
		if err == nil {
			_, err = tx.ExecContext(ctx, `SELECT conversation_assert_lease($1,$2)`, conversationID, lease.ID)
		}
		if err == nil && !IsSettling(ctx) {
			var cancelled bool
			err = tx.QueryRowContext(ctx, `SELECT cancel_requested_at IS NOT NULL FROM conversation_turns WHERE id=$1`, lease.ID).
				Scan(&cancelled)
			if err == nil && cancelled {
				err = ErrConflict
			}
		}
	}
	if err != nil {
		tx.Rollback()
		if IsSerializationFailure(err) || errors.Is(err, sql.ErrNoRows) {
			return nil, ErrLeaseLost
		}
		return nil, err
	}
	return tx, nil
}

// IsSerializationFailure reports whether PostgreSQL rolled the statement back to be retried.
func IsSerializationFailure(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "40001"
}
