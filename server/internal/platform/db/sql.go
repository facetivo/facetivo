package db

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// ErrNotFound is a row that is not there: one fact, so every repository answers it the same way
// and a caller can tell "nothing here" from "the database said no".
var ErrNotFound = errors.New("not found")

// Parametrize rewrites positional "?" markers into PostgreSQL "$n" placeholders.
func Parametrize(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 8)
	n := 0
	for _, r := range query {
		if r != '?' {
			b.WriteRune(r)
			continue
		}
		n++
		b.WriteString(fmt.Sprintf("$%d", n))
	}
	return b.String()
}

// ClampPage keeps a page request inside what the database will answer.
func ClampPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

// NextPage returns zero when a paged listing has no continuation.
func NextPage(page, pageSize, total int) int {
	if total > 0 && pageSize > 0 && page <= (total-1)/pageSize {
		return page + 1
	}
	return 0
}

func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}

// UniqueConstraint names the index that rejected the write, so callers can tell a taken username
// from a taken email.
func UniqueConstraint(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return pgErr.ConstraintName
	}
	return ""
}

func IsForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23503"
	}
	return false
}
