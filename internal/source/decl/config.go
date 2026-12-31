// Package decl reads a system described by configuration rather than by Go
// code. It exists so that adding a deployment does not add a package: the
// systems that differ only in paths, parameter names and credentials are
// described in a file, and only the ones that differ in behaviour get code.
//
// Everything here is data with no behaviour attached. Turning a Config into
// something that fetches happens elsewhere, so that checking a configuration
// never needs a network, a credential, or a running system.
package decl

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Config is one external system, as a deployment describes it.
type Config struct {
	Name string `yaml:"name"`

	// Kind is how the system is reached: rest, over HTTP, or sql, straight
	// from its tables. The two share the entity vocabulary and the walk the
	// framework drives; everything below the entity differs.
	Kind    string            `yaml:"kind"`
	BaseURL string            `yaml:"base_url"`
	Auth    Auth              `yaml:"auth"`
	Headers map[string]string `yaml:"headers"`

	// Driver and DSN are the sql kind's whole connection: the database
	// driver's name and the string it dials with, credentials included, so
	// the DSN is the one value here that is always a reference.
	Driver string `yaml:"driver"`
	DSN    string `yaml:"dsn"`

	// RateLimit is written the way an API's documentation writes it — "10/s",
	// "60/m" — because that is the form the number is copied from.
	RateLimit string   `yaml:"rate_limit"`
	Timeout   Duration `yaml:"timeout"`

	// Derives names the families of facts this source's ledger is fit to
	// stand in for, where it keeps no book of its own: receivables,
	// payables, purchases, stock. Whether a ledger carries what a rule needs
	// is a fact about the system, never an inference from the ledger being
	// there, so it is stated here and nowhere else — and a family left out
	// is not built rather than built wrong.
	Derives []string `yaml:"derives"`

	Entities map[string]Entity `yaml:"entities"`
}

// Derivable is every family that can be derived from a ledger. Closed,
// because each one is a rule written against the ledger in the core models,
// and a name outside this list would silently derive nothing.
var Derivable = []string{"receivables", "payables", "purchases", "stock"}

// Auth carries every field any supported kind needs. One flat struct rather
// than a union per kind: a field that belongs to another kind is a mistake
// worth reporting by name, and a union would have swallowed it during parsing
// before anyone could say which kind it belonged to.
type Auth struct {
	Kind string `yaml:"kind"`

	Header string `yaml:"header"`
	Value  string `yaml:"value"`

	Token string `yaml:"token"`

	Username string `yaml:"username"`
	Password string `yaml:"password"`

	TokenURL     string `yaml:"token_url"`
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
	TokenPath    string `yaml:"token_path"`
	Prefix       string `yaml:"prefix"`
}

// Entity is one logical kind of record and where this system keeps it.
type Entity struct {
	Path string `yaml:"path"`

	// Query holds parameters that never vary. One endpoint commonly serves
	// several document types, told apart by a code the caller pins here.
	Query map[string]string `yaml:"query"`

	RecordsPath string `yaml:"records_path"`

	// IDField names what identifies a record. One field for a system that
	// has a stable id; several for one that does not — a ledger view that
	// unions monthly tables and repeats its identity column across them, and
	// returns one row per posting, is identified by document sequence, line
	// and posting slot together, and by nothing less.
	IDField Key `yaml:"id_field"`

	Pagination Pagination `yaml:"pagination"`

	// The sql kind's counterpart of path and pagination. SQL is the statement
	// one page is read with, as the system's own dialect: it selects at most
	// @size rows past the keyset the framework binds as @cursor_1..@cursor_n
	// — one parameter per cursor field, in order — and orders by those same
	// fields, or pages overlap. CursorStart is where the first page starts
	// from, one literal per cursor field, below every real value.
	SQL          string `yaml:"sql"`
	CursorFields Key    `yaml:"cursor_fields"`
	CursorStart  []any  `yaml:"cursor_start"`
	PageSize     int    `yaml:"page_size"`

	// Exactly one of these three. Incremental means the system can say what
	// changed; Window means it cannot and offers only a span of document
	// dates; Full means the endpoint takes no time filter at all, which is
	// what a catalogue of customers or products looks like.
	//
	// The first two read alike and mean opposite things, and the third looks
	// like an omission. Making all three explicit is what stops a walk from
	// quietly asking for the whole history every run because somebody left a
	// block out. Incremental is read so that it can be refused by name: the
	// transform layer keeps only what the last complete walk returned, and a
	// walk of the changes alone would empty staging of everything unchanged.
	Incremental *Incremental `yaml:"incremental"`
	Window      *Window      `yaml:"window"`
	Full        bool         `yaml:"full"`

	// Fields, when present, describe the staging model generated from this
	// entity's records; Staging names the staging entity it produces when
	// that differs from the entity's own name — a source whose "ledger"
	// records are already one journal line each produces gl_entry. Absent
	// fields mean the staging model is written by hand.
	Staging string `yaml:"staging"`
	Fields  Fields `yaml:"fields"`
}

