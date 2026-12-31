package decl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"xdos/internal/httpx"
	"xdos/internal/source"
)

// Source walks a system described by a Config. It holds no knowledge of any
// particular system: everything that differs arrived in the file.
type Source struct {
	cfg    *Config
	client *httpx.Client
	base   *url.URL

	// now is injectable because a window walk is arithmetic on today's date,
	// and a test that cannot say what today is would have to be rewritten
	// every year.
	now func() time.Time
}

// Open builds the source a configuration describes, of whichever kind. The
// kind was validated with the rest of the file, so an unknown one cannot
// reach here.
func Open(cfg *Config) (source.Source, error) {
	if cfg.Kind == "sql" {
		return newSQL(cfg)
	}
	return New(cfg)
}

// New builds a rest source from a configuration that has already been
// resolved against the environment and validated.
func New(cfg *Config) (*Source, error) {
	base, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("base_url: %w", err)
	}
	if strings.Contains(cfg.BaseURL, "${") {
		return nil, fmt.Errorf("base_url still holds an unresolved reference: %s", cfg.BaseURL)
	}

	auth, err := authorizer(cfg)
	if err != nil {
		return nil, err
	}

	client := &httpx.Client{
		HTTP:    &http.Client{Timeout: cfg.Timeout.Duration()},
		Auth:    auth,
		Retries: 3,
		Backoff: time.Second,
	}
	if client.HTTP.Timeout == 0 {
		client.HTTP.Timeout = httpx.DefaultTimeout
	}
	if cfg.RateLimit != "" {
		perSecond, err := ParseRate(cfg.RateLimit)
		if err != nil {
			return nil, err
		}
		client.Limiter = rate.NewLimiter(rate.Limit(perSecond), 1)
	}

	return &Source{cfg: cfg, client: client, base: base, now: time.Now}, nil
}

// authorizer turns the declared credential into the one function httpx needs.
func authorizer(cfg *Config) (func(*http.Request), error) {
	a := cfg.Auth
	switch a.Kind {
	case "":
		return nil, nil
	case "header":
		return func(r *http.Request) { r.Header.Set(a.Header, a.Value) }, nil
	case "bearer":
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+a.Token) }, nil
	case "basic":
		return func(r *http.Request) { r.SetBasicAuth(a.Username, a.Password) }, nil
	case "oauth2_client_credentials":
		// Declared in the schema because a real system needs it, and left
		// unbuilt because no system this build talks to does. Building it
		// would mean a token exchange, a clock, and a refresh path, all
		// exercised only by a test written against an imagined server.
		return nil, fmt.Errorf("auth kind %q is described but not implemented: no configured source uses it yet", a.Kind)
	}
	return nil, fmt.Errorf("auth kind %q is not supported", a.Kind)
}

// Name identifies the system in stored records.
func (s *Source) Name() string { return s.cfg.Name }

// Entities lists what the configuration says this system supplies.
func (s *Source) Entities() []source.Entity { return s.cfg.entityNames() }

// walk is where a source is in its pass over one entity. It travels as the
// opaque cursor the framework hands back, so it has to survive a round trip
// through storage and a restart.
type walk struct {
	// Window is the first day of the chunk being read. Zero for an entity
	// that has no window.
	Window string `json:"w,omitempty"`
	// Page is the page number for page pagination, the record offset for
	// offset pagination.
	Page int `json:"p,omitempty"`
	// Token is the cursor the system itself gave us.
	Token string `json:"t,omitempty"`
}

func (w walk) encode() string {
	out, err := json.Marshal(w)
	if err != nil {
		// Three fields of string and int. If this fails the process has
		// bigger problems than the cursor.
		panic(err)
	}
	return string(out)
}

func decodeWalk(cursor string) (walk, error) {
	var w walk
	if cursor == "" {
		return w, nil
	}
	if err := json.Unmarshal([]byte(cursor), &w); err != nil {
		return w, fmt.Errorf("stored cursor %q cannot be read: %w", cursor, err)
	}
	return w, nil
}

// Fetch returns one page of records and the cursor to continue from.
func (s *Source) Fetch(ctx context.Context, req source.FetchRequest) (source.FetchPage, error) {
	entity, ok := s.cfg.Entities[string(req.Entity)]
	if !ok {
		return source.FetchPage{}, fmt.Errorf("no entity %s in the configuration for %s", req.Entity, s.cfg.Name)
	}

	at, err := decodeWalk(req.Cursor)
	if err != nil {
		return source.FetchPage{}, err
	}
	if err := s.start(&at, entity); err != nil {
		return source.FetchPage{}, err
	}

	target, err := s.url(entity, at)
	if err != nil {
		return source.FetchPage{}, err
	}

	var body json.RawMessage
	if err := s.client.GetJSON(ctx, target, &body); err != nil {
		return source.FetchPage{}, err
	}

	records, err := recordsIn(body, entity, at.Window)
	if err != nil {
		return source.FetchPage{}, fmt.Errorf("GET %s: %w", target, err)
	}

	next, err := s.advance(entity, at, body, len(records))
	if err != nil {
		return source.FetchPage{}, fmt.Errorf("GET %s: %w", target, err)
	}
	return source.FetchPage{Records: records, Cursor: next}, nil
}

