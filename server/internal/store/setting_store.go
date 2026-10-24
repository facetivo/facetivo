package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Setting is one row of the settings table: a value the platform keeps about itself, and the version
// an editor read it at.
type Setting struct {
	Key     string
	Value   json.RawMessage
	Version int64
}

// GetSetting answers a setting that may not exist. A missing key is not an error: it is a
// deployment that has not configured this yet, and every caller has a behaviour for that.
func (s *Store) GetSetting(ctx context.Context, key string) (*Setting, error) {
	var (
		value   []byte
		version int64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT value, version FROM settings WHERE key = $1`, key).Scan(&value, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read setting %s: %w", key, err)
	}
	return &Setting{Key: key, Value: value, Version: version}, nil
}

// PutSetting writes a setting, creating it when it is absent. expectedVersion of zero means "I did
// not read one": an editor that has never seen the row is creating it, and one that has is refusing
// to overwrite somebody else's change.
func (s *Store) PutSetting(ctx context.Context, key string, value json.RawMessage, expectedVersion int64) (*Setting, error) {
	if expectedVersion == 0 {
		var version int64
		err := s.db.QueryRowContext(ctx, `
			INSERT INTO settings (key, value, version, updated_at) VALUES ($1, $2, 1, $3)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, version = settings.version + 1,
				updated_at = EXCLUDED.updated_at
			RETURNING version`,
			key, []byte(value), time.Now().UTC()).Scan(&version)
		if err != nil {
			return nil, fmt.Errorf("write setting %s: %w", key, err)
		}
		return &Setting{Key: key, Value: value, Version: version}, nil
	}

	result, err := s.db.ExecContext(ctx, `
		UPDATE settings SET value = $1, version = version + 1, updated_at = $2
		 WHERE key = $3 AND version = $4`,
		[]byte(value), time.Now().UTC(), key, expectedVersion)
	if err != nil {
		return nil, fmt.Errorf("write setting %s: %w", key, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		return nil, ErrConflict
	}
	return &Setting{Key: key, Value: value, Version: expectedVersion + 1}, nil
}
