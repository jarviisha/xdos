package console

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"xdos/internal/source/decl"
)

// SourceInfo is what the console says about the system this deployment
// collects from. It is read from the configuration file, never from the
// source itself: the page has to render when the source is unreachable,
// which is exactly when somebody is looking at it.
type SourceInfo struct {
	Name string `json:"name"`
	// Described is false for a source implemented in Go, which has no file
	// to show and whose entities come from the registry instead.
	Described  bool        `json:"described"`
	ConfigPath string      `json:"configPath,omitempty"`
	Kind       string      `json:"kind,omitempty"`
	Connection *Connection `json:"connection,omitempty"`
	// Derives names the families of facts the ledger is declared fit to
	// stand in for, where the source keeps no book of its own.
	Derives  []string         `json:"derives"`
	Entities []DeclaredEntity `json:"entities"`
	Env      []EnvRef         `json:"env"`
	// Problem is why the file could not be read or does not hold together.
	// It is a string rather than an error because the page shows it: an
	// operator whose configuration is broken needs to read the reason here,
	// not in a log on the host.
	Problem string `json:"problem,omitempty"`
}

// Connection is how the system is reached, as the configuration says it. It
// is the half of the file that is the same for every entity, and the half an
// operator changes when a deployment moves or a credential is rotated.
type Connection struct {
	BaseURL   string    `json:"baseUrl,omitempty"`
	Auth      string    `json:"auth,omitempty"`
	AuthParts []Setting `json:"authParts,omitempty"`
	Headers   []Setting `json:"headers,omitempty"`
	RateLimit string    `json:"rateLimit,omitempty"`
	Timeout   string    `json:"timeout,omitempty"`
	Driver    string    `json:"driver,omitempty"`
	DSN       *Setting  `json:"dsn,omitempty"`
}

// Setting is one configured value with its name, as the configuration writes
// it — references and all. Nothing is withheld: the page that shows these also
// shows the body they were read from, and two renderings of one file that
// disagree teach an operator to trust neither.
type Setting struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
	// Literal marks a value of a field a secret can land in that names no
	// ${NAME} to supply one. Worth saying out loud: every save is kept, so a
	// backup of the database then carries the customer's credential.
	Literal bool `json:"literal,omitempty"`
}

// DeclaredEntity is one entity as the configuration describes it. Nothing
// here carries a credential: paths and parameter names only.
type DeclaredEntity struct {
	Name string `json:"name"`
	// Walk is how the source is asked for this entity — full, window or
	// incremental — and it is the setting most often wrong: a window read as
	// full re-reads the whole history every run.
	Walk string `json:"walk"`
	// Staging names the staging entity this one produces when it differs
	// from the entity's own name.
	Staging string `json:"staging,omitempty"`
	// Generated is true for an entity whose staging model is generated from
	// a fields block rather than written by hand.
	Generated bool `json:"generated"`

	// How the records are asked for and found. Path, Query and RecordsPath
	// belong to the rest kind; SQL, CursorFields, CursorStart and PageSize to
	// the sql kind. Both kinds have an identity and a way of walking.
	Path         string      `json:"path,omitempty"`
	Query        []Setting   `json:"query,omitempty"`
	RecordsPath  string      `json:"recordsPath,omitempty"`
	SQL          string      `json:"sql,omitempty"`
	CursorFields []string    `json:"cursorFields,omitempty"`
	CursorStart  []string    `json:"cursorStart,omitempty"`
	PageSize     int         `json:"pageSize,omitempty"`
	IDField      []string    `json:"idField,omitempty"`
	Pagination   *PageWalk   `json:"pagination,omitempty"`
	Window       *WindowWalk `json:"window,omitempty"`
	Incremental  *ChangeWalk `json:"incremental,omitempty"`
	Fields       []FieldRef  `json:"fields,omitempty"`

	// Anchor names this entity as the one others are written from, and
	// Inherits names the one this entity reads through `<<: *name`. Said
	// because a form that rewrites an entity writes it out in full, and one
	// that rewrites the anchor changes what every alias of it says.
	Anchor   string `json:"anchor,omitempty"`
	Inherits string `json:"inherits,omitempty"`
}

// PageWalk is how the next page is asked for.
type PageWalk struct {
	Kind           string `json:"kind"`
	NextPath       string `json:"nextPath,omitempty"`
	Param          string `json:"param,omitempty"`
	PageParam      string `json:"pageParam,omitempty"`
	OffsetParam    string `json:"offsetParam,omitempty"`
	SizeParam      string `json:"sizeParam,omitempty"`
	Size           int    `json:"size,omitempty"`
	FirstPage      *int   `json:"firstPage,omitempty"`
	TotalPath      string `json:"totalPath,omitempty"`
	TotalPagesPath string `json:"totalPagesPath,omitempty"`
}

