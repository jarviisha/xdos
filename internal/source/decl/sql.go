package decl

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	// Registers the "sqlserver" driver. The binary carries one driver per
	// name in sqlDrivers, and nothing else of this module: the Azure and
	// Kerberos packages beside it are not imported.
	_ "github.com/microsoft/go-mssqldb"

	"xdos/internal/source"
)

// sqlSource walks a system's tables directly. The walk is the same one the
// framework drives for a rest system — a page at a time, a cursor between —
// and the page is a keyset: the statement in the configuration reads rows
// past the last row's key, at most @size of them. Each run starts from
// cursor_start and reads the whole table; the framework's watermark then
// tells what stopped appearing.
//
// Nothing here understands a row. Every column comes back under its own
// name, as the driver typed it, and is stored as one JSON object — the
// principle that the collector does not parse holds for a table the same
// way it holds for a payload.
type sqlSource struct {
	cfg *Config
	db  rowReader
}

// rowReader is the one thing the source needs from a database: a statement,
// its parameters, the rows that come back. *sql.DB provides it through
// liveDB; a test provides recorded rows.
type rowReader interface {
	Query(ctx context.Context, statement string, args []sql.NamedArg) (*resultSet, error)
	Close() error
}

// resultSet is a page as the reader hands it over: column names, the driver's
// type name per column, and rows of values in column order.
type resultSet struct {
	Columns []string
	Types   []string
	Rows    [][]any
}

// newSQL builds a source over a database. The DSN has been resolved and the
// configuration validated by the caller.
func newSQL(cfg *Config) (*sqlSource, error) {
	if strings.Contains(cfg.DSN, "${") {
		return nil, fmt.Errorf("dsn still holds an unresolved reference")
	}
	db, err := sql.Open(cfg.Driver, cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", cfg.Driver, err)
	}
	// One connection at a time: a walk is sequential, and a second
	// connection would only be a second session for the other end to see.
	db.SetMaxOpenConns(1)
	return &sqlSource{cfg: cfg, db: liveDB{db: db, timeout: cfg.Timeout.Duration()}}, nil
}

func (s *sqlSource) Name() string { return s.cfg.Name }

func (s *sqlSource) Entities() []source.Entity { return s.cfg.entityNames() }

func (s *sqlSource) Close() error { return s.db.Close() }

// keyset is where a walk over one table is: the cursor fields of the last
// row read. It travels as the opaque cursor, so it has to survive storage
// and a restart, and a time has to come back as a time — bound as text it
// would be compared by the other end's parsing rules, not ours.
type keyset struct {
	Values []keyValue `json:"k"`
}

type keyValue struct {
	Number *json.Number `json:"n,omitempty"`
	Text   *string      `json:"s,omitempty"`
	Time   *time.Time   `json:"t,omitempty"`
}

func (k keyset) encode() string {
	out, err := json.Marshal(k)
	if err != nil {
		panic(err)
	}
	return string(out)
}

func decodeKeyset(cursor string) (keyset, error) {
	var k keyset
	if cursor == "" {
		return k, nil
	}
	if err := json.Unmarshal([]byte(cursor), &k); err != nil {
		return k, fmt.Errorf("stored cursor %q cannot be read: %w", cursor, err)
	}
	return k, nil
}

// bindable is the value a key part is handed to the driver as.
func (v keyValue) bindable() (any, error) {
	switch {
	case v.Number != nil:
		if i, err := v.Number.Int64(); err == nil {
			return i, nil
		}
		f, err := v.Number.Float64()
		if err != nil {
			return nil, fmt.Errorf("cursor value %s is not a number", *v.Number)
		}
		return f, nil
	case v.Text != nil:
		return *v.Text, nil
	case v.Time != nil:
		return *v.Time, nil
	}
	return nil, fmt.Errorf("cursor value is empty")
}

