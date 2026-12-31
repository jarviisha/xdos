package console

import (
	"strings"
	"testing"
)

// The project declares only the columns it has something to say about, so a
// writer that treated the declaration as the whole set would drop the rest of
// a rule in silence: the seed still loads and every model reading a dropped
// column classifies nothing. This is that failure, caught.
func TestARuleKeepsEveryColumnItHas(t *testing.T) {
	rule := Rule{Name: "cfg_account_map", Rows: []map[string]any{
		{"account_prefix": "511", "role": "revenue", "note": "doanh thu"},
		{"account_prefix": "632", "role": "cogs", "note": "gia von"},
	}}

	var out strings.Builder
	// What _seeds.yml says about this rule: two of its three columns.
	if err := rule.WriteCSV(&out, []string{"account_prefix", "role"}); err != nil {
		t.Fatalf("WriteCSV: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if lines[0] != "account_prefix,role,note" {
		t.Fatalf("header = %q, want the declared columns first and the rest after", lines[0])
	}
	if lines[1] != "511,revenue,doanh thu" {
		t.Errorf("row = %q", lines[1])
	}
}

// A rule read from a file and written back out is the same table.
func TestARuleRoundTripsThroughCSV(t *testing.T) {
	const original = "status_raw,is_posted,note\nC,true,posted\nK,false,provisional\n"
	rows, err := ReadCSV(strings.NewReader(original))
	if err != nil {
		t.Fatalf("ReadCSV: %v", err)
	}
	var out strings.Builder
	if err := (Rule{Rows: rows}).WriteCSV(&out, []string{"status_raw"}); err != nil {
		t.Fatalf("WriteCSV: %v", err)
	}
	if out.String() != original {
		t.Errorf("round trip changed the table:\n%s\nwant:\n%s", out.String(), original)
	}
}