// start fills in where a walk begins when the framework handed us an empty
// cursor. Every run starts empty, so for a windowed entity this is what makes
// each run re-read the whole span — the source cannot say what changed, so the
// only honest answer is to look at all of it again.
func (s *Source) start(at *walk, e Entity) error {
	if at.Page == 0 && at.Token == "" {
		at.Page = firstPage(e.Pagination)
	}
	if e.Window == nil || at.Window != "" {
		return nil
	}
	begin, err := windowStart(e.Window)
	if err != nil {
		return err
	}
	at.Window = begin.Format(dayLayout)
	return nil
}

const dayLayout = "2006-01-02"

func windowStart(w *Window) (time.Time, error) {
	if w.NotBefore == "" {
		return time.Time{}, fmt.Errorf("window has no not_before, so a walk has no first day to ask for")
	}
	return time.Parse(dayLayout, w.NotBefore)
}

func firstPage(p Pagination) int {
	if p.Kind == "page" && p.FirstPage != nil {
		return *p.FirstPage
	}
	return 0
}

// url builds the request for where the walk currently is.
func (s *Source) url(e Entity, at walk) (string, error) {
	target := *s.base
	target.Path = strings.TrimSuffix(target.Path, "/") + e.Path

	q := target.Query()
	for key, value := range e.Query {
		q.Set(key, value)
	}

	switch e.Pagination.Kind {
	case "page":
		q.Set(e.Pagination.PageParam, strconv.Itoa(at.Page))
		q.Set(e.Pagination.SizeParam, strconv.Itoa(e.Pagination.Size))
	case "offset":
		q.Set(e.Pagination.OffsetParam, strconv.Itoa(at.Page))
		q.Set(e.Pagination.SizeParam, strconv.Itoa(e.Pagination.Size))
	case "cursor":
		if at.Token != "" {
			q.Set(e.Pagination.Param, at.Token)
		}
	}

	// The time filter a run is handed is not used: a walk of what changed
	// since last time is refused at validation, because the transform layer
	// keeps only what the last complete walk returned.
	if e.Window != nil {
		begin, err := time.Parse(dayLayout, at.Window)
		if err != nil {
			return "", fmt.Errorf("cursor holds %q, which is not a day", at.Window)
		}
		end := nextWindow(begin, e.Window.Chunk.Duration()).AddDate(0, 0, -1)
		from, err := FormatTime(e.Window.Format, begin)
		if err != nil {
			return "", err
		}
		to, err := FormatTime(e.Window.Format, end)
		if err != nil {
			return "", err
		}
		q.Set(e.Window.StartParam, from)
		q.Set(e.Window.EndParam, to)
	}

	target.RawQuery = q.Encode()
	return target.String(), nil
}

// nextWindow steps a window on. Months are stepped as calendar months rather
// than as a fixed number of days, because a source that stores documents in
// monthly tables has month boundaries, and 30-day steps would drift off them
// within a year.
func nextWindow(begin time.Time, chunk time.Duration) time.Time {
	if chunk%Month == 0 && chunk >= Month {
		return begin.AddDate(0, int(chunk/Month), 0)
	}
	return begin.Add(chunk)
}

// advance decides where the walk goes next, and returns an empty cursor when
// there is nowhere left to go.
func (s *Source) advance(e Entity, at walk, body json.RawMessage, got int) (string, error) {
	next := at
	more, err := morePages(e.Pagination, body, at, got)
	if err != nil {
		return "", err
	}

	if more {
		switch e.Pagination.Kind {
		case "page":
			next.Page = at.Page + 1
		case "offset":
			next.Page = at.Page + e.Pagination.Size
		case "cursor":
			token, err := stringAt(body, e.Pagination.NextPath)
			if err != nil {
				return "", err
			}
			next.Token = token
		}
		return next.encode(), nil
	}

	// Pages are exhausted. A windowed entity moves to the next chunk; anything
	// else is finished.
	if e.Window == nil {
		return "", nil
	}
	begin, err := time.Parse(dayLayout, at.Window)
	if err != nil {
		return "", err
	}
	following := nextWindow(begin, e.Window.Chunk.Duration())
	if following.After(s.now().UTC()) {
		return "", nil
	}
	next.Window = following.Format(dayLayout)
	next.Page = firstPage(e.Pagination)
	next.Token = ""
	return next.encode(), nil
}