// WindowWalk is a span of document dates, walked chunk by chunk every run.
type WindowWalk struct {
	StartParam string `json:"startParam,omitempty"`
	EndParam   string `json:"endParam,omitempty"`
	Format     string `json:"format,omitempty"`
	Chunk      string `json:"chunk,omitempty"`
	NotBefore  string `json:"notBefore,omitempty"`
}

// ChangeWalk is a system that can answer "what changed since".
type ChangeWalk struct {
	Param  string `json:"param,omitempty"`
	Format string `json:"format,omitempty"`
}

// FieldRef is one column of a generated staging model: where it is read from
// and what it becomes. Shown so that a mapping can be read against a record
// the source actually returned, which is the only way a path that names
// nothing is ever noticed.
type FieldRef struct {
	Column  string   `json:"column"`
	From    string   `json:"from,omitempty"`
	Type    string   `json:"type,omitempty"`
	Apply   []string `json:"apply,omitempty"`
	Default string   `json:"default,omitempty"`
}

// EnvRef is one environment variable the configuration names, and what
// supplies it. Only that much is reported: the value is a credential, and the
// console is a page in a browser.
type EnvRef struct {
	Name string `json:"name"`
	Set  bool   `json:"set"`
	// From is "stored" for a value this deployment holds, "env" for one the
	// environment file supplies, empty for a name nothing answers.
	From string `json:"from,omitempty"`
}

// Supplier says what supplies a named value — "stored", "env", or nothing.
// It is asked rather than read: a describe that returned values would put
// every credential of a deployment into an api response.
type Supplier func(name string) string

// Describe reads the configuration this deployment collects with. An empty
// path means the source is one of the hand-written implementations; the
// deployment's own name is all there is to say about it here.
//
// A configuration that fails to load or to validate still returns what could
// be read, with the reason in Problem. Refusing to answer would blank the one
// page that explains why collection stopped.
func Describe(path, sourceName string, supplies Supplier) SourceInfo {
	if path == "" {
		return SourceInfo{Name: sourceName, Derives: []string{}, Entities: []DeclaredEntity{}, Env: []EnvRef{}}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return SourceInfo{Name: sourceName, ConfigPath: path, Described: true,
			Derives: []string{}, Entities: []DeclaredEntity{}, Env: []EnvRef{}, Problem: err.Error()}
	}
	info := DescribeBody(body, sourceName, supplies)
	info.ConfigPath = path
	return info
}

// DescribeBody is Describe over a configuration held somewhere other than a
// file — the one saved from the console, or one being checked before it is
// saved.
func DescribeBody(body []byte, sourceName string, supplies Supplier) SourceInfo {
	info := SourceInfo{Name: sourceName, Described: true, Derives: []string{}, Entities: []DeclaredEntity{}, Env: []EnvRef{}}

	cfg, err := decl.Parse(body)
	if err != nil {
		info.Problem = err.Error()
		return info
	}
	info.Kind = cfg.Kind
	info.Derives = append(info.Derives, cfg.Derives...)
	if cfg.Name != "" {
		info.Name = cfg.Name
	}
	if err := cfg.Validate(); err != nil {
		info.Problem = err.Error()
	}
	info.Connection = describeConnection(cfg)

	names := make([]string, 0, len(cfg.Entities))
	for name := range cfg.Entities {
		names = append(names, name)
	}
	sort.Strings(names)
	lineage := lineages(body)
	for _, name := range names {
		described := describeEntity(name, cfg.Entities[name])
		described.Anchor, described.Inherits = lineage[name].Anchor, lineage[name].Inherits
		info.Entities = append(info.Entities, described)
	}

	for _, ref := range cfg.EnvRefs() {
		from := supplies(ref)
		info.Env = append(info.Env, EnvRef{Name: ref, Set: from != "", From: from})
	}
	return info
}

// EntityNames lists the entities a description declares, in the order the
// page shows them.
func (s SourceInfo) EntityNames() []string {
	names := make([]string, 0, len(s.Entities))
	for _, e := range s.Entities {
		names = append(names, e.Name)
	}
	return names
}

