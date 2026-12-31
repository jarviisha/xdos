package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxPreferenceSize bounds one stored value. A page layout with a few dozen
// widgets is a few kilobytes; the bound stops one account from filling the
// table with megabytes, and nothing legitimate comes near it.
const MaxPreferenceSize = 64 << 10

// keyPattern is what a preference may be called. The interface names its
// keys after pages and settings, and a key is also a path segment in the
// api, so it is kept to characters that mean nothing in either place.
var keyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ValidKey reports whether a preference may be stored under this name.
func ValidKey(key string) bool {
	return keyPattern.MatchString(key)
}

// Preferences is what the browser app keeps for each account: layouts,
// table settings, widgets a person composed. The store holds each value as
// the interface sent it and never reads it; what a key means is the
// interface's own business.
type Preferences struct {
	Pool *pgxpool.Pool
}

// All returns every preference of one account, by key. An account with
// none gets an empty map, not nil, so that it encodes as an object.
func (p *Preferences) All(ctx context.Context, userID string) (map[string]json.RawMessage, error) {
	rows, err := p.Pool.Query(ctx,
		`select key, value from auth.preferences where user_id = $1`, userID)
	if err != nil {
		return nil, fmt.Errorf("read preferences: %w", err)
	}
	defer rows.Close()

	out := map[string]json.RawMessage{}
	for rows.Next() {
		var key string
		var value json.RawMessage
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, rows.Err()
}

// Put stores a value under a key, replacing what was there. The value has
// been checked to be JSON by the caller; the store does not look further.
func (p *Preferences) Put(ctx context.Context, userID, key string, value json.RawMessage) error {
	if !ValidKey(key) {
		return fmt.Errorf("preference key %q is not allowed", key)
	}
	_, err := p.Pool.Exec(ctx,
		`insert into auth.preferences (user_id, key, value)
		 values ($1, $2, $3)
		 on conflict (user_id, key) do update
		    set value      = excluded.value,
		        updated_at = now()`,
		userID, key, value)
	if err != nil {
		return fmt.Errorf("write preference: %w", err)
	}
	return nil
}

// Delete removes a key. Removing one that is not there is not an error:
// the outcome the caller asked for is the outcome either way.
func (p *Preferences) Delete(ctx context.Context, userID, key string) error {
	if _, err := p.Pool.Exec(ctx,
		`delete from auth.preferences where user_id = $1 and key = $2`, userID, key); err != nil {
		return fmt.Errorf("delete preference: %w", err)
	}
	return nil
}
