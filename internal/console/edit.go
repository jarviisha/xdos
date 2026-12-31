package console

import (
	"bytes"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"xdos/internal/source/decl"
)

// Edit is one change a form asks for, against the text of a configuration.
// Exactly one field is set.
//
// The text is what is edited, never the decoded configuration written back
// out: a form owns the keys it names and nothing else. A key whose value
// already means what the form sends is left as written; one that differs is
// rewritten in place; one the form adds goes after the last of its kind;
// one it drops is removed. Every comment, blank line and anchor outside
// those lines stays byte for byte, and the diff a save shows is the change
// and only the change. Inside a rewritten key the text is written afresh, in
// the style — flow or block — its neighbours use.
type Edit struct {
	Connection *ConnectionEdit `json:"connection,omitempty"`
	Derives    *[]string       `json:"derives,omitempty"`
	Entity     *EntityEdit     `json:"entity,omitempty"`
	Fields     *FieldsEdit     `json:"fields,omitempty"`
}

// ConnectionEdit is the half of the file that is the same for every entity:
// how the system is reached and authorised. An empty value removes the key.
type ConnectionEdit struct {
	Kind      string    `json:"kind"`
	BaseURL   string    `json:"baseUrl"`
	Auth      AuthEdit  `json:"auth"`
	Headers   []Setting `json:"headers"`
	Driver    string    `json:"driver"`
	DSN       string    `json:"dsn"`
	RateLimit string    `json:"rateLimit"`
	Timeout   string    `json:"timeout"`
}

// AuthEdit carries every field any auth kind needs; only the non-empty ones
// are written, and the validator says which ones the kind wants.
type AuthEdit struct {
	Kind         string `json:"kind"`
	Header       string `json:"header"`
	Value        string `json:"value"`
	Token        string `json:"token"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	TokenURL     string `json:"tokenUrl"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	TokenPath    string `json:"tokenPath"`
	Prefix       string `json:"prefix"`
}

// EntityEdit adds, replaces or removes one entity. Entity is the whole of
// it, in the shape the page already reads; Fields left nil keeps the
// entity's existing fields block as it is written, comments and all.
type EntityEdit struct {
	Name   string          `json:"name"`
	Remove bool            `json:"remove,omitempty"`
	Entity *DeclaredEntity `json:"entity,omitempty"`
	// Rename is the entity's new name: the key is rewritten on its line
	// and nothing under it moves. The rows already collected stay under
	// the old name, which is the caller's to say before asking.
	Rename string `json:"rename,omitempty"`
}

// FieldsEdit replaces the declared mapping of one entity and nothing else.
type FieldsEdit struct {
	Entity string     `json:"entity"`
	Fields []FieldRef `json:"fields"`
}

// ApplyEdit returns the configuration's text with the edit made. The result
// is read again before it is returned, so a caller never receives text that
// does not parse; whether it holds together is a separate question, asked
// the way it is of any text.
func ApplyEdit(body string, edit Edit) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(body), &doc); err != nil {
		return "", fmt.Errorf("read configuration: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", fmt.Errorf("the configuration is not a mapping of settings")
	}
	root := doc.Content[0]
	t := &text{lines: strings.Split(body, "\n")}

	var err error
	switch {
	case edit.Connection != nil:
		editConnection(t, root, *edit.Connection)
	case edit.Derives != nil:
		editDerives(t, root, *edit.Derives)
	case edit.Entity != nil:
		err = editEntity(t, root, *edit.Entity)
	case edit.Fields != nil:
		err = editFields(t, root, *edit.Fields)
	default:
		return "", fmt.Errorf("the edit names nothing to change")
	}
	if err != nil {
		return "", err
	}

	out := t.String()
	if _, err := decl.Parse([]byte(out)); err != nil {
		return "", fmt.Errorf("the edit produced text that does not read: %w", err)
	}
	return out, nil
}

// text is the configuration as lines, with the changes to make to it. They
// are gathered against the original line numbers and applied from the bottom
// up, so that no change moves the lines another one names.
type text struct {
	lines   []string
	splices []splice
}

type splice struct {
	// start and end are 1-based, inclusive; a removal replaces with nothing.
	// An insertion has insert set and lands after line start (0 for the top).
	start, end int
	insert     bool
	with       []string
	order      int
}

