package decl

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"xdos/internal/source"
)

// recordedRows stands in for a database: it serves rows from memory and
// pages them the way a keyset statement would, so the walk can be exercised
// without a server. The statement itself is not read — what the source
// binds, and what it does with what comes back, is what is under test.
type recordedRows struct {
	columns []string
	types   []string
	rows    [][]any
	cursor  []string
	queries int
	closed  bool
}

func (r *recordedRows) Query(_ context.Context, _ string, args []sql.NamedArg) (*resultSet, error) {
	r.queries++
	named := map[string]any{}
	for _, a := range args {
		named[a.Name] = a.Value
	}
	size, ok := named["size"].(int)
	if !ok {
		return nil, fmt.Errorf("@size not bound")
	}
	position := map[string]int{}
	for i, c := range r.columns {
		position[c] = i
	}
	var after []any
	for i := range r.cursor {
		v, ok := named[fmt.Sprintf("cursor_%d", i+1)]
		if !ok {
			return nil, fmt.Errorf("@cursor_%d not bound", i+1)
		}
		after = append(after, v)
	}
	var page [][]any
	sorted := append([][]any(nil), r.rows...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return compareKey(sorted[i], sorted[j], r.cursor, position) < 0
	})
	for _, row := range sorted {
		key := make([]any, len(r.cursor))
		for i, c := range r.cursor {
			key[i] = row[position[c]]
		}
		if compareValues(key, after) > 0 {
			page = append(page, row)
		}
		if len(page) == size {
			break
		}
	}
	return &resultSet{Columns: r.columns, Types: r.types, Rows: page}, nil
}

func (r *recordedRows) Close() error { r.closed = true; return nil }

func compareKey(a, b []any, cursor []string, position map[string]int) int {
	ka := make([]any, len(cursor))
	kb := make([]any, len(cursor))
	for i, c := range cursor {
		ka[i], kb[i] = a[position[c]], b[position[c]]
	}
	return compareValues(ka, kb)
}

func compareValues(a, b []any) int {
	for i := range a {
		switch x := a[i].(type) {
		case int64:
			y := toInt64(b[i])
			if x != y {
				if x < y {
					return -1
				}
				return 1
			}
		case string:
			y := b[i].(string)
			if x != y {
				return strings.Compare(x, y)
			}
		case time.Time:
			y := b[i].(time.Time)
			if !x.Equal(y) {
				if x.Before(y) {
					return -1
				}
				return 1
			}
		}
	}
	return 0
}

func toInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	}
	panic(fmt.Sprintf("%T is not an integer", v))
}

func sqlConfig(t *testing.T, entities string) *Config {
	t.Helper()
	cfg, err := Parse([]byte("name: tables\nkind: sql\ndriver: sqlserver\ndsn: ${TABLES_DSN}\nentities:\n" + entities))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	return cfg
}

const journalEntity = `
  ledger:
    sql: |
      select top (@size) * from JDT1
      where TransId > @cursor_1 or (TransId = @cursor_1 and Line_ID > @cursor_2)
      order by TransId, Line_ID
    id_field: [TransId, Line_ID]
    cursor_fields: [TransId, Line_ID]
    cursor_start: [0, -1]
    page_size: 2
    full: true
`

func journalRows() *recordedRows {
	stamp := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	return &recordedRows{
		columns: []string{"TransId", "Line_ID", "Account", "Debit", "RefDate", "Memo"},
		types:   []string{"INT", "INT", "NVARCHAR", "DECIMAL", "DATETIME", "NVARCHAR"},
		cursor:  []string{"TransId", "Line_ID"},
		rows: [][]any{
			{int64(1), int64(0), "131", []byte("500000.000000"), stamp, "INV1"},
			{int64(1), int64(1), "5111", []byte("0.000000"), stamp, nil},
			{int64(2), int64(0), "6321", []byte("300000.000000"), stamp, "cost"},
			{int64(2), int64(1), "1561", []byte("0.000000"), stamp, nil},
			{int64(3), int64(0), "1121", []byte("1200000.000000"), stamp.AddDate(0, 1, 0), "RC1"},
		},
	}
}

func TestSQLSourceConformance(t *testing.T) {
	cfg := sqlConfig(t, journalEntity)
	source.TestConformance(t, &sqlSource{cfg: cfg, db: journalRows()})
}

