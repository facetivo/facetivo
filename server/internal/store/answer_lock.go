package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrAnswerBusy is one question being computed by somebody else for longer than this reader was
// willing to wait.
var ErrAnswerBusy = errors.New("another reader is still computing this answer")

// LockAnswer takes the database's own lock on one question, and returns what releases it.
//
// The lock is the database's, not this process's: two replicas asked the same question serialise
// here, which an in-process map could never do. It is session scoped, so it lives on a connection of
// its own for as long as it is held — and a process that dies releases it by dying, because the
// session goes with it.
//
// It is a try-lock in a loop rather than a blocking one, for two reasons: the wait has to end when
// the caller's context does, and a reader that waits has to be able to give up without leaving a
// parked connection behind a lock nobody is going to take.
func (s *Store) LockAnswer(ctx context.Context, key string, wait time.Duration) (func(), error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("hold an answer lock: %w", err)
	}
	// The lock belongs to this session, so the connection cannot go back to the pool while it is
	// held: closing it is what returns it, and that happens after the unlock below.
	const take = `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`
	const drop = `SELECT pg_advisory_unlock(hashtextextended($1, 0))`

	deadline := time.Now().Add(wait)
	for {
		var held bool
		if err := conn.QueryRowContext(ctx, take, key).Scan(&held); err != nil {
			conn.Close()
			return nil, fmt.Errorf("hold an answer lock: %w", err)
		}
		if held {
			break
		}
		if wait <= 0 || time.Now().After(deadline) {
			conn.Close()
			return nil, ErrAnswerBusy
		}
		select {
		case <-ctx.Done():
			conn.Close()
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}

	released := false
	return func() {
		if released {
			return
		}
		released = true
		// Releasing is not the caller's question, so it is not their context's either: the answer is
		// already written and a client that hung up must not leave the lock behind for the rest of
		// the session.
		_, err := conn.ExecContext(context.WithoutCancel(ctx), drop, key)
		if err != nil {
			// Closing hands the connection back to the pool, so it is not enough to drop it: the
			// session would survive with the lock still held, and every later reader of this
			// question would wait on a lock nobody is coming back to release. DISCARD ALL runs
			// pg_advisory_unlock_all, which is the one thing that makes the session reuseable.
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), `DISCARD ALL`)
		}
		conn.Close()
	}, nil
}
