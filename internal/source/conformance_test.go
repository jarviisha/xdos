package source

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// pagedSource is a minimal in-memory implementation used to exercise the
// conformance suite itself. It paginates by offset, which is the shape most
// likely to expose an off-by-one in the suite's walk.
type pagedSource struct {
	name     string
	entities []Entity
	perPage  int
	count    int
}

func (s *pagedSource) Name() string       { return s.name }
func (s *pagedSource) Entities() []Entity { return s.entities }

func (s *pagedSource) Fetch(ctx context.Context, req FetchRequest) (FetchPage, error) {
	if err := ctx.Err(); err != nil {
		return FetchPage{}, err
	}
	offset := 0
	if req.Cursor != "" {
		raw, ok := strings.CutPrefix(req.Cursor, "offset=")
		if !ok {
			return FetchPage{}, fmt.Errorf("malformed cursor %q", req.Cursor)
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return FetchPage{}, fmt.Errorf("malformed cursor %q: %w", req.Cursor, err)
		}
		offset = n
	}

	var page FetchPage
	for i := offset; i < offset+s.perPage && i < s.count; i++ {
		page.Records = append(page.Records, Record{
			ExternalID: fmt.Sprintf("%s-%04d", req.Entity, i),
			Payload:    json.RawMessage(fmt.Sprintf(`{"id":%d}`, i)),
		})
	}
	if end := offset + len(page.Records); end < s.count {
		page.Cursor = "offset=" + strconv.Itoa(end)
	}
	return page, nil
}

func TestConformanceSuite(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
	}{
		{"empty source", 0},
		{"single partial page", 1},
		{"exactly one full page", 2},
		{"several pages", 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			TestConformance(t, &pagedSource{
				name:     "fake",
				entities: []Entity{Invoice, Customer},
				perPage:  2,
				count:    tc.count,
			})
		})
	}
}

func TestValidateRejectsBrokenSelfDescription(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  Source
		want string
	}{
		{"blank name", &pagedSource{entities: []Entity{Invoice}}, "empty Name()"},
		{"no entities", &pagedSource{name: "fake"}, "supplies nothing"},
		{"entity outside the vocabulary", &pagedSource{name: "fake", entities: []Entity{"invoice_line"}}, "outside the shared vocabulary"},
		{"duplicate entity", &pagedSource{name: "fake", entities: []Entity{Invoice, Invoice}}, "twice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validate(tc.src)
			if err == nil {
				t.Fatalf("accepted a source that should have been refused")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestOpenUnknownSource(t *testing.T) {
	if _, err := Open("nope"); err == nil {
		t.Fatal("opening an unregistered source succeeded")
	}
}

func TestParseEntity(t *testing.T) {
	if _, err := ParseEntity("invoice"); err != nil {
		t.Errorf("invoice rejected: %v", err)
	}
	if _, err := ParseEntity("invoice_line"); err == nil {
		t.Error("invoice_line accepted, lines are exploded downstream and are not an entity")
	}

	for _, ok := range []string{"ledger.hd", "inventory.w1", "ledger.pk_2"} {
		e, err := ParseEntity(ok)
		if err != nil {
			t.Errorf("%s rejected: %v", ok, err)
		}
		if e.Base() != e.Base().Base() || e.Base() == e {
			t.Errorf("%s: Base() = %q", ok, e.Base())
		}
	}
	for _, bad := range []string{"ledger.", "ledger.HD", "ledger.hd.1n", "socai.hd", ".hd", "ledger.h d"} {
		if _, err := ParseEntity(bad); err == nil {
			t.Errorf("%s accepted; a qualifier is one lowercase word after a known name", bad)
		}
	}
	if Entity("ledger.hd").Base() != Ledger {
		t.Errorf("Base() of ledger.hd = %q", Entity("ledger.hd").Base())
	}
}
