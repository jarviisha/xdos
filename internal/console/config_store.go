package console

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxConfigSize bounds one stored configuration. The largest real one in the
// project is a few hundred lines; this is room for ten of them and a refusal
// long before anything that would be a way to fill the disk through a form.
const MaxConfigSize = 256 << 10

// MaxSecretSize bounds one secret. A connection string with a password in it
// is the longest thing a source has needed.
const MaxSecretSize = 4 << 10

// Configs is the stored source configuration and its history. Every save adds
// a version and none is ever edited: what git used to hold is held here
// instead, because the configuration no longer lives in a file somebody
// commits.
type Configs struct {
	Pool *pgxpool.Pool
}

// Version is one saved configuration. Body is empty in a listing, which is
// about when and by whom rather than about the text.
type Version struct {
	Version int64     `json:"version"`
	SavedAt time.Time `json:"savedAt"`
	SavedBy string    `json:"savedBy"`
	Note    string    `json:"note,omitempty"`
	Body    string    `json:"body,omitempty"`
}

// Current returns the configuration the collector runs on, or nil when none
// has been saved and the deployment is still running on its file.
func (c *Configs) Current(ctx context.Context) (*Version, error) {
	var v Version
	err := c.Pool.QueryRow(ctx,
		`select version, body, saved_at, saved_by, note
		   from raw.source_config
		  order by version desc
		  limit 1`).Scan(&v.Version, &v.Body, &v.SavedAt, &v.SavedBy, &v.Note)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read source configuration: %w", err)
	}
	return &v, nil
}

// Get returns one version by number, body included, for showing what an older
// one said and for rolling back to it.
func (c *Configs) Get(ctx context.Context, version int64) (*Version, error) {
	var v Version
	err := c.Pool.QueryRow(ctx,
		`select version, body, saved_at, saved_by, note
		   from raw.source_config where version = $1`, version).
		Scan(&v.Version, &v.Body, &v.SavedAt, &v.SavedBy, &v.Note)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read source configuration: %w", err)
	}
	return &v, nil
}

// Oldest returns the first configuration ever saved here, body and all. It is
// what fixes this deployment's source name: every row collected is stamped
// with it, so a later save that named another system would split one history
// in two and nothing downstream would report it.
func (c *Configs) Oldest(ctx context.Context) (*Version, error) {
	var v Version
	err := c.Pool.QueryRow(ctx,
		`select version, body, saved_at, saved_by, note
		   from raw.source_config
		  order by version asc
		  limit 1`).Scan(&v.Version, &v.Body, &v.SavedAt, &v.SavedBy, &v.Note)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read source configuration: %w", err)
	}
	return &v, nil
}

