package auth

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"xdos/internal/db"
)

// Checking a password is deliberately slow, so these tests use as few
// hashing operations as they can and still cover the store.
func testUsers(t *testing.T) *Users {
	t.Helper()
	dsn := os.Getenv("XDOS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set XDOS_TEST_DATABASE_URL to run account store tests")
	}
	return &Users{Pool: testPool(t)}
}

// testPool opens a database these tests may empty, and empties it.
//
// A database of their own, never the one named: these tests truncate the
// accounts table, and the name a developer has to hand is their own
// deployment's. Emptying that is emptying a running system's accounts, which
// is a lesson nobody should learn twice. A server that will not create one is
// left alone and the tests skip.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("XDOS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set XDOS_TEST_DATABASE_URL to run account store tests")
	}
	ctx := context.Background()

	own, ok := ownDatabase(t, ctx, dsn)
	if !ok {
		t.Skip("this server will not create a database of these tests' own")
	}
	pool, err := db.Open(ctx, own)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := db.ApplySchema(ctx, pool); err != nil {
		t.Fatalf("schema: %v", err)
	}
	// Cascades to what belongs to an account, such as its preferences.
	if _, err := pool.Exec(ctx, `truncate auth.users cascade`); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if _, err := pool.Exec(ctx, `truncate auth.audit_log`); err != nil {
		t.Fatalf("reset: %v", err)
	}
	return pool
}

// ownDatabase returns a connection string to a database only these tests use,
// creating it if it is not there, and says whether it got one.
func ownDatabase(t *testing.T, ctx context.Context, dsn string) (string, bool) {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme == "" {
		return "", false
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" {
		return "", false
	}
	if strings.HasSuffix(name, "_auth") {
		return dsn, true
	}

	admin, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer admin.Close()
	own := name + "_auth"
	if _, err := admin.Exec(ctx, `create database `+pgx.Identifier{own}.Sanitize()); err != nil {
		// Already there is the ordinary case after the first run; anything
		// else means this server will not give the tests one of their own,
		// and the one named is not theirs to empty.
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42P04" {
			t.Logf("no database of these tests' own: %v", err)
			return "", false
		}
	}
	mine := *u
	mine.Path = "/" + own
	return mine.String(), true
}

func TestAuthenticateAcceptsTheRightPasswordOnly(t *testing.T) {
	users := testUsers(t)
	ctx := context.Background()
	password := GeneratePassword()

	if err := users.Put(ctx, "alice", "BM,NL", RoleReader, password); err != nil {
		t.Fatalf("Put: %v", err)
	}

	user, err := users.Authenticate(ctx, "alice", password)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if user.ID != "alice" || user.BranchScope != "BM,NL" {
		t.Errorf("signed in as %+v", user)
	}

	if _, err := users.Authenticate(ctx, "alice", password+"x"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("a wrong password returned %v", err)
	}
}

func TestUnknownAccountIsRefusedLikeAWrongPassword(t *testing.T) {
	users := testUsers(t)
	if _, err := users.Authenticate(context.Background(), "nobody", "whatever"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("an unknown account returned %v, which distinguishes it from a wrong password", err)
	}
}

func TestPutReplacesScopeAndPassword(t *testing.T) {
	users := testUsers(t)
	ctx := context.Background()
	first, second := GeneratePassword(), GeneratePassword()

	if err := users.Put(ctx, "alice", "BM", RoleReader, first); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := users.Put(ctx, "alice", "NL", RoleAdmin, second); err != nil {
		t.Fatalf("Put again: %v", err)
	}

	accounts, err := users.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("stored %d accounts for one name", len(accounts))
	}
	if accounts[0].BranchScope != "NL" {
		t.Errorf("scope is %q, want the replacement", accounts[0].BranchScope)
	}
	if !accounts[0].UpdatedAt.After(accounts[0].CreatedAt) {
		t.Error("the change was not recorded")
	}

	if _, err := users.Authenticate(ctx, "alice", first); !errors.Is(err, ErrInvalidCredentials) {
		t.Error("the replaced password still works")
	}
}

func TestRemove(t *testing.T) {
	users := testUsers(t)
	ctx := context.Background()
	password := GeneratePassword()

	if err := users.Put(ctx, "alice", "BM", RoleReader, password); err != nil {
		t.Fatalf("Put: %v", err)
	}

	removed, err := users.Remove(ctx, "alice")
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if !removed {
		t.Fatal("Remove reported nothing to delete")
	}
	if _, err := users.Authenticate(ctx, "alice", password); !errors.Is(err, ErrInvalidCredentials) {
		t.Error("a removed account can still sign in")
	}

	removed, err = users.Remove(ctx, "alice")
	if err != nil {
		t.Fatalf("Remove again: %v", err)
	}
	if removed {
		t.Error("removing a name twice reported success both times")
	}
}

func TestPutRefusesAccountsThatCouldNeverSignIn(t *testing.T) {
	users := testUsers(t)
	ctx := context.Background()

	for _, tc := range []struct {
		name  string
		id    string
		scope string
	}{
		{"no name", "", "BM"},
		{"no scope", "alice", ""},
		{"scope is only spaces", "alice", "  "},
		{"separator in the name", "al|ice", "BM"},
		{"separator in the scope", "alice", "BM|NL"},
		{"padded scope entry", "alice", "BM, NL"},
		{"empty scope entry", "alice", "BM,,NL"},
		{"trailing comma", "alice", "BM,"},
		{"everything mixed into a list", "alice", "*,BM"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := users.Put(ctx, tc.id, tc.scope, RoleReader, GeneratePassword()); err == nil {
				t.Error("stored")
			}
		})
	}

	accounts, err := users.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(accounts) != 0 {
		t.Errorf("stored %d accounts that were all refused", len(accounts))
	}
}

func TestPutAcceptsEverythingAsAScope(t *testing.T) {
	users := testUsers(t)
	if err := users.Put(context.Background(), "ops", ScopeEverything, RoleAdmin, GeneratePassword()); err != nil {
		t.Fatalf("Put: %v", err)
	}
}

func TestPutRefusesAWeakPassword(t *testing.T) {
	users := testUsers(t)
	if err := users.Put(context.Background(), "alice", "BM", RoleReader, "short"); err == nil {
		t.Fatal("stored an account with a five-character password")
	}
}

// What an account may do is stated, never assumed from what it may see: a
// role outside the two is refused, and the one stored is the one read back.
func TestPutRefusesAnUnknownRoleAndReadsBackTheOne(t *testing.T) {
	users := testUsers(t)
	ctx := context.Background()
	if err := users.Put(ctx, "alice", ScopeEverything, "owner", GeneratePassword()); err == nil {
		t.Fatal("stored a role nobody defined")
	}
	if err := users.Put(ctx, "alice", ScopeEverything, RoleReader, GeneratePassword()); err != nil {
		t.Fatalf("put: %v", err)
	}
	got, found, err := users.Get(ctx, "alice")
	if err != nil || !found {
		t.Fatalf("get: %v %v", found, err)
	}
	if got.Role != RoleReader || got.BranchScope != ScopeEverything {
		t.Fatalf("read back %+v: seeing everything and administering are two things", got)
	}
}