func (t *text) replace(start, end int, with []string) {
	t.splices = append(t.splices, splice{start: start, end: end, with: with, order: len(t.splices)})
}

func (t *text) remove(start, end int) { t.replace(start, end, nil) }

func (t *text) insertAfter(line int, with []string) {
	t.splices = append(t.splices, splice{start: line, end: line, insert: true, with: with, order: len(t.splices)})
}

func (t *text) String() string {
	// Bottom up. At one position an insertion goes before a replacement, so
	// that the replacement of a line does not move what was put after it;
	// and of two insertions at one position the later-asked goes first, so
	// they come out in the order they were asked for.
	sorted := append([]splice(nil), t.splices...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.start != b.start {
			return a.start > b.start
		}
		if a.insert != b.insert {
			return a.insert
		}
		return a.order > b.order
	})
	lines := append([]string(nil), t.lines...)
	for _, s := range sorted {
		if s.insert {
			at := s.start
			lines = append(lines[:at], append(append([]string(nil), s.with...), lines[at:]...)...)
			continue
		}
		lines = append(lines[:s.start-1], append(append([]string(nil), s.with...), lines[s.end:]...)...)
	}
	return strings.Join(lines, "\n")
}

// mappingGet finds one key of a mapping node; nil, nil when it is not there.
func mappingGet(m *yaml.Node, key string) (k, v *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

// lastLine is the last line a node occupies. A block scalar (`sql: |`) runs
// past the line it starts on for as many lines as it has; everything else
// ends where its last child does.
func lastLine(n *yaml.Node) int {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
			return n.Line + len(strings.Split(strings.TrimSuffix(n.Value, "\n"), "\n"))
		}
		return n.Line
	case yaml.MappingNode, yaml.SequenceNode:
		last := n.Line
		for _, c := range n.Content {
			if l := lastLine(c); l > last {
				last = l
			}
		}
		return last
	default:
		return n.Line
	}
}

// extent is the lines one key and its value take up.
func extent(k, v *yaml.Node) (int, int) {
	end := lastLine(v)
	if end < k.Line {
		end = k.Line
	}
	return k.Line, end
}

// render writes one key and its value as the file would, indented to the
// column the key sits at.
func render(key string, value *yaml.Node, column int) []string {
	m := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{str(key), value}}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		// A node built here is always encodable; a failure is a bug and the
		// text says so where somebody will read it.
		return []string{fmt.Sprintf("# could not write %s: %v", key, err)}
	}
	_ = enc.Close()
	out := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	pad := strings.Repeat(" ", column-1)
	for i := range out {
		if out[i] != "" {
			out[i] = pad + out[i]
		}
	}
	return out
}

// Node builders. Strings are tagged as strings so that a value that reads
// as something else — "1", "true", a date — is written quoted and stays a
// string; numbers and booleans are written bare.

func str(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v} }

func integer(v int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(v)}
}

func boolean(v bool) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v)}
}

func literal(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v, Style: yaml.LiteralStyle}
}

// flow writes a list on one line, the way the files write short ones.
func flow(values []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, v := range values {
		n.Content = append(n.Content, str(v))
	}
	return n
}

// oneOrList writes a single value bare and several as a list, which is how
// id_field and apply read.
func oneOrList(values []string) *yaml.Node {
	if len(values) == 1 {
		return str(values[0])
	}
	return flow(values)
}

var integerText = regexp.MustCompile(`^-?[0-9]+$`)

// startValue writes a cursor start as the number it looks like, or as a
// string: the type is what the statement is bound with.
func startValue(v string) *yaml.Node {
	if integerText.MatchString(v) {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: v}
	}
	return str(v)
}

// mapping builds a mapping in the order given, leaving out nil values.
type entry struct {
	key   string
	value *yaml.Node
}

func mapping(entries ...entry) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	for _, e := range entries {
		if e.value != nil {
			n.Content = append(n.Content, str(e.key), e.value)
		}
	}
	return n
}

func strOrNil(v string) *yaml.Node {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return str(v)
}

func intOrNil(v int) *yaml.Node {
	if v == 0 {
		return nil
	}
	return integer(v)
}

// connectionKeys is every top-level key a connection edit owns, in the
// order they are written when added.
var connectionKeys = []string{"kind", "base_url", "auth", "headers", "driver", "dsn", "rate_limit", "timeout"}