// History lists the saves, newest first, without their bodies.
func (c *Configs) History(ctx context.Context, limit int) ([]Version, error) {
	rows, err := c.Pool.Query(ctx,
		`select version, saved_at, saved_by, note
		   from raw.source_config
		  order by version desc
		  limit $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("read configuration history: %w", err)
	}
	defer rows.Close()
	var out []Version
	for rows.Next() {
		var v Version
		if err := rows.Scan(&v.Version, &v.SavedAt, &v.SavedBy, &v.Note); err != nil {
			return nil, fmt.Errorf("read configuration history: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// StaleError is a save refused because the newest version is not the one the
// caller edited. Current is the version that is newest now, for the caller to
// read before deciding again.
type StaleError struct {
	Current int64
}

func (e StaleError) Error() string {
	return fmt.Sprintf("the configuration was saved by somebody else since it was opened; version %d is current now", e.Current)
}

// Save records a new version. Nothing is overwritten, so the version before
// this one is still there to go back to.
//
// base, when given, is the version the caller edited — 0 for a deployment
// with nothing saved yet — and the save happens only if that is still the
// newest: two people editing the same version would otherwise each save
// their own text, the second replacing the first's without either knowing.
// The check and the insert are one transaction under a lock that keeps
// readers going and serialises writers, which is nothing on a table written a
// few times a month. nil is the unconditional save, for a caller that has no
// version in hand.
func (c *Configs) Save(ctx context.Context, body, by, note string, base *int64) (Version, error) {
	if len(body) > MaxConfigSize {
		return Version{}, fmt.Errorf("configuration is %d bytes, more than the %d allowed", len(body), MaxConfigSize)
	}
	tx, err := c.Pool.Begin(ctx)
	if err != nil {
		return Version{}, fmt.Errorf("save source configuration: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a rollback after commit is a no-op
	if base != nil {
		if _, err := tx.Exec(ctx, `lock table raw.source_config in exclusive mode`); err != nil {
			return Version{}, fmt.Errorf("save source configuration: %w", err)
		}
		var current int64
		if err := tx.QueryRow(ctx, `select coalesce(max(version), 0) from raw.source_config`).Scan(&current); err != nil {
			return Version{}, fmt.Errorf("save source configuration: %w", err)
		}
		if current != *base {
			return Version{}, StaleError{Current: current}
		}
	}
	var v Version
	err = tx.QueryRow(ctx,
		`insert into raw.source_config (body, saved_by, note)
		 values ($1, $2, $3)
		 returning version, body, saved_at, saved_by, note`,
		body, by, note).Scan(&v.Version, &v.Body, &v.SavedAt, &v.SavedBy, &v.Note)
	if err != nil {
		return Version{}, fmt.Errorf("save source configuration: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Version{}, fmt.Errorf("save source configuration: %w", err)
	}
	return v, nil
}

// Secrets holds the values a configuration names as ${NAME}. They are written
// here and read by the collector; nothing returns one to a browser.
//
// Sealer is the deployment's own key, or a sealer with none. With a key, what
// is stored is a box this key opens, so that a copy of the database is not a
// copy of the customer's credentials; without one, values are stored as they
// are given, which is what every deployment did before there was a key.
type Secrets struct {
	Pool   *pgxpool.Pool
	Sealer *Sealer
}

// Secret is one value's name and when it was last written. The value is
// deliberately absent: this type is what the console is allowed to see.
type Secret struct {
	Name      string    `json:"name"`
	UpdatedAt time.Time `json:"updatedAt"`
	UpdatedBy string    `json:"updatedBy"`
	// Sealed is false for a value stored before this deployment had a key.
	// It is the one thing about a value worth saying out loud, because the
	// answer is what a backup of this database would hand somebody.
	Sealed bool `json:"sealed"`
	// Current is false for a value this deployment can still read but did
	// not seal with the key it seals with now — one written before there was
	// a key, or under a key being rotated out. The reseal rewrites exactly
	// these.
	Current bool `json:"current"`
	// Readable is false for a value no configured key opens. A collection
	// run stops on one rather than calling the source without a credential,
	// so this is a fault the page has to show before the run does.
	Readable bool `json:"readable"`
}

// Names lists what has a stored value.
func (s *Secrets) Names(ctx context.Context) ([]Secret, error) {
	rows, err := s.Pool.Query(ctx,
		`select name, updated_at, updated_by, value from raw.source_secret order by name`)
	if err != nil {
		return nil, fmt.Errorf("read secrets: %w", err)
	}
	defer rows.Close()
	var out []Secret
	for rows.Next() {
		var secret Secret
		var stored string
		if err := rows.Scan(&secret.Name, &secret.UpdatedAt, &secret.UpdatedBy, &stored); err != nil {
			return nil, fmt.Errorf("read secrets: %w", err)
		}
		// Opened to say whether it can be, and under which key. The value is
		// read and dropped here: what leaves this method is three booleans
		// about it, which is what the console is allowed to know.
		secret.Sealed = Sealed(stored)
		_, current, err := s.Sealer.OpenWith(stored)
		secret.Current, secret.Readable = current, err == nil
		out = append(out, secret)
	}
	return out, rows.Err()
}

// Set writes one value, replacing what was there.
func (s *Secrets) Set(ctx context.Context, name, value, by string) error {
	if name == "" {
		return errors.New("a secret needs a name")
	}
	if value == "" {
		return fmt.Errorf("%s has no value: remove it instead of storing an empty one, or the run fails with a credential it cannot see is missing", name)
	}
	if len(value) > MaxSecretSize {
		return fmt.Errorf("%s is %d bytes, more than the %d allowed", name, len(value), MaxSecretSize)
	}
	value, err := s.Sealer.Seal(value)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if _, err := s.Pool.Exec(ctx,
		`insert into raw.source_secret (name, value, updated_by)
		 values ($1, $2, $3)
		 on conflict (name) do update
		    set value = excluded.value, updated_at = now(), updated_by = excluded.updated_by`,
		name, value, by); err != nil {
		return fmt.Errorf("write secret: %w", err)
	}
	return nil
}

// Delete removes one value, reporting whether there was one.
func (s *Secrets) Delete(ctx context.Context, name string) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `delete from raw.source_secret where name = $1`, name)
	if err != nil {
		return false, fmt.Errorf("delete secret: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// Lookup returns the values by name, for resolving a configuration. It is the
// only method that reads them, and its callers are the collector and the dry
// run the console asks for.
//
// A value this process cannot open stops the lookup rather than being left
// out: a run that went ahead without a credential would call the source
// without one and read the refusal as the source being down.
func (s *Secrets) Lookup(ctx context.Context) (map[string]string, error) {
	rows, err := s.Pool.Query(ctx, `select name, value from raw.source_secret`)
	if err != nil {
		return nil, fmt.Errorf("read secrets: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, stored string
		if err := rows.Scan(&name, &stored); err != nil {
			return nil, fmt.Errorf("read secrets: %w", err)
		}
		value, err := s.Sealer.Open(stored)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = value
	}
	return out, rows.Err()
}

// Reseal writes every value back through the sealer, and reports how many it
// changed. It is how a deployment that has just been given a key stops
// keeping its credentials in readable form, without anybody retyping them.
func (s *Secrets) Reseal(ctx context.Context, by string) (int, error) {
	if !s.Sealer.Sealing() {
		return 0, errors.New("no secret key is set, so there is nothing to seal values with")
	}
	rows, err := s.Pool.Query(ctx, `select name, value from raw.source_secret`)
	if err != nil {
		return 0, fmt.Errorf("read secrets: %w", err)
	}
	stored := map[string]string{}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			rows.Close()
			return 0, fmt.Errorf("read secrets: %w", err)
		}
		stored[name] = value
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("read secrets: %w", err)
	}

	changed := 0
	for name, value := range stored {
		opened, current, err := s.Sealer.OpenWith(value)
		if err != nil {
			return changed, fmt.Errorf("%s: %w", name, err)
		}
		if current {
			continue
		}
		// Plain, or sealed with a key on its way out. Either way it is
		// written back under the key this deployment seals with now.
		if err := s.Set(ctx, name, opened, by); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}