// morePages reports whether another page of the current window exists.
func morePages(p Pagination, body json.RawMessage, at walk, got int) (bool, error) {
	switch p.Kind {
	case "none":
		return false, nil
	case "cursor":
		token, err := stringAt(body, p.NextPath)
		if err != nil {
			return false, err
		}
		return token != "", nil
	}

	// A short page always ends the walk, whatever the envelope claims. It is
	// the one signal every paged API gives and the only one that cannot
	// disagree with what was actually returned.
	if got < p.Size {
		return false, nil
	}

	switch {
	case p.TotalPagesPath != "":
		total, err := intAt(body, p.TotalPagesPath)
		if err != nil {
			return false, err
		}
		// Page numbering may start at 0 or 1; count pages read instead of
		// comparing a page number against a count.
		read := at.Page - firstPage(p) + 1
		return read < total, nil
	case p.TotalPath != "":
		total, err := intAt(body, p.TotalPath)
		if err != nil {
			return false, err
		}
		var read int
		if p.Kind == "offset" {
			read = at.Page + got
		} else {
			read = (at.Page - firstPage(p) + 1) * p.Size
		}
		return read < total, nil
	}
	return true, nil
}

// recordsIn pulls the records out of a response, keeping each one exactly as
// it arrived. The bytes are hashed downstream to tell a changed record from a
// repeated one, so re-encoding here would rewrite every row whenever this
// code's formatting changed. The window is the first day of the chunk the
// response answers for, for an identity that names it.
func recordsIn(body json.RawMessage, e Entity, window string) ([]source.Record, error) {
	array, err := rawAt(body, e.RecordsPath)
	if err != nil {
		return nil, err
	}
	var items []json.RawMessage
	if err := json.Unmarshal(array, &items); err != nil {
		where := e.RecordsPath
		if where == "" {
			where = "the response body"
		}
		return nil, fmt.Errorf("%s is not an array of records: %w", where, err)
	}

	out := make([]source.Record, 0, len(items))
	for i, item := range items {
		id, err := identity(item, e.IDField, window)
		if err != nil {
			return nil, fmt.Errorf("record %d: %w", i, err)
		}
		out = append(out, source.Record{ExternalID: id, Payload: item})
	}
	return out, nil
}

// keySeparator joins the parts of a composite identity. It is fixed, because
// the joined value is stored and compared across runs: a separator that
// could be configured could be changed, and every row would then be new.
const keySeparator = "|"

// WindowKey is the one part of an id_field that is not a field of the
// record: the first day of the window the record was asked for. A report
// is not a list of records — the same row comes back for every span it is
// asked about, differing only in its figures, and the span is nowhere in
// the payload — so a report row is identified by the row and the window
// together, or every month's figures would overwrite the last.
const WindowKey = "@window"

// identity reads a record's external id from the fields the entity names.
// Every part must be present: a key with a blank part is shared with every
// other record that is blank there, which is the overwrite the id exists to
// prevent. A part that contains the separator is refused for the same
// reason — "a|b" + "c" and "a" + "b|c" would otherwise be one record.
func identity(item json.RawMessage, key Key, window string) (string, error) {
	parts := make([]string, 0, len(key))
	for _, field := range key {
		if field == WindowKey {
			if window == "" {
				return "", fmt.Errorf("id_field names %s but the entity has no window", WindowKey)
			}
			parts = append(parts, window)
			continue
		}
		part, err := stringAt(item, field)
		if err != nil {
			return "", err
		}
		// Fixed-width columns arrive padded. The padding is how the system
		// stores the value, not part of the identity, and keeping it would
		// make the same key look like two if the system ever stopped padding.
		part = strings.TrimSpace(part)
		if part == "" {
			return "", fmt.Errorf("has no %s, and deduplication keys on %s", field, key)
		}
		if len(key) > 1 && strings.Contains(part, keySeparator) {
			return "", fmt.Errorf("%s contains %q, which joins the parts of %s", field, keySeparator, key)
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, keySeparator), nil
}

// rawAt walks a dotted path into a JSON object, keeping the bytes. An empty
// path means the body itself, which is what an API that answers with a bare
// array needs.
func rawAt(body json.RawMessage, path string) (json.RawMessage, error) {
	current := body
	if path == "" {
		return current, nil
	}
	for _, step := range strings.Split(path, ".") {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(current, &object); err != nil {
			return nil, fmt.Errorf("%q: %s is not an object", path, step)
		}
		next, ok := object[step]
		if !ok {
			return nil, fmt.Errorf("%q: the response carries no %s", path, step)
		}
		current = next
	}
	return current, nil
}

// stringAt reads a value as text, accepting the numbers that identifiers are
// so often written as. A missing path is empty rather than an error, because
// a cursor that has run out is expressed by its absence.
func stringAt(body json.RawMessage, path string) (string, error) {
	raw, err := rawAt(body, path)
	if err != nil {
		return "", nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text, nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		return number.String(), nil
	}
	return "", fmt.Errorf("%q is neither text nor a number", path)
}

func intAt(body json.RawMessage, path string) (int, error) {
	raw, err := rawAt(body, path)
	if err != nil {
		return 0, err
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, fmt.Errorf("%q is not a whole number", path)
	}
	return n, nil
}