func editConnection(t *text, root *yaml.Node, c ConnectionEdit) {
	auth := mapping(
		entry{"kind", strOrNil(c.Auth.Kind)},
		entry{"header", strOrNil(c.Auth.Header)},
		entry{"value", strOrNil(c.Auth.Value)},
		entry{"token", strOrNil(c.Auth.Token)},
		entry{"username", strOrNil(c.Auth.Username)},
		entry{"password", strOrNil(c.Auth.Password)},
		entry{"token_url", strOrNil(c.Auth.TokenURL)},
		entry{"client_id", strOrNil(c.Auth.ClientID)},
		entry{"client_secret", strOrNil(c.Auth.ClientSecret)},
		entry{"token_path", strOrNil(c.Auth.TokenPath)},
		entry{"prefix", strOrNil(c.Auth.Prefix)},
	)
	if len(auth.Content) == 0 {
		auth = nil
	}
	var headers *yaml.Node
	for _, h := range c.Headers {
		if strings.TrimSpace(h.Name) == "" {
			continue
		}
		if headers == nil {
			headers = &yaml.Node{Kind: yaml.MappingNode}
		}
		headers.Content = append(headers.Content, str(h.Name), str(h.Value))
	}
	wanted := map[string]*yaml.Node{
		"kind":       strOrNil(c.Kind),
		"base_url":   strOrNil(c.BaseURL),
		"auth":       auth,
		"headers":    headers,
		"driver":     strOrNil(c.Driver),
		"dsn":        strOrNil(c.DSN),
		"rate_limit": strOrNil(c.RateLimit),
		"timeout":    strOrNil(c.Timeout),
	}
	replaceKeys(t, root, connectionKeys, wanted, afterConnection(root), 1)
}

// afterConnection is the line a new connection key goes after: the last of
// the ones there, or the name, or the top.
func afterConnection(root *yaml.Node) int {
	after := 0
	if k, _ := mappingGet(root, "name"); k != nil {
		after = k.Line
	}
	for _, key := range connectionKeys {
		if k, v := mappingGet(root, key); k != nil {
			if _, end := extent(k, v); end > after {
				after = end
			}
		}
	}
	return after
}

// replaceKeys sets, replaces or removes keys of one mapping in place; the
// ones not there yet are added together after the given line, in order, at
// the given column. A mapping written in flow style — `{ from: x, type: y }`
// on one line — has its new entries written the same way.
func replaceKeys(t *text, m *yaml.Node, keys []string, wanted map[string]*yaml.Node, after, column int) {
	flowing := flowStyle(m)
	var added []string
	for _, key := range keys {
		k, v := mappingGet(m, key)
		value := wanted[key]
		if value != nil && flowing && value.Kind == yaml.MappingNode {
			value.Style = yaml.FlowStyle
		}
		switch {
		case k != nil && value != nil && sameValue(key, v, value):
			// The file already says this, if in other words — "60s" for a
			// timeout the form spells "1m" — and a line rewritten to mean
			// the same thing is a line in the diff that changes nothing.
		case k != nil && value != nil:
			start, end := extent(k, v)
			value.Anchor = v.Anchor
			t.replace(start, end, render(key, value, k.Column))
		case k != nil:
			start, end := extent(k, v)
			t.remove(start, end)
		case value != nil:
			added = append(added, render(key, value, column)...)
		}
	}
	if len(added) > 0 {
		t.insertAfter(after, added)
	}
}

// flowStyle reports whether a mapping's entries are written in flow style,
// judged by the ones that are mappings themselves.
func flowStyle(m *yaml.Node) bool {
	if m == nil || m.Kind != yaml.MappingNode {
		return false
	}
	flow, block := 0, 0
	for i := 1; i < len(m.Content); i += 2 {
		if m.Content[i].Kind != yaml.MappingNode {
			continue
		}
		if m.Content[i].Style&yaml.FlowStyle != 0 {
			flow++
		} else {
			block++
		}
	}
	return flow > 0 && flow >= block
}

