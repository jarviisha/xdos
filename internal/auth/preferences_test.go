package auth

import (
	"context"
	"encoding/json"
	"testing"
)

func TestValidKey(t *testing.T) {
	for key, want := range map[string]bool{
		"layout.cockpit":         true,
		"thresholds":             true,
		"a":                      true,
		"table_sales-1":          true,
		"":                       false,
		".hidden":                false,
		"Layout":                 false,
		"a/b":                    false,
		"../etc":                 false,
		"x y":                    false,
		string(make([]byte, 65)): false,
	} {
		if got := ValidKey(key); got != want {
			t.Errorf("ValidKey(%q) = %v, want %v", key, got, want)
		}
	}
	long := "k"
	for len(long) < 64 {
		long += "k"
	}
	if !ValidKey(long) {
		t.Errorf("a 64-character key is refused")
	}
	if ValidKey(long + "k") {
		t.Errorf("a 65-character key is accepted")
	}
}

func testPreferences(t *testing.T) (*Users, *Preferences) {
	t.Helper()
	users := testUsers(t)
	return users, &Preferences{Pool: users.Pool}
}

func TestPreferencesRoundTrip(t *testing.T) {
	users, prefs := testPreferences(t)
	ctx := context.Background()
	if err := users.Put(ctx, "alice", "*", RoleReader, GeneratePassword()); err != nil {
		t.Fatalf("Put user: %v", err)
	}

	all, err := prefs.All(ctx, "alice")
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if all == nil || len(all) != 0 {
		t.Fatalf("a fresh account has %v, want an empty map", all)
	}

	if err := prefs.Put(ctx, "alice", "layout.cockpit", json.RawMessage(`{"v":1,"blocks":[]}`)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := prefs.Put(ctx, "alice", "layout.cockpit", json.RawMessage(`{"v":1,"blocks":["a"]}`)); err != nil {
		t.Fatalf("Put again: %v", err)
	}
	if err := prefs.Put(ctx, "alice", "thresholds", json.RawMessage(`{"warn":0.1}`)); err != nil {
		t.Fatalf("Put second key: %v", err)
	}

	all, err = prefs.All(ctx, "alice")
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("stored %d keys, want 2: %v", len(all), all)
	}
	var layout struct{ Blocks []string }
	if err := json.Unmarshal(all["layout.cockpit"], &layout); err != nil {
		t.Fatalf("stored layout is not json: %v", err)
	}
	if len(layout.Blocks) != 1 {
		t.Errorf("second Put did not replace the first: %s", all["layout.cockpit"])
	}

	if err := prefs.Delete(ctx, "alice", "thresholds"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := prefs.Delete(ctx, "alice", "thresholds"); err != nil {
		t.Errorf("deleting an absent key is an error: %v", err)
	}
	all, _ = prefs.All(ctx, "alice")
	if _, ok := all["thresholds"]; ok {
		t.Errorf("deleted key still stored")
	}
}

func TestPreferencesBelongToAnAccount(t *testing.T) {
	users, prefs := testPreferences(t)
	ctx := context.Background()

	if err := prefs.Put(ctx, "nobody", "layout.cockpit", json.RawMessage(`{}`)); err == nil {
		t.Errorf("a preference was stored for an account that does not exist")
	}
	if err := prefs.Put(ctx, "alice", "not a key", json.RawMessage(`{}`)); err == nil {
		t.Errorf("a preference was stored under a key the api would not accept")
	}

	if err := users.Put(ctx, "alice", "*", RoleReader, GeneratePassword()); err != nil {
		t.Fatalf("Put user: %v", err)
	}
	if err := prefs.Put(ctx, "alice", "layout.cockpit", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, err := users.Remove(ctx, "alice"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	var n int
	if err := users.Pool.QueryRow(ctx, `select count(*) from auth.preferences where user_id = 'alice'`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Errorf("%d preferences outlive the account they belong to", n)
	}
}
