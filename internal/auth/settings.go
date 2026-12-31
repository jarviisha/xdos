package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxSettingSize bounds one stored setting. The assistant's configuration
// with a page of guidance is a few kilobytes.
const MaxSettingSize = 64 << 10

// Settings is what an administrator has set for the whole deployment, one
// value per subject. The environment file holds the defaults; a value here
// overrides them and survives a restart.
type Settings struct {
	Pool *pgxpool.Pool
}

// Get returns the stored value for a key, or false when none is stored.
func (s *Settings) Get(ctx context.Context, key string) (json.RawMessage, bool, error) {
	var value json.RawMessage
	err := s.Pool.QueryRow(ctx, `select value from auth.settings where key = $1`, key).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read setting: %w", err)
	}
	return value, true, nil
}

// Put stores a value under a key, replacing what was there, and records
// who did it.
func (s *Settings) Put(ctx context.Context, key string, value json.RawMessage, by string) error {
	if !ValidKey(key) {
		return fmt.Errorf("setting key %q is not allowed", key)
	}
	if _, err := s.Pool.Exec(ctx,
		`insert into auth.settings (key, value, updated_by)
		 values ($1, $2, $3)
		 on conflict (key) do update
		    set value      = excluded.value,
		        updated_at = now(),
		        updated_by = excluded.updated_by`,
		key, value, by); err != nil {
		return fmt.Errorf("write setting: %w", err)
	}
	return nil
}