// sameValue reports whether two nodes mean the same thing: decoded, not
// spelled, so that a list on one line and a list on four are one list, and
// a span is a span however it is written.
func sameValue(key string, old, new *yaml.Node) bool {
	if old.Kind == yaml.ScalarNode && new.Kind == yaml.ScalarNode && (key == "timeout" || key == "chunk") {
		a, errA := decl.ParseDuration(old.Value)
		b, errB := decl.ParseDuration(new.Value)
		if errA == nil && errB == nil {
			return a == b
		}
	}
	var a, b any
	if old.Decode(&a) != nil || new.Decode(&b) != nil {
		return false
	}
	return reflect.DeepEqual(a, b)
}

// lastKeyLine is the line the last entry of a mapping ends on, or the
// mapping's own line when it has none.
func lastKeyLine(k, v *yaml.Node) int {
	if v == nil || v.Kind != yaml.MappingNode || len(v.Content) == 0 {
		return k.Line
	}
	return lastLine(v)
}

// childColumn is the column a mapping's entries sit at, or would.
func childColumn(k, v *yaml.Node) int {
	if v != nil && v.Kind == yaml.MappingNode && len(v.Content) > 0 {
		return v.Content[0].Column
	}
	return k.Column + 2
}

func editDerives(t *text, root *yaml.Node, derives []string) {
	var value *yaml.Node
	if len(derives) > 0 {
		value = flow(derives)
	}
	replaceKeys(t, root, []string{"derives"}, map[string]*yaml.Node{"derives": value}, afterConnection(root), 1)
}

// entityNode writes one entity as the page describes it. The fields block
// is the one given, or the node the entity already has, so that an edit of
// the walk does not rewrite a mapping it did not touch. The staging entity
// is written only where it is not the one the name already implies: the
// description says what an entity produces, the file says only what it
// overrides.
func entityNode(name string, e DeclaredEntity, keep *yaml.Node) *yaml.Node {
	stagingKey := e.Staging
	if base, _, _ := strings.Cut(name, "."); stagingKey == base {
		stagingKey = ""
	}
	var query *yaml.Node
	for _, q := range e.Query {
		if strings.TrimSpace(q.Name) == "" {
			continue
		}
		if query == nil {
			query = &yaml.Node{Kind: yaml.MappingNode}
		}
		query.Content = append(query.Content, str(q.Name), str(q.Value))
	}
	var idField *yaml.Node
	if len(e.IDField) > 0 {
		idField = oneOrList(e.IDField)
	}
	var pagination *yaml.Node
	if p := e.Pagination; p != nil && p.Kind != "" {
		var first *yaml.Node
		if p.FirstPage != nil {
			first = integer(*p.FirstPage)
		}
		pagination = mapping(
			entry{"kind", str(p.Kind)},
			entry{"next_path", strOrNil(p.NextPath)},
			entry{"param", strOrNil(p.Param)},
			entry{"page_param", strOrNil(p.PageParam)},
			entry{"offset_param", strOrNil(p.OffsetParam)},
			entry{"size_param", strOrNil(p.SizeParam)},
			entry{"first_page", first},
			entry{"size", intOrNil(p.Size)},
			entry{"total_path", strOrNil(p.TotalPath)},
			entry{"total_pages_path", strOrNil(p.TotalPagesPath)},
		)
	}
	var window, incremental, full *yaml.Node
	switch e.Walk {
	case "window":
		w := e.Window
		if w == nil {
			w = &WindowWalk{}
		}
		window = mapping(
			entry{"start_param", strOrNil(w.StartParam)},
			entry{"end_param", strOrNil(w.EndParam)},
			entry{"format", strOrNil(w.Format)},
			entry{"chunk", strOrNil(w.Chunk)},
			entry{"not_before", strOrNil(w.NotBefore)},
		)
	case "incremental":
		i := e.Incremental
		if i == nil {
			i = &ChangeWalk{}
		}
		incremental = mapping(entry{"param", strOrNil(i.Param)}, entry{"format", strOrNil(i.Format)})
	case "full":
		full = boolean(true)
	}
	var sqlText *yaml.Node
	if strings.TrimSpace(e.SQL) != "" {
		sqlText = literal(strings.TrimRight(e.SQL, "\n") + "\n")
	}
	var cursorFields, cursorStart *yaml.Node
	if len(e.CursorFields) > 0 {
		cursorFields = flow(e.CursorFields)
	}
	if len(e.CursorStart) > 0 {
		cursorStart = &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		for _, v := range e.CursorStart {
			cursorStart.Content = append(cursorStart.Content, startValue(v))
		}
	}
	fields := keep
	if e.Fields != nil {
		fields = fieldsNode(e.Fields)
	}
	return mapping(
		entry{"path", strOrNil(e.Path)},
		entry{"query", query},
		entry{"records_path", strOrNil(e.RecordsPath)},
		entry{"id_field", idField},
		entry{"pagination", pagination},
		entry{"window", window},
		entry{"incremental", incremental},
		entry{"full", full},
		entry{"sql", sqlText},
		entry{"cursor_fields", cursorFields},
		entry{"cursor_start", cursorStart},
		entry{"page_size", intOrNil(e.PageSize)},
		entry{"staging", strOrNil(stagingKey)},
		entry{"fields", fields},
	)
}