// The walk reads every row exactly once, two a page, and ends on the short
// page; the cursor carries the last row's key and nothing else.
func TestSQLSourceWalksTheKeyset(t *testing.T) {
	cfg := sqlConfig(t, journalEntity)
	rows := journalRows()
	src := &sqlSource{cfg: cfg, db: rows}

	var ids []string
	cursor := ""
	for pages := 0; ; pages++ {
		page, err := src.Fetch(context.Background(), source.FetchRequest{Entity: "ledger", Cursor: cursor})
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		for _, r := range page.Records {
			ids = append(ids, r.ExternalID)
		}
		if pages == 0 && page.Cursor != `{"k":[{"n":1},{"n":1}]}` {
			t.Errorf("cursor after the first page = %s", page.Cursor)
		}
		if page.Cursor == "" {
			break
		}
		cursor = page.Cursor
		if pages > 10 {
			t.Fatal("the walk does not end")
		}
	}
	if got := strings.Join(ids, " "); got != "1|0 1|1 2|0 2|1 3|0" {
		t.Errorf("ids = %s", got)
	}
	if rows.queries != 3 {
		t.Errorf("queries = %d, want 3: two full pages and the short one", rows.queries)
	}
}

// A decimal is stored with every digit the system had, as a number; a null
// is a null; a time is a time.
func TestSQLSourceKeepsValuesExact(t *testing.T) {
	cfg := sqlConfig(t, journalEntity)
	src := &sqlSource{cfg: cfg, db: journalRows()}
	page, err := src.Fetch(context.Background(), source.FetchRequest{Entity: "ledger"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"Account":"131","Debit":500000.000000,"Line_ID":0,"Memo":"INV1","RefDate":"2026-01-15T00:00:00Z","TransId":1}`
	if got := string(page.Records[0].Payload); got != want {
		t.Errorf("payload\n got %s\nwant %s", got, want)
	}
	var second map[string]any
	if err := json.Unmarshal(page.Records[1].Payload, &second); err != nil {
		t.Fatal(err)
	}
	if v, ok := second["Memo"]; !ok || v != nil {
		t.Errorf("a null column is a JSON null, got %v", second)
	}
}

// Two columns of one name is what a join looks like, and one value would
// vanish under the other's name.
func TestSQLSourceRefusesADuplicateColumn(t *testing.T) {
	cfg := sqlConfig(t, journalEntity)
	rows := journalRows()
	rows.columns = []string{"TransId", "Line_ID", "Account", "Debit", "RefDate", "Account"}
	src := &sqlSource{cfg: cfg, db: rows}
	_, err := src.Fetch(context.Background(), source.FetchRequest{Entity: "ledger"})
	if err == nil || !strings.Contains(err.Error(), "Account appears twice") {
		t.Errorf("err = %v", err)
	}
}

// A driver value the code has not met is refused, not rendered.
func TestJSONValueRefusesTheUnknown(t *testing.T) {
	if _, err := jsonValue(struct{}{}, "SQL_VARIANT"); err == nil {
		t.Error("an unknown type was rendered")
	}
	guid, err := jsonValue([]byte{0x33, 0x22, 0x11, 0x00, 0x55, 0x44, 0x77, 0x66, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}, "UNIQUEIDENTIFIER")
	if err != nil || guid != "00112233-4455-6677-8899-aabbccddeeff" {
		t.Errorf("guid = %v, %v", guid, err)
	}
	if v, _ := jsonValue([]byte("12.50"), "MONEY"); v != json.Number("12.50") {
		t.Errorf("money = %#v", v)
	}
}

func TestValidateSQLNamesEveryProblem(t *testing.T) {
	cases := []struct{ name, yaml, want string }{
		{"no driver", "name: t\nkind: sql\ndsn: ${D}\nentities:\n  ledger: {sql: 'select top (@size) * from T where K > @cursor_1', id_field: K, cursor_fields: [K], cursor_start: [0], page_size: 10, full: true}\n", "driver is empty"},
		{"unknown driver", "name: t\nkind: sql\ndriver: oracle\ndsn: ${D}\nentities:\n  ledger: {sql: 'select top (@size) * from T where K > @cursor_1', id_field: K, cursor_fields: [K], cursor_start: [0], page_size: 10, full: true}\n", `driver "oracle" is not linked`},
		{"rest fields on sql", "name: t\nkind: sql\ndriver: sqlserver\ndsn: ${D}\nbase_url: http://x\nentities:\n  ledger: {sql: 'select top (@size) * from T where K > @cursor_1', id_field: K, cursor_fields: [K], cursor_start: [0], page_size: 10, full: true}\n", "base_url, auth, headers and rate_limit belong to kind rest"},
		{"no size", "name: t\nkind: sql\ndriver: sqlserver\ndsn: ${D}\nentities:\n  ledger: {sql: 'select * from T where K > @cursor_1', id_field: K, cursor_fields: [K], cursor_start: [0], page_size: 10, full: true}\n", "does not bind @size"},
		{"cursor not bound", "name: t\nkind: sql\ndriver: sqlserver\ndsn: ${D}\nentities:\n  ledger: {sql: 'select top (@size) * from T', id_field: K, cursor_fields: [K], cursor_start: [0], page_size: 10, full: true}\n", "does not bind @cursor_1"},
		{"start mismatch", "name: t\nkind: sql\ndriver: sqlserver\ndsn: ${D}\nentities:\n  ledger: {sql: 'select top (@size) * from T where K > @cursor_1', id_field: K, cursor_fields: [K, L], cursor_start: [0], page_size: 10, full: true}\n", "cursor_start has 1 values for 2 cursor_fields"},
		{"stray parameter", "name: t\nkind: sql\ndriver: sqlserver\ndsn: ${D}\nentities:\n  ledger: {sql: 'select top (@size) * from T where K > @cursor_1 and D > @since', id_field: K, cursor_fields: [K], cursor_start: [0], page_size: 10, full: true}\n", "binds @since, which nothing supplies"},
		{"not full", "name: t\nkind: sql\ndriver: sqlserver\ndsn: ${D}\nentities:\n  ledger: {sql: 'select top (@size) * from T where K > @cursor_1', id_field: K, cursor_fields: [K], cursor_start: [0], page_size: 10}\n", "needs full: true"},
		{"window on sql", "name: t\nkind: sql\ndriver: sqlserver\ndsn: ${D}\nentities:\n  ledger: {sql: 'select top (@size) * from T where K > @cursor_1', id_field: K, cursor_fields: [K], cursor_start: [0], page_size: 10, window: {start_param: a, end_param: b, format: date, chunk: 720h}}\n", "not supported for kind sql"},
		{"sql fields on rest", "name: t\nkind: rest\nbase_url: http://x\nentities:\n  ledger: {path: /l, id_field: K, full: true, sql: 'select 1'}\n", "belong to kind sql"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Parse([]byte(tc.yaml))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			err = cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error does not say %q:\n%v", tc.want, err)
			}
		})
	}
}

// Against a real server, when one is named. Every check above ran without
// one; this is the driver, the binding and the type names meeting the
// genuine article.
func TestSQLSourceAgainstAServer(t *testing.T) {
	dsn := os.Getenv("XDOS_TEST_MSSQL_DSN")
	if dsn == "" {
		t.Skip("set XDOS_TEST_MSSQL_DSN to run against a SQL Server")
	}
	cfg := sqlConfig(t, `
  account:
    sql: |
      select top (@size) name, object_id, type, create_date from sys.objects
      where object_id > @cursor_1 order by object_id
    id_field: object_id
    cursor_fields: [object_id]
    cursor_start: [-2147483648]
    page_size: 5
    full: true
`)
	cfg.DSN = dsn
	src, err := newSQL(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	first, err := src.Fetch(context.Background(), source.FetchRequest{Entity: "account"})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Records) != 5 || first.Cursor == "" {
		t.Fatalf("first page: %d records, cursor %q", len(first.Records), first.Cursor)
	}
	second, err := src.Fetch(context.Background(), source.FetchRequest{Entity: "account", Cursor: first.Cursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Records) == 0 || second.Records[0].ExternalID == first.Records[4].ExternalID {
		t.Errorf("the second page does not continue past the first: %v", second.Records)
	}
	var row map[string]any
	if err := json.Unmarshal(first.Records[0].Payload, &row); err != nil {
		t.Fatal(err)
	}
	if _, ok := row["create_date"].(string); !ok {
		t.Errorf("a datetime column is not text in the payload: %v", row)
	}
}
