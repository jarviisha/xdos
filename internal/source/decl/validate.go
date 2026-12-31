package decl

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"xdos/internal/source"
)

// Date formats a system may write its filter parameters in. The list grows by
// evidence: every entry here is one a real system was observed to require, and
// an unlisted format is refused rather than guessed at, because a date the
// other end parses differently is not an error there — it is a different date.
var dateFormats = map[string]string{
	"rfc3339":    time.RFC3339,
	"date":       "2006-01-02",
	"dd-MM-yyyy": "02-01-2006",
	"unix":       "", // rendered as seconds, not by a layout
}

// FormatTime renders t the way a named format requires.
func FormatTime(format string, t time.Time) (string, error) {
	if format == "unix" {
		return strconv.FormatInt(t.Unix(), 10), nil
	}
	layout, ok := dateFormats[format]
	if !ok {
		return "", fmt.Errorf("unknown date format %q", format)
	}
	return t.Format(layout), nil
}

// Validate reports everything wrong with a configuration at once. A file this
// size is edited by hand, and one problem per run means one deploy per typo.
//
// It is deliberately checkable without the environment: nothing here reads a
// secret, opens a socket, or needs the system to be reachable.
func (c *Config) Validate() error {
	var p problems

	if strings.TrimSpace(c.Name) == "" {
		p.add("name is empty, and it is stored on every row this source writes")
	}
	switch c.Kind {
	case "rest":
		c.validateREST(&p)
	case "sql":
		c.validateSQL(&p)
	case "":
		p.add("kind is empty, expected rest or sql")
		c.validateREST(&p)
	default:
		// The rest checks still run, so a typo in kind does not hide every
		// other problem in the file behind itself.
		p.add("kind %q is not supported, expected rest or sql", c.Kind)
		c.validateREST(&p)
	}

	if c.Timeout < 0 {
		p.add("timeout is negative")
	}
	if len(c.Entities) == 0 {
		p.add("entities is empty, the source supplies nothing")
	}
	for _, family := range c.Derives {
		if !slices.Contains(Derivable, family) {
			p.add("derives %q is not one of %s", family, strings.Join(Derivable, ", "))
		}
	}
	for _, name := range sortedKeys(c.Entities) {
		if _, err := source.ParseEntity(name); err != nil {
			p.add("entities: %v", err)
		}
		switch c.Kind {
		case "sql":
			c.Entities[name].validateSQL(&p, name)
		default:
			c.Entities[name].validate(&p, name)
		}
	}

	return p.err()
}

// validateREST checks what only an HTTP system has: an address, a way to
// authorise, a rate to keep under.
func (c *Config) validateREST(p *problems) {
	// The shape of base_url is checked only once it holds a value. Before the
	// environment is applied it may still be a ${NAME}, because checking a
	// configuration has to work on a machine that holds none of the secrets —
	// otherwise the check cannot run in CI, and a check that cannot run is not
	// a check. A run resolves first and validates after, so the resolved value
	// reaches these cases too.
	switch parsed, err := url.Parse(c.BaseURL); {
	case strings.TrimSpace(c.BaseURL) == "":
		p.add("base_url is empty")
	case envRef.MatchString(c.BaseURL):
	case err != nil:
		p.add("base_url is not a url: %v", err)
	case parsed.Scheme != "http" && parsed.Scheme != "https":
		p.add("base_url has scheme %q, expected http or https", parsed.Scheme)
	case parsed.Host == "":
		p.add("base_url names no host")
	}

	if c.RateLimit != "" {
		if _, err := ParseRate(c.RateLimit); err != nil {
			p.add("rate_limit: %v", err)
		}
	}
	if c.Driver != "" || c.DSN != "" {
		p.add("driver and dsn belong to kind sql; a rest system is reached through base_url")
	}

	c.Auth.validate(p)
}