// StagingEntity is the staging entity this entity's declared fields produce.
func (e Entity) StagingEntity(name string) string {
	if e.Staging != "" {
		return e.Staging
	}
	base, _, _ := strings.Cut(name, ".")
	return base
}

// Key is the field or fields a record's identity is read from. Written as a
// scalar or a list, so the one-field case stays as it always read.
type Key []string

// UnmarshalYAML accepts "id" and ["doc", "line", "slot"] alike.
func (k *Key) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		var one string
		if err := node.Decode(&one); err != nil {
			return err
		}
		*k = Key{one}
		return nil
	case yaml.SequenceNode:
		var many []string
		if err := node.Decode(&many); err != nil {
			return err
		}
		*k = Key(many)
		return nil
	}
	return fmt.Errorf("id_field is neither a field name nor a list of them")
}

// String spells the key the way an error message needs it.
func (k Key) String() string { return strings.Join(k, "+") }

// Pagination describes how to ask for the next page.
type Pagination struct {
	Kind string `yaml:"kind"`

	// cursor
	NextPath string `yaml:"next_path"`
	Param    string `yaml:"param"`

	// page and offset
	PageParam   string `yaml:"page_param"`
	OffsetParam string `yaml:"offset_param"`
	SizeParam   string `yaml:"size_param"`
	Size        int    `yaml:"size"`

	// FirstPage is a pointer because 0 and 1 are both real answers and the
	// difference is an off-by-one page nobody notices until a month is short
	// exactly one page of rows.
	FirstPage *int `yaml:"first_page"`

	// Either of these ends the walk. Both empty means the walk ends on the
	// first page that comes back shorter than Size, which every paged API
	// supports and none of them documents.
	TotalPath      string `yaml:"total_path"`
	TotalPagesPath string `yaml:"total_pages_path"`
}

// Incremental is for a system that can answer "what changed since". It is
// declared so that it can be refused with a reason; nothing walks it.
type Incremental struct {
	Param  string `yaml:"param"`
	Format string `yaml:"format"`
}

// Window is for a system that cannot, and offers only a document-date range.
// Every run re-reads the whole span, chunk by chunk.
type Window struct {
	StartParam string `yaml:"start_param"`
	EndParam   string `yaml:"end_param"`
	Format     string `yaml:"format"`

	// Chunk bounds one request and bounds what one failure costs. It is not a
	// tuning knob: a system that stores documents in monthly tables joins them
	// together for any span that crosses months.
	Chunk Duration `yaml:"chunk"`

	// NotBefore is the earliest date the system will accept. Asking for
	// anything earlier is an error there, so the walk starts here.
	NotBefore string `yaml:"not_before"`
}

// Duration accepts what a person would write. yaml decodes numbers and
// strings, not spans, and a timeout silently read as nanoseconds is a timeout
// that never fires.
type Duration time.Duration

// UnmarshalYAML reads "30s", "2m", and "1month" — the last because a calendar
// month is the natural chunk for systems that partition by month, and Go's
// own parser has no unit for it.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var text string
	if err := node.Decode(&text); err != nil {
		return fmt.Errorf("not a duration: %w", err)
	}
	parsed, err := ParseDuration(text)
	if err != nil {
		return err
	}
	*d = Duration(parsed)
	return nil
}

// Month is how long a chunk of "1month" lasts. Chunking walks calendar months
// through the date arithmetic, so this value only ever sizes the step, never
// computes a date.
const Month = 30 * 24 * time.Hour