func describeConnection(cfg *decl.Config) *Connection {
	c := &Connection{
		BaseURL:   cfg.BaseURL,
		Auth:      cfg.Auth.Kind,
		RateLimit: cfg.RateLimit,
		Driver:    cfg.Driver,
	}
	if cfg.Timeout != 0 {
		c.Timeout = spell(cfg.Timeout)
	}
	if cfg.DSN != "" {
		dsn := credential("dsn", cfg.DSN)
		c.DSN = &dsn
	}

	// Named in the order the auth kinds read: what identifies the caller
	// first, then where the token comes from.
	for _, part := range []struct{ name, value string }{
		{"header", cfg.Auth.Header},
		{"prefix", cfg.Auth.Prefix},
		{"username", cfg.Auth.Username},
		{"token_url", cfg.Auth.TokenURL},
		{"client_id", cfg.Auth.ClientID},
		{"token_path", cfg.Auth.TokenPath},
	} {
		if part.value != "" {
			c.AuthParts = append(c.AuthParts, Setting{Name: part.name, Value: part.value})
		}
	}
	for _, part := range []struct{ name, value string }{
		{"value", cfg.Auth.Value},
		{"token", cfg.Auth.Token},
		{"password", cfg.Auth.Password},
		{"client_secret", cfg.Auth.ClientSecret},
	} {
		if part.value != "" {
			c.AuthParts = append(c.AuthParts, credential(part.name, part.value))
		}
	}

	for _, name := range sortedKeys(cfg.Headers) {
		// A header is where an api key is most often put, so every one of
		// them is treated as though it held one.
		c.Headers = append(c.Headers, credential(name, cfg.Headers[name]))
	}
	return c
}

func describeEntity(name string, e decl.Entity) DeclaredEntity {
	out := DeclaredEntity{
		Name:        name,
		Walk:        walk(e),
		Staging:     staging(name, e),
		Generated:   len(e.Fields) > 0,
		Path:        e.Path,
		RecordsPath: e.RecordsPath,
		SQL:         strings.TrimSpace(e.SQL),
		PageSize:    e.PageSize,
		IDField:     []string(e.IDField),
	}
	for _, key := range sortedKeys(e.Query) {
		// A query parameter pins what an endpoint returns — a document type,
		// a company code — and is read far more often than it hides a key, so
		// it is shown plainly and not flagged.
		out.Query = append(out.Query, Setting{Name: key, Value: e.Query[key]})
	}
	out.CursorFields = []string(e.CursorFields)
	for _, start := range e.CursorStart {
		out.CursorStart = append(out.CursorStart, fmt.Sprint(start))
	}
	if e.Pagination.Kind != "" {
		out.Pagination = &PageWalk{
			Kind:           e.Pagination.Kind,
			NextPath:       e.Pagination.NextPath,
			Param:          e.Pagination.Param,
			PageParam:      e.Pagination.PageParam,
			OffsetParam:    e.Pagination.OffsetParam,
			SizeParam:      e.Pagination.SizeParam,
			Size:           e.Pagination.Size,
			FirstPage:      e.Pagination.FirstPage,
			TotalPath:      e.Pagination.TotalPath,
			TotalPagesPath: e.Pagination.TotalPagesPath,
		}
	}
	if w := e.Window; w != nil {
		out.Window = &WindowWalk{
			StartParam: w.StartParam,
			EndParam:   w.EndParam,
			Format:     w.Format,
			NotBefore:  w.NotBefore,
		}
		if w.Chunk != 0 {
			out.Window.Chunk = spell(w.Chunk)
		}
	}
	if i := e.Incremental; i != nil {
		out.Incremental = &ChangeWalk{Param: i.Param, Format: i.Format}
	}
	for _, field := range e.Fields {
		out.Fields = append(out.Fields, FieldRef{
			Column:  field.Name,
			From:    field.From,
			Type:    field.Type,
			Apply:   []string(field.Apply),
			Default: field.Default,
		})
	}
	return out
}

// envRef is the ${NAME} form, the way a configuration is meant to name a
// value it does not itself hold.
var envRef = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)

// credential is one value of a field a secret can land in. It is shown like
// any other; naming no reference is what gets reported, not the text.
func credential(name, value string) Setting {
	return Setting{Name: name, Value: value, Literal: !envRef.MatchString(value)}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// spell writes a span the way the configuration writes one, so that what the
// page shows can be found in the file it came from.
func spell(d decl.Duration) string {
	span := d.Duration()
	switch {
	case span%decl.Month == 0:
		return fmt.Sprintf("%dmonth", span/decl.Month)
	case span%(24*time.Hour) == 0:
		return fmt.Sprintf("%dd", span/(24*time.Hour))
	case span%time.Hour == 0:
		return fmt.Sprintf("%dh", span/time.Hour)
	case span%time.Minute == 0:
		return fmt.Sprintf("%dm", span/time.Minute)
	case span%time.Second == 0:
		return fmt.Sprintf("%ds", span/time.Second)
	default:
		return span.String()
	}
}

func walk(e decl.Entity) string {
	switch {
	case e.Full:
		return "full"
	case e.Window != nil:
		return "window"
	case e.Incremental != nil:
		return "incremental"
	default:
		return ""
	}
}

func staging(name string, e decl.Entity) string {
	if produced := e.StagingEntity(name); produced != name {
		return produced
	}
	return ""
}