// startKeyset is the first page's cursor, from the literals in cursor_start.
func startKeyset(e Entity) (keyset, error) {
	k := keyset{Values: make([]keyValue, 0, len(e.CursorStart))}
	for i, v := range e.CursorStart {
		kv, err := asKeyValue(v)
		if err != nil {
			return k, fmt.Errorf("cursor_start[%d]: %w", i, err)
		}
		k.Values = append(k.Values, kv)
	}
	return k, nil
}

// asKeyValue classifies a value read from a row or written in the file.
func asKeyValue(v any) (keyValue, error) {
	switch x := v.(type) {
	case int:
		n := json.Number(strconv.Itoa(x))
		return keyValue{Number: &n}, nil
	case int64:
		n := json.Number(strconv.FormatInt(x, 10))
		return keyValue{Number: &n}, nil
	case float64:
		n := json.Number(strconv.FormatFloat(x, 'f', -1, 64))
		return keyValue{Number: &n}, nil
	case json.Number:
		return keyValue{Number: &x}, nil
	case string:
		return keyValue{Text: &x}, nil
	case time.Time:
		return keyValue{Time: &x}, nil
	}
	return keyValue{}, fmt.Errorf("%T cannot be a cursor value; a key is a number, text or a time", v)
}

// Fetch reads one page of rows past the cursor and returns the cursor for
// the next.
func (s *sqlSource) Fetch(ctx context.Context, req source.FetchRequest) (source.FetchPage, error) {
	entity, ok := s.cfg.Entities[string(req.Entity)]
	if !ok {
		return source.FetchPage{}, fmt.Errorf("no entity %s in the configuration for %s", req.Entity, s.cfg.Name)
	}

	at, err := decodeKeyset(req.Cursor)
	if err != nil {
		return source.FetchPage{}, err
	}
	if req.Cursor == "" {
		if at, err = startKeyset(entity); err != nil {
			return source.FetchPage{}, fmt.Errorf("entity %s: %w", req.Entity, err)
		}
	}
	if len(at.Values) != len(entity.CursorFields) {
		return source.FetchPage{}, fmt.Errorf("entity %s: stored cursor has %d values for %d cursor_fields; the configuration changed under a walk", req.Entity, len(at.Values), len(entity.CursorFields))
	}

	args := []sql.NamedArg{sql.Named("size", entity.PageSize)}
	for i, v := range at.Values {
		bound, err := v.bindable()
		if err != nil {
			return source.FetchPage{}, fmt.Errorf("entity %s: %w", req.Entity, err)
		}
		args = append(args, sql.Named(fmt.Sprintf("cursor_%d", i+1), bound))
	}

	// The driver honours the context on the wire; checking it here too
	// means a walk that was cancelled between pages stops before asking
	// the other end for one more.
	if err := ctx.Err(); err != nil {
		return source.FetchPage{}, err
	}
	page, err := s.db.Query(ctx, entity.SQL, args)
	if err != nil {
		return source.FetchPage{}, fmt.Errorf("entity %s: %w", req.Entity, err)
	}

	records, next, err := s.records(entity, page)
	if err != nil {
		return source.FetchPage{}, fmt.Errorf("entity %s: %w", req.Entity, err)
	}
	if len(page.Rows) < entity.PageSize {
		next = ""
	}
	return source.FetchPage{Records: records, Cursor: next}, nil
}

