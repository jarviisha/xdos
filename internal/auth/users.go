package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SessionTTL is how long a session lasts before the user signs in again. The
// cookie is the long-lived credential of the pair: the query token it is
// exchanged for expires in minutes.
const SessionTTL = 12 * time.Hour

// ScopeEverything is the scope that sees all rows. It stands alone: mixed
// into a list it would be compared against the data as a literal value, and
// the account would see the list instead of everything.
const ScopeEverything = "*"

// The two roles. An administrator configures the deployment from the
// console; a reader opens the cockpit. Which units either sees is the scope,
// a separate thing: seeing every unit does not make an administrator, and an
// administrator may be confined to one.
const (
	RoleAdmin  = "admin"
	RoleReader = "reader"
)

// ErrInvalidCredentials is the only answer a failed sign-in gets. Which half
// was wrong is not something a caller needs and not something worth telling
// whoever is asking.
var ErrInvalidCredentials = errors.New("invalid credentials")

// User is an account, the data it may see and what it may do.
type User struct {
	ID          string
	BranchScope string
	Role        string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Users is the credential store.
type Users struct {
	Pool *pgxpool.Pool
}

// Authenticate checks a sign-in.
func (u *Users) Authenticate(ctx context.Context, id, password string) (User, error) {
	var user User
	var hash string
	err := u.Pool.QueryRow(ctx,
		`select user_id, password_hash, branch_scope, role from auth.users where user_id = $1`,
		id).Scan(&user.ID, &hash, &user.BranchScope, &user.Role)

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Verified anyway, against a hash nobody knows the password to, so
		// that an unknown name costs the same as a wrong password.
		VerifyPassword(decoyHash(), password)
		return User{}, ErrInvalidCredentials
	case err != nil:
		return User{}, fmt.Errorf("read user: %w", err)
	}

	if !VerifyPassword(hash, password) {
		return User{}, ErrInvalidCredentials
	}
	return user, nil
}

// Get reads one account, and says whether there is one. It carries nothing
// that could verify a password: what asks for this is a request holding a
// signed session, which is asking whether the account behind it still exists
// and what it may see — not whether a password is right.
func (u *Users) Get(ctx context.Context, id string) (User, bool, error) {
	var user User
	err := u.Pool.QueryRow(ctx,
		`select user_id, branch_scope, role, created_at, updated_at from auth.users where user_id = $1`,
		id).Scan(&user.ID, &user.BranchScope, &user.Role, &user.CreatedAt, &user.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, fmt.Errorf("read user: %w", err)
	}
	return user, true, nil
}

// Put creates an account or replaces the password, scope and role of an
// existing one.
func (u *Users) Put(ctx context.Context, id, branchScope, role, password string) error {
	if err := validateUserFields(id, branchScope, role); err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	_, err = u.Pool.Exec(ctx,
		`insert into auth.users (user_id, password_hash, branch_scope, role)
		 values ($1, $2, $3, $4)
		 on conflict (user_id) do update
		    set password_hash = excluded.password_hash,
		        branch_scope  = excluded.branch_scope,
		        role          = excluded.role,
		        updated_at    = now()`,
		id, hash, branchScope, role)
	if err != nil {
		return fmt.Errorf("write user: %w", err)
	}
	return nil
}

// Remove deletes an account. It reports whether there was one to delete, so
// that removing a name that does not exist is visibly not the same as
// revoking access.
//
// Sessions already issued are signed, not stored. What ends them is that
// every request reads the account back: a session naming a row that is no
// longer here is refused on the next request rather than at its expiry.
func (u *Users) Remove(ctx context.Context, id string) (bool, error) {
	tag, err := u.Pool.Exec(ctx, `delete from auth.users where user_id = $1`, id)
	if err != nil {
		return false, fmt.Errorf("remove user: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// List returns every account, without any material that could verify a
// password.
func (u *Users) List(ctx context.Context) ([]User, error) {
	rows, err := u.Pool.Query(ctx,
		`select user_id, branch_scope, role, created_at, updated_at from auth.users order by user_id`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var out []User
	for rows.Next() {
		var user User
		if err := rows.Scan(&user.ID, &user.BranchScope, &user.Role, &user.CreatedAt, &user.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, user)
	}
	return out, rows.Err()
}

// validateUserFields refuses an account that could be stored but never used,
// or one whose scope would quietly mean something narrower than it reads.
//
// Both fields end up inside a signed session payload, so a value that would
// break that payload is rejected here rather than at every sign-in attempt
// afterwards.
func validateUserFields(id, branchScope, role string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("user has no name")
	}
	if strings.TrimSpace(branchScope) == "" {
		return errors.New("user has no scope: an account that sees nothing cannot sign in, and one that sees everything must say so with *")
	}
	if role != RoleAdmin && role != RoleReader {
		return fmt.Errorf("role %q is not %s or %s: what an account may do is stated, never assumed from what it may see", role, RoleAdmin, RoleReader)
	}
	for _, field := range []string{id, branchScope} {
		if strings.Contains(field, fieldSeparator) {
			return fmt.Errorf("%q contains %q", field, fieldSeparator)
		}
	}
	return validateScope(branchScope)
}

// validateScope refuses the two ways a scope reads as one thing and filters as
// another. Both are silent: the account signs in, queries succeed, and rows
// are missing with nothing reporting why.
func validateScope(branchScope string) error {
	if branchScope == ScopeEverything {
		return nil
	}
	for _, part := range strings.Split(branchScope, ",") {
		if part == "" || strings.TrimSpace(part) != part {
			return fmt.Errorf("scope %q has an empty or padded entry: write it as BM,NL", branchScope)
		}
		if part == ScopeEverything {
			return fmt.Errorf("scope %q mixes %s with a list, which filters to the list and not to everything", branchScope, ScopeEverything)
		}
	}
	return nil
}
