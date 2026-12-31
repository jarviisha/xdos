package source

import (
	"context"
	"encoding/json"
	"testing"
)

// maxWalkPages bounds every walk this suite performs. A source that never
// returns an empty cursor would otherwise hang the test run the same way it
// hangs a nightly job.
const maxWalkPages = 100

// TestConformance runs every source implementation through the same suite.
// An interface without one is documentation: the four data-corrupting
// mistakes below are all invisible at runtime — the job succeeds, the numbers
// are wrong — so they have to be caught here.
//
// Implementations call it from their own test with a source built over
// recorded responses, so the suite never touches a live system.
func TestConformance(t *testing.T, s Source) {
	t.Helper()

	if err := validate(s); err != nil {
		t.Fatalf("self-description: %v", err)
	}

	for _, entity := range s.Entities() {
		t.Run(string(entity), func(t *testing.T) {
			ctx := context.Background()

			first, err := s.Fetch(ctx, FetchRequest{Entity: entity})
			if err != nil {
				t.Fatalf("first page: %v", err)
			}

			t.Run("payloads are valid json with a non-empty id", func(t *testing.T) {
				for i, r := range first.Records {
					if r.ExternalID == "" {
						t.Errorf("record %d: empty ExternalID, deduplication downstream keys on it", i)
					}
					if !json.Valid(r.Payload) {
						t.Errorf("record %d (%s): payload is not valid json", i, r.ExternalID)
					}
				}
			})

			t.Run("external ids are stable across identical requests", func(t *testing.T) {
				again, err := s.Fetch(ctx, FetchRequest{Entity: entity})
				if err != nil {
					t.Fatalf("refetch first page: %v", err)
				}
				if got, want := ids(again.Records), ids(first.Records); !equal(got, want) {
					t.Errorf("same request returned different ids\nfirst:  %v\nsecond: %v", want, got)
				}
			})

			t.Run("the cursor moves forward", func(t *testing.T) {
				if first.Cursor == "" {
					t.Skip("single page, nothing to continue from")
				}
				second, err := s.Fetch(ctx, FetchRequest{Entity: entity, Cursor: first.Cursor})
				if err != nil {
					t.Fatalf("second page: %v", err)
				}
				seen := make(map[string]bool, len(first.Records))
				for _, r := range first.Records {
					seen[r.ExternalID] = true
				}
				for _, r := range second.Records {
					if seen[r.ExternalID] {
						t.Errorf("id %q appears on both page 1 and page 2", r.ExternalID)
					}
				}
			})

			t.Run("the last page returns an empty cursor", func(t *testing.T) {
				cursor := first.Cursor
				for page := 1; cursor != ""; page++ {
					if page >= maxWalkPages {
						t.Fatalf("still paging after %d pages, the walk does not terminate", page)
					}
					next, err := s.Fetch(ctx, FetchRequest{Entity: entity, Cursor: cursor})
					if err != nil {
						t.Fatalf("page %d: %v", page+1, err)
					}
					if next.Cursor == cursor {
						t.Fatalf("page %d returned the cursor it was given, the walk does not advance", page+1)
					}
					cursor = next.Cursor
				}
			})

			t.Run("an empty cursor restarts the walk", func(t *testing.T) {
				restart, err := s.Fetch(ctx, FetchRequest{Entity: entity})
				if err != nil {
					t.Fatalf("restart: %v", err)
				}
				if got, want := ids(restart.Records), ids(first.Records); !equal(got, want) {
					t.Errorf("empty cursor did not return the first page\nfirst:   %v\nrestart: %v", want, got)
				}
			})

			t.Run("a cancelled context is honoured", func(t *testing.T) {
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				if _, err := s.Fetch(cancelled, FetchRequest{Entity: entity}); err == nil {
					t.Error("fetch with a cancelled context returned no error, a stuck job cannot be interrupted")
				}
			})
		})
	}
}

func ids(recs []Record) []string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = r.ExternalID
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