// records turns a page of rows into records and reads the next cursor off
// the last row. A column name that appears twice is refused: it is what a
// join in the statement looks like, and one of the two values would be
// lost under the other's name.
func (s *sqlSource) records(e Entity, page *resultSet) ([]source.Record, string, error) {
	seen := map[string]bool{}
	for _, c := range page.Columns {
		if seen[c] {
			return nil, "", fmt.Errorf("column %s appears twice in the result; read one table per entity", c)
		}
		seen[c] = true
	}
	position := map[string]int{}
	for i, c := range page.Columns {
		position[c] = i
	}
	for _, f := range e.CursorFields {
		if _, ok := position[f]; !ok {
			return nil, "", fmt.Errorf("cursor field %s is not a column of the result", f)
		}
	}

	out := make([]source.Record, 0, len(page.Rows))
	var next keyset
	for i, row := range page.Rows {
		object := make(map[string]any, len(row))
		for j, c := range page.Columns {
			v, err := jsonValue(row[j], page.Types[j])
			if err != nil {
				return nil, "", fmt.Errorf("row %d, column %s: %w", i, c, err)
			}
			object[c] = v
		}
		payload, err := json.Marshal(object)
		if err != nil {
			return nil, "", fmt.Errorf("row %d: %w", i, err)
		}
		id, err := identity(payload, e.IDField, "")
		if err != nil {
			return nil, "", fmt.Errorf("row %d: %w", i, err)
		}
		out = append(out, source.Record{ExternalID: id, Payload: payload})

		if i == len(page.Rows)-1 {
			next = keyset{Values: make([]keyValue, 0, len(e.CursorFields))}
			for _, f := range e.CursorFields {
				kv, err := asKeyValue(row[position[f]])
				if err != nil {
					return nil, "", fmt.Errorf("cursor field %s: %w", f, err)
				}
				next.Values = append(next.Values, kv)
			}
		}
	}
	if len(out) == 0 {
		return out, "", nil
	}
	return out, next.encode(), nil
}

// jsonValue is how a driver value is written into the record. Exact
// decimals stay exact: the driver hands them over as text, and they become
// JSON numbers with every digit the system stored, never a float. Binary
// stays binary, as base64. Everything else is what the driver said.
func jsonValue(v any, dbType string) (any, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case []byte:
		switch strings.ToUpper(dbType) {
		case "DECIMAL", "NUMERIC", "MONEY", "SMALLMONEY":
			return json.Number(string(x)), nil
		case "UNIQUEIDENTIFIER":
			if len(x) != 16 {
				return nil, fmt.Errorf("uniqueidentifier of %d bytes", len(x))
			}
			return formatGUID(x), nil
		default:
			return base64.StdEncoding.EncodeToString(x), nil
		}
	case time.Time:
		return x, nil
	case int64, int32, int16, int8, int, float64, float32, bool, string:
		return x, nil
	}
	// A driver type this code has not met. Refusing is the honest answer:
	// fmt would render it as something, and something is not the value.
	return nil, fmt.Errorf("value of type %T (%s) has no JSON form here", v, dbType)
}

// formatGUID writes a SQL Server uniqueidentifier the way the server
// displays it: the first three groups are little-endian on the wire.
func formatGUID(b []byte) string {
	return fmt.Sprintf("%02x%02x%02x%02x-%02x%02x-%02x%02x-%02x%02x-%02x%02x%02x%02x%02x%02x",
		b[3], b[2], b[1], b[0], b[5], b[4], b[7], b[6], b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15])
}

// liveDB reads from a real database.
type liveDB struct {
	db      *sql.DB
	timeout time.Duration
}

func (l liveDB) Query(ctx context.Context, statement string, args []sql.NamedArg) (*resultSet, error) {
	if l.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, l.timeout)
		defer cancel()
	}
	named := make([]any, len(args))
	for i, a := range args {
		named[i] = a
	}
	rows, err := l.db.QueryContext(ctx, statement, named...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	set := &resultSet{Columns: columns, Types: make([]string, len(types))}
	for i, t := range types {
		set.Types[i] = t.DatabaseTypeName()
	}
	for rows.Next() {
		values := make([]any, len(columns))
		targets := make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, err
		}
		set.Rows = append(set.Rows, values)
	}
	return set, rows.Err()
}

func (l liveDB) Close() error { return l.db.Close() }

// entityNames lists the entities a configuration declares, sorted, for
// either kind of source.
func (c *Config) entityNames() []source.Entity {
	out := make([]source.Entity, 0, len(c.Entities))
	for name := range c.Entities {
		out = append(out, source.Entity(name))
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