// entityKeys is every key an entity may carry, in the order they are written
// when added.
var entityKeys = []string{"path", "query", "records_path", "id_field", "pagination", "window", "incremental", "full", "sql", "cursor_fields", "cursor_start", "page_size", "staging", "fields"}

// fieldsNode writes a declared mapping; nil when there is nothing in it, so
// that an empty mapping removes the key rather than declaring nothing.
func fieldsNode(fields []FieldRef) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	for _, f := range fields {
		if strings.TrimSpace(f.Column) == "" {
			continue
		}
		var apply *yaml.Node
		if len(f.Apply) > 0 {
			apply = oneOrList(f.Apply)
		}
		n.Content = append(n.Content, str(f.Column), mapping(
			entry{"from", strOrNil(f.From)},
			entry{"type", strOrNil(f.Type)},
			entry{"apply", apply},
			entry{"default", strOrNil(f.Default)},
		))
	}
	if len(n.Content) == 0 {
		return nil
	}
	return n
}

// entitiesOf finds the entities mapping and the column its keys sit at.
func entitiesOf(root *yaml.Node) (k, v *yaml.Node, column int) {
	k, v = mappingGet(root, "entities")
	column = 3
	if k != nil {
		column = k.Column + 2
		if v != nil && v.Kind == yaml.MappingNode && len(v.Content) > 0 {
			column = v.Content[0].Column
		}
	}
	return k, v, column
}

func editEntity(t *text, root *yaml.Node, e EntityEdit) error {
	name := strings.TrimSpace(e.Name)
	if name == "" {
		return fmt.Errorf("the entity has no name")
	}
	ek, ev, column := entitiesOf(root)
	k, v := mappingGet(ev, name)

	if e.Remove {
		if k == nil {
			return fmt.Errorf("entity %s is not in the configuration", name)
		}
		start, end := extent(k, v)
		t.remove(start, end)
		return nil
	}
	rename := strings.TrimSpace(e.Rename)
	if rename != "" && rename != name {
		if k == nil {
			return fmt.Errorf("entity %s is not in the configuration", name)
		}
		if other, _ := mappingGet(ev, rename); other != nil {
			return fmt.Errorf("entity %s is already in the configuration", rename)
		}
		line := t.lines[k.Line-1]
		at := k.Column - 1
		if at > len(line) || !strings.HasPrefix(line[at:], name) {
			return fmt.Errorf("entity %s is not written where it was read", name)
		}
		if v != nil && v.Line == k.Line && v.Kind != yaml.ScalarNode {
			// Written on one line, `name: {…}` — the whole of it is
			// rewritten under the new name below.
			if e.Entity == nil {
				return fmt.Errorf("entity %s: cannot be renamed on its own line", name)
			}
		} else {
			t.replace(k.Line, k.Line, []string{line[:at] + rename + line[at+len(name):]})
			if e.Entity == nil {
				return nil
			}
		}
		name = rename
	}
	if e.Entity == nil {
		return fmt.Errorf("entity %s: nothing to write", name)
	}

	var keep *yaml.Node
	if v != nil {
		_, keep = mappingGet(v, "fields")
	}
	node := entityNode(name, *e.Entity, keep)
	if v != nil && v.Kind == yaml.MappingNode && len(v.Content) > 0 && v.Line != k.Line {
		// Key by key: what the form did not change is not rewritten, the
		// anchor stays where it was, and an entity that reads from another
		// through `<<` keeps that line — what the form writes overrides it.
		keys, wanted := entries(node)
		// Every key an entity may carry is in the list, present or not, so
		// that a walk changed from window to full removes the window block
		// and a kind's fields left behind are taken out rather than kept.
		keys = entityKeys
		if e.Entity.Fields == nil {
			delete(wanted, "fields")
			keys = without(keys, "fields")
		}
		replaceKeys(t, v, keys, wanted, lastKeyLine(k, v), childColumn(k, v))
		return nil
	}
	if v != nil {
		node.Anchor = v.Anchor
		start, end := extent(k, v)
		t.replace(start, end, render(name, node, k.Column))
		return nil
	}

	lines := append([]string{""}, render(name, node, column)...)
	switch {
	case ek == nil:
		t.insertAfter(len(t.lines), append([]string{"", "entities:"}, render(name, node, 3)...))
	case ev == nil || ev.Kind != yaml.MappingNode || len(ev.Content) == 0:
		// `entities:` with nothing under it, or `entities: {}` — the value
		// is replaced by the key alone and the entity goes under it.
		t.replace(ek.Line, lastLine(ev), []string{strings.Repeat(" ", ek.Column-1) + "entities:"})
		t.insertAfter(lastLine(ev), render(name, node, column))
	default:
		t.insertAfter(lastLine(ev), lines)
	}
	return nil
}