// ParseDuration extends the standard units with days and months, which are
// the ones a collection window is actually written in.
func ParseDuration(text string) (time.Duration, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, fmt.Errorf("empty duration")
	}
	for _, unit := range []struct {
		suffix string
		span   time.Duration
	}{
		{"month", Month},
		{"months", Month},
		{"d", 24 * time.Hour},
		{"day", 24 * time.Hour},
		{"days", 24 * time.Hour},
	} {
		if n, ok := strings.CutSuffix(text, unit.suffix); ok {
			count, err := strconv.Atoi(strings.TrimSpace(n))
			if err != nil {
				return 0, fmt.Errorf("%q is not a duration", text)
			}
			return time.Duration(count) * unit.span, nil
		}
	}
	span, err := time.ParseDuration(text)
	if err != nil {
		return 0, fmt.Errorf("%q is not a duration", text)
	}
	return span, nil
}

// Duration returns the span as the standard library spells it.
func (d Duration) Duration() time.Duration { return time.Duration(d) }

// Load reads a configuration file. It does not touch the environment: a
// configuration can be checked on a machine that holds none of the secrets,
// which is the only way the check can run in CI.
func Load(path string) (*Config, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(body)
}

// Parse reads a configuration from bytes.
func Parse(body []byte) (*Config, error) {
	var cfg Config
	dec := yaml.NewDecoder(strings.NewReader(string(body)))
	// A key the schema does not know is a typo, and a typo in this file is a
	// parameter silently never sent. Refusing unknown keys turns that into a
	// message naming the line.
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("read configuration: %w", err)
	}
	return &cfg, nil
}

// envRef matches the ${NAME} form. Secrets never live in this file; they are
// named here and supplied by the environment.
var envRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// EnvRefs lists every environment variable the configuration names, in the
// order it names them, without duplicates. Checking a configuration reports
// these so that a deployment can be told what it must supply before it is
// told it is broken at three in the morning.
func (c *Config) EnvRefs() []string {
	var names []string
	seen := map[string]bool{}
	for _, text := range c.secretBearingValues() {
		for _, m := range envRef.FindAllStringSubmatch(text, -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				names = append(names, m[1])
			}
		}
	}
	return names
}

// Resolve substitutes ${NAME} from the environment, in place. A name the
// environment does not hold stops the run: the alternative is a request sent
// with an empty credential, which a system answers with 401 at best and with
// somebody else's data at worst.
func (c *Config) Resolve(getenv func(string) string) error {
	var missing []string
	replace := func(text string) string {
		return envRef.ReplaceAllStringFunc(text, func(ref string) string {
			name := envRef.FindStringSubmatch(ref)[1]
			value := getenv(name)
			if value == "" {
				missing = append(missing, name)
			}
			return value
		})
	}

	c.BaseURL = replace(c.BaseURL)
	c.DSN = replace(c.DSN)
	c.Auth.Value = replace(c.Auth.Value)
	c.Auth.Token = replace(c.Auth.Token)
	c.Auth.Username = replace(c.Auth.Username)
	c.Auth.Password = replace(c.Auth.Password)
	c.Auth.TokenURL = replace(c.Auth.TokenURL)
	c.Auth.ClientID = replace(c.Auth.ClientID)
	c.Auth.ClientSecret = replace(c.Auth.ClientSecret)
	for key, value := range c.Headers {
		c.Headers[key] = replace(value)
	}
	for name, entity := range c.Entities {
		for key, value := range entity.Query {
			entity.Query[key] = replace(value)
		}
		c.Entities[name] = entity
	}

	if len(missing) > 0 {
		return fmt.Errorf("environment does not hold %s", strings.Join(dedupe(missing), ", "))
	}
	return nil
}

// secretBearingValues is every field ${...} is honoured in. Keeping the list
// in one place means Resolve and EnvRefs cannot disagree about where a
// reference is allowed — a disagreement whose symptom is a literal "${TOKEN}"
// arriving at somebody's API.
func (c *Config) secretBearingValues() []string {
	values := []string{
		c.BaseURL, c.DSN,
		c.Auth.Value, c.Auth.Token,
		c.Auth.Username, c.Auth.Password,
		c.Auth.TokenURL, c.Auth.ClientID, c.Auth.ClientSecret,
	}
	for _, v := range c.Headers {
		values = append(values, v)
	}
	for _, e := range c.Entities {
		for _, v := range e.Query {
			values = append(values, v)
		}
	}
	return values
}

func dedupe(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