// sqlDrivers is every database the sql kind can dial, by the name the driver
// registers. One entry per driver linked into the binary: a name listed here
// without its driver would fail at the first connection, not here.
var sqlDrivers = map[string]bool{"sqlserver": true}

// validateSQL checks what only a direct read has: a driver and a DSN. The
// HTTP fields must be absent — a system is reached one way, and a file that
// describes both has not decided which.
func (c *Config) validateSQL(p *problems) {
	switch {
	case c.Driver == "":
		p.add("driver is empty, expected %s", sqlDriverList())
	case !sqlDrivers[c.Driver]:
		p.add("driver %q is not linked into this binary, expected %s", c.Driver, sqlDriverList())
	}
	if strings.TrimSpace(c.DSN) == "" {
		p.add("dsn is empty; it carries the address and the credentials, as a ${NAME} reference")
	}
	if c.BaseURL != "" || c.RateLimit != "" || len(c.Headers) > 0 || c.Auth != (Auth{}) {
		p.add("base_url, auth, headers and rate_limit belong to kind rest; a sql system is reached through its dsn")
	}
}

func sqlDriverList() string {
	names := make([]string, 0, len(sqlDrivers))
	for n := range sqlDrivers {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// sqlParam matches the parameters a statement binds by name.
var sqlParam = regexp.MustCompile(`@[A-Za-z_][A-Za-z0-9_]*`)

// validateSQL checks an entity read straight from a table. The statement is
// the system's own dialect and is not parsed here; what is checked is the
// agreement between it and the fields around it, because a parameter the
// statement does not bind is a page that never advances, and a cursor field
// the statement does not order by is a page that overlaps the last.
func (e Entity) validateSQL(p *problems, name string) {
	at := func(format string, args ...any) {
		p.add("entity %s: "+format, append([]any{name}, args...)...)
	}

	if e.Path != "" || e.RecordsPath != "" || len(e.Query) > 0 || e.Pagination != (Pagination{}) {
		at("path, query, records_path and pagination belong to kind rest; a table is read with sql")
	}
	if e.Incremental != nil || e.Window != nil {
		at("incremental and window are not supported for kind sql; every run reads the whole table, stated as full: true")
	}
	if !e.Full {
		at("needs full: true; a walk that reads the whole table has to be asked for, not arrived at by leaving it out")
	}

	switch {
	case len(e.IDField) == 0:
		at("id_field is empty; without it every record would share one identity and overwrite the last")
	default:
		for _, part := range e.IDField {
			if strings.TrimSpace(part) == "" || strings.HasPrefix(part, "@") {
				at("id_field %s: every part is a column of the row", e.IDField)
				break
			}
		}
	}

	bound := map[string]bool{}
	for _, m := range sqlParam.FindAllString(e.SQL, -1) {
		bound[m] = true
	}
	switch {
	case strings.TrimSpace(e.SQL) == "":
		at("sql is empty")
	case !bound["@size"]:
		at("sql does not bind @size, so a page has no bound and the first one is the whole table")
	}
	switch {
	case len(e.CursorFields) == 0:
		at("cursor_fields is empty; a keyset page continues from the last row's values of these")
	case len(e.CursorStart) != len(e.CursorFields):
		at("cursor_start has %d values for %d cursor_fields; one starting value per field, below every real one", len(e.CursorStart), len(e.CursorFields))
	default:
		for i := range e.CursorFields {
			param := fmt.Sprintf("@cursor_%d", i+1)
			if !bound[param] {
				at("sql does not bind %s for cursor field %s", param, e.CursorFields[i])
			}
		}
		for i, v := range e.CursorStart {
			switch v.(type) {
			case int, int64, float64, string:
			default:
				at("cursor_start[%d] is %T; a starting value is a number or a string", i, v)
			}
		}
	}
	for param := range bound {
		if param != "@size" && !strings.HasPrefix(param, "@cursor_") {
			at("sql binds %s, which nothing supplies; the only parameters are @size and @cursor_1..@cursor_%d", param, len(e.CursorFields))
		}
	}
	if e.PageSize <= 0 {
		at("page_size must be positive")
	}

	switch {
	case e.Staging != "" && len(e.Fields) == 0:
		at("names a staging entity but declares no fields; nothing would be generated")
	case e.Staging != "" && !columnName.MatchString(e.Staging):
		at("staging %q is not an entity name (lowercase letters, digits, underscore)", e.Staging)
	}
	if len(e.Fields) > 0 {
		e.Fields.validate(at)
	}
}

// RecordedResponse is where a saved response for one entity lives: beside the
// configuration it belongs to, because the two are edited together and a
// fixture that drifts from its configuration checks nothing.
func RecordedResponse(configPath, entity string) string {
	return filepath.Join(filepath.Dir(configPath), "testdata", entity+".json")
}

// recordedWindow stands in for the window a saved response was asked for,
// which the file does not record: a windowed entity's first day, so an
// identity that names the window resolves to something rather than fail a
// check that is about the fields.
func recordedWindow(e Entity) string {
	if e.Window == nil {
		return ""
	}
	if e.Window.NotBefore != "" {
		return e.Window.NotBefore
	}
	return "recorded"
}

// CheckRecorded reads the configured paths out of saved responses and reports
// what it could not find. It is separate from Validate because it touches the
// filesystem, and because an entity with no recorded response is not wrong —
// it is unverified, which is a different thing and has to read differently.
//
// This is the check that catches the mistake Validate cannot: a records_path
// or an id_field that is spelled correctly and names nothing.
func (c *Config) CheckRecorded(configPath string) (checked []string, err error) {
	var p problems
	for _, name := range sortedKeys(c.Entities) {
		path := RecordedResponse(configPath, name)
		body, readErr := os.ReadFile(path)
		if os.IsNotExist(readErr) {
			continue
		}
		if readErr != nil {
			p.add("%s: %v", path, readErr)
			continue
		}
		records, recErr := recordsIn(body, c.Entities[name], recordedWindow(c.Entities[name]))
		switch {
		case recErr != nil:
			p.add("%s: %v", path, recErr)
		case len(records) == 0:
			p.add("%s: holds no records, so it verifies nothing", path)
		default:
			checked = append(checked, fmt.Sprintf("%s (%d records)", name, len(records)))
		}
	}
	return checked, p.err()
}

// RecordedRecords returns the records in an entity's saved response, and
// whether one exists at all. Absent is not an error here: the caller decides
// whether an unverified entity is acceptable for what it is about to do.
func (c *Config) RecordedRecords(configPath, entity string) (records []json.RawMessage, found bool, err error) {
	path := RecordedResponse(configPath, entity)
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	parsed, err := recordsIn(body, c.Entities[entity], recordedWindow(c.Entities[entity]))
	if err != nil {
		return nil, true, fmt.Errorf("%s: %w", path, err)
	}
	for _, r := range parsed {
		records = append(records, r.Payload)
	}
	return records, true, nil
}

// PayloadHas reports whether a dotted path names a key in the record, null
// or not. A key that is present and null is a value the system chose not
// to fill; a key that is absent is a path that names nothing.
func PayloadHas(record json.RawMessage, path string) bool {
	current := record
	steps := strings.Split(path, ".")
	for i, step := range steps {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(current, &object); err != nil {
			return false
		}
		next, ok := object[step]
		if !ok {
			return false
		}
		if i == len(steps)-1 {
			return true
		}
		current = next
	}
	return false
}

func (a Auth) validate(p *problems) {
	// An empty block means the system needs no credential. Saying so by
	// leaving every field blank is fine; saying so while filling one in is
	// not, because the filled field looks like it is doing something.
	if a.Kind == "" {
		if a != (Auth{}) {
			p.add("auth has no kind but carries fields; the credential would never be sent")
		}
		return
	}

	require := func(field, value string) {
		if strings.TrimSpace(value) == "" {
			p.add("auth kind %q needs %s", a.Kind, field)
		}
	}
	// Fields belonging to another kind are reported rather than ignored: an
	// ignored token is a credential the author believes is in use.
	reject := func(field, value string) {
		if strings.TrimSpace(value) != "" {
			p.add("auth kind %q does not use %s", a.Kind, field)
		}
	}

	switch a.Kind {
	case "header":
		require("header", a.Header)
		require("value", a.Value)
		reject("token", a.Token)
		reject("client_id", a.ClientID)
		reject("token_url", a.TokenURL)
	case "bearer":
		require("token", a.Token)
		reject("value", a.Value)
		reject("client_id", a.ClientID)
		reject("token_url", a.TokenURL)
	case "basic":
		require("username", a.Username)
		require("password", a.Password)
		reject("token", a.Token)
		reject("token_url", a.TokenURL)
	case "oauth2_client_credentials":
		require("token_url", a.TokenURL)
		require("client_id", a.ClientID)
		require("client_secret", a.ClientSecret)
		require("token_path", a.TokenPath)
		reject("value", a.Value)
		reject("token", a.Token)
	default:
		p.add("auth kind %q is not supported, expected header, bearer, basic or oauth2_client_credentials", a.Kind)
	}
}

func (e Entity) validate(p *problems, name string) {
	at := func(format string, args ...any) {
		p.add("entity %s: "+format, append([]any{name}, args...)...)
	}

	switch {
	case strings.TrimSpace(e.Path) == "":
		at("path is empty")
	case !strings.HasPrefix(e.Path, "/"):
		at("path %q does not start with /", e.Path)
	}
	if e.SQL != "" || len(e.CursorFields) > 0 || len(e.CursorStart) > 0 || e.PageSize != 0 {
		at("sql, cursor_fields, cursor_start and page_size belong to kind sql; an endpoint is read with path and pagination")
	}
	switch {
	case len(e.IDField) == 0:
		at("id_field is empty; without it every record would share one identity and overwrite the last")
	default:
		for _, part := range e.IDField {
			switch {
			case strings.TrimSpace(part) == "":
				at("id_field %s has an empty part; a key that is partly blank is partly shared", e.IDField)
			case part == WindowKey && e.Window == nil:
				at("id_field names %s but the entity has no window to name", WindowKey)
			case strings.HasPrefix(part, "@") && part != WindowKey:
				at("id_field part %q: the only name that is not a field of the record is %s", part, WindowKey)
			default:
				continue
			}
			break
		}
	}

	e.Pagination.validate(at)

	switch {
	case e.Staging != "" && len(e.Fields) == 0:
		at("names a staging entity but declares no fields; nothing would be generated")
	case e.Staging != "" && !columnName.MatchString(e.Staging):
		at("staging %q is not an entity name (lowercase letters, digits, underscore)", e.Staging)
	}
	if len(e.Fields) > 0 {
		e.Fields.validate(at)
	}

	declared := 0
	for _, on := range []bool{e.Incremental != nil, e.Window != nil, e.Full} {
		if on {
			declared++
		}
	}
	switch {
	case declared > 1:
		at("declares more than one of incremental, window and full; they ask for different things and nothing decides which wins")
	case declared == 0:
		at("declares none of incremental, window or full; a walk with no time filter has to be asked for, not arrived at by leaving a block out")
	case e.Full:
		// A catalogue endpoint: no time filter exists, every run reads all of
		// it. Nothing further to check, and saying so explicitly is the point.
	case e.Incremental != nil:
		// The transform layer keeps, for each entity, only what the last
		// complete walk returned: that is how a record deleted at the source
		// is seen to be gone. A walk of what changed since last time returns
		// the changes alone, and staging would shrink to them. Until the
		// transform layer has a mode for a source that can say what changed,
		// declaring one is refused rather than collected wrongly.
		at("declares incremental, which is not supported: every walk must return the whole entity, so declare window or full: true")
	case e.Window != nil:
		w := e.Window
		if strings.TrimSpace(w.StartParam) == "" {
			at("window needs start_param")
		}
		if strings.TrimSpace(w.EndParam) == "" {
			at("window needs end_param")
		}
		if _, ok := dateFormats[w.Format]; !ok {
			at("window format %q is not one of %s", w.Format, formatList())
		}
		if w.Chunk <= 0 {
			at("window needs a positive chunk; without one a single request asks for the whole span")
		}
		if w.NotBefore != "" {
			if _, err := time.Parse("2006-01-02", w.NotBefore); err != nil {
				at("window not_before %q is not a date in the form 2006-01-02", w.NotBefore)
			}
		}
	}
}

func (pg Pagination) validate(at func(string, ...any)) {
	needSize := func() {
		if strings.TrimSpace(pg.SizeParam) == "" {
			at("pagination needs size_param; without it the page size written here is a comment, not a request")
		}
		if pg.Size <= 0 {
			at("pagination needs a positive size")
		}
	}
	unusedCursorFields := func() {
		if pg.NextPath != "" {
			at("pagination kind %q does not use next_path", pg.Kind)
		}
		if pg.Param != "" {
			at("pagination kind %q does not use param", pg.Kind)
		}
	}

	switch pg.Kind {
	case "cursor":
		if strings.TrimSpace(pg.NextPath) == "" {
			at("pagination kind cursor needs next_path")
		}
		if strings.TrimSpace(pg.Param) == "" {
			at("pagination kind cursor needs param")
		}
	case "page":
		if strings.TrimSpace(pg.PageParam) == "" {
			at("pagination kind page needs page_param")
		}
		needSize()
		unusedCursorFields()
		switch {
		case pg.FirstPage == nil:
			at("pagination kind page needs first_page; 0 and 1 are both real and the difference is one lost page")
		case *pg.FirstPage != 0 && *pg.FirstPage != 1:
			at("pagination first_page is %d, expected 0 or 1", *pg.FirstPage)
		}
	case "offset":
		if strings.TrimSpace(pg.OffsetParam) == "" {
			at("pagination kind offset needs offset_param")
		}
		needSize()
		unusedCursorFields()
	case "none":
		if pg.SizeParam != "" || pg.PageParam != "" || pg.OffsetParam != "" || pg.NextPath != "" {
			at("pagination kind none carries paging fields; one of them is a mistake")
		}
	case "":
		at("pagination has no kind, expected cursor, page, offset or none")
	default:
		at("pagination kind %q is not supported, expected cursor, page, offset or none", pg.Kind)
	}

	if pg.TotalPath != "" && pg.TotalPagesPath != "" {
		at("pagination sets both total_path and total_pages_path; keep the one the response actually carries")
	}
}

// ParseRate reads the form an API's documentation uses — "10/s", "600/m".
func ParseRate(text string) (perSecond float64, err error) {
	count, unit, ok := strings.Cut(strings.TrimSpace(text), "/")
	if !ok {
		return 0, fmt.Errorf("%q is not a rate, expected a form like 10/s", text)
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(count), 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%q does not begin with a positive number", text)
	}
	switch strings.TrimSpace(unit) {
	case "s":
		return n, nil
	case "m":
		return n / 60, nil
	case "h":
		return n / 3600, nil
	}
	return 0, fmt.Errorf("%q has unit %q, expected s, m or h", text, unit)
}

func formatList() string {
	return strings.Join(sortedKeys(dateFormats), ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// problems collects everything wrong before failing, so a file is fixed in one
// pass rather than one problem per attempt.
type problems struct{ list []string }

func (p *problems) add(format string, args ...any) {
	p.list = append(p.list, fmt.Sprintf(format, args...))
}

func (p *problems) err() error {
	if len(p.list) == 0 {
		return nil
	}
	return fmt.Errorf("%d problems:\n  %s", len(p.list), strings.Join(p.list, "\n  "))
}