func editFields(t *text, root *yaml.Node, f FieldsEdit) error {
	_, ev, _ := entitiesOf(root)
	k, v := mappingGet(ev, strings.TrimSpace(f.Entity))
	if k == nil {
		return fmt.Errorf("entity %s is not in the configuration", f.Entity)
	}
	if v.Kind != yaml.MappingNode {
		return fmt.Errorf("entity %s is not written as a mapping", f.Entity)
	}
	node := fieldsNode(f.Fields)
	fk, fv := mappingGet(v, "fields")
	switch {
	case fk != nil && node != nil && fv.Kind == yaml.MappingNode && len(fv.Content) > 0:
		// Column by column, so that a mapping of forty-five columns with
		// one changed shows one change. The columns the form dropped are
		// in the list too, with nothing wanted for them, so they go.
		keys, wanted := entries(node)
		for i := 0; i+1 < len(fv.Content); i += 2 {
			if _, kept := wanted[fv.Content[i].Value]; !kept {
				keys = append(keys, fv.Content[i].Value)
			}
		}
		replaceKeys(t, fv, keys, wanted, lastKeyLine(fk, fv), childColumn(fk, fv))
	case fk != nil && node != nil:
		start, end := extent(fk, fv)
		t.replace(start, end, render("fields", node, fk.Column))
	case fk != nil:
		start, end := extent(fk, fv)
		t.remove(start, end)
	case node != nil:
		t.insertAfter(lastLine(v), render("fields", node, childColumn(k, v)))
	}
	return nil
}

// entries splits a built mapping into its keys, in order, and their values.
func entries(m *yaml.Node) (keys []string, values map[string]*yaml.Node) {
	values = map[string]*yaml.Node{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		keys = append(keys, m.Content[i].Value)
		values[m.Content[i].Value] = m.Content[i+1]
	}
	return keys, values
}

func without(keys []string, drop string) []string {
	out := keys[:0:0]
	for _, k := range keys {
		if k != drop {
			out = append(out, k)
		}
	}
	return out
}

// Lineage says how one entity is written: as the anchor other entities
// read from, or as one that reads from another through `<<: *name`.
type Lineage struct {
	Anchor   string
	Inherits string
}

// lineages reads, for every entity, whether it carries an anchor or reads
// from one. The decoded configuration cannot say: a merge is resolved as
// the file is read, and the page has to warn before an edit writes an
// entity out in full or changes what every alias of it says.
func lineages(body []byte) map[string]Lineage {
	out := map[string]Lineage{}
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil || len(doc.Content) == 0 {
		return out
	}
	_, entities := mappingGet(doc.Content[0], "entities")
	if entities == nil || entities.Kind != yaml.MappingNode {
		return out
	}
	for i := 0; i+1 < len(entities.Content); i += 2 {
		name, value := entities.Content[i].Value, entities.Content[i+1]
		l := Lineage{Anchor: value.Anchor}
		if _, merged := mappingGet(value, "<<"); merged != nil && merged.Kind == yaml.AliasNode {
			l.Inherits = merged.Value
		}
		if l.Anchor != "" || l.Inherits != "" {
			out[name] = l
		}
	}
	return out
}
