// Package rls checks the settings that decide whether data scoping actually
// holds. Every failure it looks for is silent in production: the system keeps
// serving, the build stays green, and the numbers are either wrong or visible
// to someone who should not see them.
package rls

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"xdos/internal/config"
)

// Status is the outcome of one check.
type Status string

const (
	Pass Status = "PASS"
	Fail Status = "FAIL"
	Skip Status = "SKIP"
)

// Check is one verified property.
type Check struct {
	Group  string
	Status Status
	Name   string
	Detail string
}

// Report is the outcome of a whole run.
type Report struct {
	Checks []Check
}

// OK reports whether anything failed. A skipped check is not a pass: it means
// the property was not verified, and the report says so out loud.
func (r *Report) OK() bool {
	for _, c := range r.Checks {
		if c.Status == Fail {
			return false
		}
	}
	return true
}

// Write prints the report grouped in the order the checks were added.
func (r *Report) Write(w io.Writer) {
	var group string
	var passed, failed, skipped int
	for _, c := range r.Checks {
		if c.Group != group {
			group = c.Group
			fmt.Fprintf(w, "\n  [%s]\n", group)
		}
		mark := map[Status]string{Pass: "✓", Fail: "✗", Skip: "-"}[c.Status]
		line := fmt.Sprintf("  %s %s", mark, c.Name)
		if c.Detail != "" {
			line += ": " + c.Detail
		}
		fmt.Fprintln(w, line)
		switch c.Status {
		case Pass:
			passed++
		case Fail:
			failed++
		case Skip:
			skipped++
		}
	}
	fmt.Fprintf(w, "\n  %d passed, %d failed, %d not verified\n", passed, failed, skipped)
}

func (r *Report) add(group string, status Status, name, detail string) {
	r.Checks = append(r.Checks, Check{Group: group, Status: status, Name: name, Detail: detail})
}

// TenantEnvPath is where a deployment's settings live: one file at the root
// of what it was installed from. A deployment that still keeps its settings
// under tenants/<name>/ is read there instead, which is where every one of
// them was until they became a single file.
func TenantEnvPath(root, tenant string) string {
	beside := filepath.Join(root, "tenants", tenant, ".env")
	if _, err := os.Stat(beside); err == nil {
		return beside
	}
	single := filepath.Join(root, ".env")
	if _, err := os.Stat(single); err == nil {
		return single
	}
	return beside
}

// The groups a run can be narrowed to. Each is one enforcement surface: the
// deployment's settings, the database's own row policies, and the semantic
// layer's model.
const (
	GroupEnv  = "env"
	GroupDB   = "db"
	GroupCube = "cube"
)

// AllGroups is the order the groups run in, and the set a run covers when
// none is named.
var AllGroups = []string{GroupEnv, GroupDB, GroupCube}

// Verify runs every check that can run against what exists in this repo.
// Naming groups narrows the run to those; naming none runs them all. A
// narrowed run still needs the deployment to exist, because a check that
// silently ran against nothing would read as a pass.
func Verify(root, tenant string, groups ...string) (*Report, error) {
	if len(groups) == 0 {
		groups = AllGroups
	}
	for _, g := range groups {
		if !slices.Contains(AllGroups, g) {
			return nil, fmt.Errorf("unknown check group %q; the groups are %s", g, strings.Join(AllGroups, ", "))
		}
	}

	report := &Report{}
	path := TenantEnvPath(root, tenant)
	env, err := config.ParseEnvFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("no settings for deployment %q at %s", tenant, path)
		}
		return nil, err
	}
	for _, g := range AllGroups {
		if !slices.Contains(groups, g) {
			continue
		}
		switch g {
		case GroupEnv:
			verifyEnv(report, env, tenant)
			verifyCompose(report, root)
		case GroupDB:
			verifyDatabase(report)
		case GroupCube:
			verifySemanticLayer(report, root)
		}
	}
	return report, nil
}

// VerifySemanticLayer runs the semantic layer's group alone, against a model
// on this machine. It needs no settings file, so it is what a running service
// can check about itself: the model it ships is the one it serves, and a fact
// cube missing from the scope table is served unfiltered to every token.
func VerifySemanticLayer(root string) *Report {
	report := &Report{}
	verifySemanticLayer(report, root)
	return report
}

// VerifySettings runs the settings group against an environment already read
// — a running process's own, rather than a file. It leaves out the checks
// that read the deployment's files, because a service inside a container has
// neither the compose file nor the env file: those stay with the command an
// operator runs on the host.
func VerifySettings(env map[string]string, tenant string) *Report {
	report := &Report{}
	verifyEnv(report, env, tenant)
	return report
}

// verifyEnv catches the settings that are wrong from the moment a deployment
// is provisioned and stay wrong because nobody looks at them again.
func verifyEnv(r *Report, env map[string]string, tenant string) {
	const group = GroupEnv

	// The tenant is what the token signer writes into every token and what
	// the semantic layer's background refresh runs as. Both read this one
	// setting, which is what keeps a rollup built by the refresh in the same
	// namespace as the queries that would use it.
	switch name := env[config.Tenant]; {
	case name == "":
		r.add(group, Fail, config.Tenant+" is not set",
			"tokens would name no tenant and the background refresh would have nothing to run as")
	case name != tenant:
		r.add(group, Fail, config.Tenant+"="+name,
			"names a tenant other than the deployment "+tenant+" whose settings these are")
	default:
		r.add(group, Pass, config.Tenant+"="+name, "")
	}

	switch env[config.CubeDevMode] {
	case "false":
		r.add(group, Pass, config.CubeDevMode+"=false", "")
	case "":
		r.add(group, Fail, config.CubeDevMode+" is not set",
			"unset defaults to development mode, which serves queries without checking the token at all")
	default:
		r.add(group, Fail, config.CubeDevMode+"="+env[config.CubeDevMode],
			"development mode skips token verification entirely and opens the query playground")
	}

	secret := env[config.CubeAPISecret]
	switch {
	case secret == "":
		r.add(group, Fail, config.CubeAPISecret+" is not set", "the semantic layer would accept unsigned tokens")
	case len(secret) < 32:
		r.add(group, Fail, config.CubeAPISecret+" is too short", fmt.Sprintf("%d bytes, need at least 32", len(secret)))
	default:
		r.add(group, Pass, config.CubeAPISecret+" is set and long enough", "")
	}

	sessionKey := env[config.SessionKey]
	switch {
	case sessionKey == "":
		r.add(group, Fail, config.SessionKey+" is not set", "the api service cannot sign sessions")
	case len(sessionKey) < 32:
		r.add(group, Fail, config.SessionKey+" is too short", fmt.Sprintf("%d bytes, need at least 32", len(sessionKey)))
	case sessionKey == secret:
		r.add(group, Fail, config.SessionKey+" equals "+config.CubeAPISecret,
			"the browser-facing token key would also forge sessions")
	default:
		r.add(group, Pass, config.SessionKey+" is separate from "+config.CubeAPISecret, "")
	}

	owner, ownerErr := ownerRole(env[config.DatabaseURL])
	switch {
	case env[config.DatabaseURL] == "":
		r.add(group, Fail, config.DatabaseURL+" is not set", "nothing can run")
	case ownerErr != nil:
		r.add(group, Fail, config.DatabaseURL+" names no role", ownerErr.Error())
	default:
		r.add(group, Pass, config.DatabaseURL+" runs as "+owner, "this role creates the tables and therefore owns them")
	}

	dbUser := env[config.CubeDBUser]
	switch {
	case dbUser == "":
		r.add(group, Fail, config.CubeDBUser+" is not set", "the semantic layer would connect as whoever the connection string names")
	case isAdminRole(dbUser):
		r.add(group, Fail, config.CubeDBUser+"="+dbUser,
			"an administrative role is exempt from row level security, so every later check becomes meaningless")
	case owner != "" && dbUser == owner:
		// The likeliest form of the failure above, and the one that does not
		// look like a mistake: reusing the role that runs migrations. It owns
		// every table it creates, and a table owner is exempt from row
		// filtering unless the tables are told otherwise.
		r.add(group, Fail, config.CubeDBUser+"="+dbUser,
			"this is the role that creates the tables, and a table owner is exempt from row filtering")
	default:
		r.add(group, Pass, config.CubeDBUser+"="+dbUser, "")
	}

	// The cache store is the queue and cache driver, not only where
	// pre-aggregations are kept: with development mode off, the semantic layer
	// refuses to serve any query at all when it cannot reach one. That failure
	// is loud, which is not the danger — the danger is the repair nearest to
	// hand, which is turning development mode on to get the service up.
	switch host := env[config.CubeStoreHost]; {
	case host == "":
		r.add(group, Fail, config.CubeStoreHost+" is not set",
			"the semantic layer will not serve without a cache store, and the quickest way out of that is development mode")
	case strings.ContainsAny(host, ":/"):
		// A host that carries its own port or scheme is the shape published
		// examples are written in, and it reads as an address that works. The
		// port is a separate setting here, so what gets dialled is not what
		// was written, and the service fails to start for a reason that does
		// not name this line.
		r.add(group, Fail, config.CubeStoreHost+"="+host,
			"a host name and nothing else: the port belongs in "+config.CubeStorePort)
	default:
		r.add(group, Pass, config.CubeStoreHost+"="+host, "")
	}

	// Named rather than left to the image's default, so that reading the
	// deployment's settings tells you what it will connect to.
	port := env[config.CubeStorePort]
	n, portErr := strconv.Atoi(port)
	switch {
	case port == "":
		r.add(group, Fail, config.CubeStorePort+" is not set",
			"the deployment would reach whichever port the image happens to default to")
	case portErr != nil || n < 1 || n > 65535:
		r.add(group, Fail, config.CubeStorePort+"="+port, "not a port number")
	default:
		r.add(group, Pass, config.CubeStorePort+"="+port, "")
	}

	// One database described twice. The collector reads the url; the database
	// container reads the three variables. Disagreeing means the collector
	// writes to one database while the transform layer builds in another, and
	// both of them succeed.
	verifyDatabaseSpelling(r, group, env)
}

func verifyDatabaseSpelling(r *Report, group string, env map[string]string) {
	dsn := env[config.DatabaseURL]
	if dsn == "" {
		return
	}
	user, _ := ownerRole(dsn)
	password, database := credentialsIn(dsn)

	for _, pair := range []struct{ key, fromURL string }{
		{config.PostgresUser, user},
		{config.PostgresPassword, password},
		{config.PostgresDB, database},
	} {
		value := env[pair.key]
		switch {
		case value == "":
			r.add(group, Fail, pair.key+" is not set",
				"the database container needs it, and it has to be the same database "+config.DatabaseURL+" names")
		case pair.fromURL == "":
			r.add(group, Skip, pair.key+" cannot be compared",
				config.DatabaseURL+" does not spell this part out")
		case value != pair.fromURL:
			r.add(group, Fail, pair.key+" disagrees with "+config.DatabaseURL,
				"one names "+redact(pair.key, value)+", the other "+redact(pair.key, pair.fromURL))
		default:
			r.add(group, Pass, pair.key+" agrees with "+config.DatabaseURL, "")
		}
	}
}

// redact keeps a password out of a report that goes into job logs while still
// saying that two of them differ.
func redact(key, value string) string {
	if key == config.PostgresPassword {
		return "a different value"
	}
	return value
}

// credentialsIn reads the password and database name out of a connection
// string. Both are optional there, and an absent one is not a mismatch.
func credentialsIn(dsn string) (password, database string) {
	if parsed, err := url.Parse(dsn); err == nil && parsed.Host != "" {
		password, _ = parsed.User.Password()
		return password, strings.TrimPrefix(parsed.Path, "/")
	}
	for _, field := range strings.Fields(dsn) {
		if key, value, ok := strings.Cut(field, "="); ok {
			switch key {
			case "password":
				password = value
			case "dbname":
				database = value
			}
		}
	}
	return password, database
}

// edgeService is the one service allowed to publish a port. Everything else
// reaches the outside world through it.
const edgeService = "caddy"

// verifyCompose checks that nothing but the edge proxy is published to the
// host. A stray `ports:` on the semantic layer is a direct route to the query
// api that skips the proxy — the service still works, scope is still enforced
// inside it, and the one thing lost is that nobody can tell it happened.
func verifyCompose(r *Report, root string) {
	const group = GroupEnv

	body, err := os.ReadFile(filepath.Join(root, "docker-compose.yml"))
	if os.IsNotExist(err) {
		r.add(group, Skip, "service ports are not published to the host",
			"no deployment compose file in this repository yet")
		return
	}
	if err != nil {
		r.add(group, Fail, "the compose file cannot be read", err.Error())
		return
	}

	var compose struct {
		Services map[string]struct {
			Ports []yaml.Node `yaml:"ports"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(body, &compose); err != nil {
		r.add(group, Fail, "the compose file cannot be read", err.Error())
		return
	}

	var published []string
	for name, service := range compose.Services {
		if name != edgeService && len(service.Ports) > 0 {
			published = append(published, name)
		}
	}
	sort.Strings(published)

	if len(published) > 0 {
		r.add(group, Fail, "a service other than "+edgeService+" publishes a port",
			strings.Join(published, ", ")+": reachable from the host, which is a route around the proxy")
		return
	}
	r.add(group, Pass, "only "+edgeService+" is published to the host", "")
}

func verifyDatabase(r *Report) {
	r.add(GroupDB, Skip, "scoping policies on fact tables",
		"not built in this release: the only path to the data is the semantic layer, and it enforces scope itself")
}

// factTable is the convention that makes this check possible without a second
// list to keep in step: a cube built on a fact table names one in sql_table.
var factTable = regexp.MustCompile(`(?i)^["']?core\.fact_`)

// snapshotTable is the same convention for the facts that hold one row per
// month end rather than one per event: their names end in _balance or
// _snapshot.
var snapshotTable = regexp.MustCompile(`(?i)^["']?core\.fact_\w+_(balance|snapshot)["']?$`)

// tableEntry matches one key of a table object such as SCOPED_CUBES. Reading
// the semantic layer's own configuration rather than a copy of it is the
// point: a copy is a second place to forget.
var tableEntry = regexp.MustCompile(`(?m)^\s*(\w+)\s*:\s*['"]([^'"]+)['"]`)

func verifySemanticLayer(r *Report, root string) {
	const group = GroupCube

	facts, err := factCubes(filepath.Join(root, "cube", "model", "cubes"))
	switch {
	case os.IsNotExist(err):
		r.add(group, Skip, "every fact cube is scoped", "no cube model in this repository yet")
		return
	case err != nil:
		r.add(group, Fail, "cube model cannot be read", err.Error())
		return
	case len(facts) == 0:
		r.add(group, Skip, "every fact cube is scoped", "the cube model declares no fact cubes")
		return
	}

	scoped, err := cubeTable(filepath.Join(root, "cube", "scope.js"), "SCOPED_CUBES")
	if err != nil {
		// Unreadable means unverified, and unverified here is a failure: the
		// whole point of the check is that a missing entry is invisible.
		r.add(group, Fail, "the scope table cannot be read", err.Error())
		return
	}

	var missing []string
	for _, cube := range facts {
		if _, ok := scoped[cube]; !ok {
			missing = append(missing, cube)
		}
	}
	sort.Strings(missing)

	if len(missing) > 0 {
		r.add(group, Fail, "a fact cube is not scoped",
			fmt.Sprintf("%s served unfiltered to every token", strings.Join(missing, ", ")))
		return
	}
	r.add(group, Pass, fmt.Sprintf("every fact cube is scoped (%s)", strings.Join(facts, ", ")), "")

	verifySnapshotCubes(r, group, root)
	verifyPreAggregations(r, group, filepath.Join(root, "cube", "model", "cubes"), scoped)
}

// verifySnapshotCubes checks that every cube on a table holding one row per
// month end is in the table that makes the query layer refuse to sum it
// across month ends.
//
// A snapshot cube left out of that table is served like an ordinary fact: a
// year of month-end balances added into one figure, twelve times the money,
// with a success status. Nothing downstream can tell.
func verifySnapshotCubes(r *Report, group, root string) {
	snapshots, err := snapshotCubes(filepath.Join(root, "cube", "model", "cubes"))
	if err != nil {
		r.add(group, Fail, "cube model cannot be read", err.Error())
		return
	}
	if len(snapshots) == 0 {
		r.add(group, Skip, "every snapshot cube is pinned to one snapshot", "the cube model declares no snapshot cubes")
		return
	}

	pinned, err := cubeTable(filepath.Join(root, "cube", "scope.js"), "SNAPSHOT_CUBES")
	if err != nil {
		r.add(group, Fail, "the snapshot table cannot be read", err.Error())
		return
	}

	var missing []string
	for _, cube := range snapshots {
		if _, ok := pinned[cube]; !ok {
			missing = append(missing, cube)
		}
	}
	sort.Strings(missing)

	if len(missing) > 0 {
		r.add(group, Fail, "a snapshot cube can be summed across snapshots",
			fmt.Sprintf("%s: a year of month-end balances answers as twelve times the money", strings.Join(missing, ", ")))
		return
	}
	r.add(group, Pass, fmt.Sprintf("every snapshot cube is pinned to one snapshot (%s)", strings.Join(snapshots, ", ")), "")
}

// verifyPreAggregations checks that a rollup on a scoped cube carries the
// dimension the scope filter lands on.
//
// The filter is injected before Cube matches a rollup, so one without that
// dimension is missed by exactly the users who are scoped and hit by the ones
// who are not. The symptom is the same widget on the same dashboard being fast
// or slow depending on who logged in, which is diagnosed late and by accident.
func verifyPreAggregations(r *Report, group, dir string, scoped map[string]string) {
	cubes, err := cubeRollups(dir)
	if err != nil {
		r.add(group, Fail, "pre-aggregations cannot be read", err.Error())
		return
	}

	var checked, bad []string
	for _, c := range cubes {
		dimension, ok := scoped[c.Name]
		if !ok {
			continue
		}
		c.ScopeDimension = dimension
		for _, agg := range c.Rollups {
			name := c.Name + "." + agg.Name
			if slices.Contains(agg.Dimensions, c.ScopeDimension) ||
				slices.Contains(agg.Dimensions, c.Name+"."+c.ScopeDimension) {
				checked = append(checked, name)
				continue
			}
			bad = append(bad, name)
		}
	}

	switch {
	case len(bad) > 0:
		sort.Strings(bad)
		r.add(group, Fail, "a pre-aggregation drops the scope dimension",
			fmt.Sprintf("%s: scoped users miss it and fall through to the database", strings.Join(bad, ", ")))
	case len(checked) == 0:
		r.add(group, Skip, "pre-aggregations carry the scope dimension", "no pre-aggregation is declared yet")
	default:
		sort.Strings(checked)
		r.add(group, Pass, "every pre-aggregation carries the scope dimension ("+strings.Join(checked, ", ")+")", "")
	}
}

// cubeRollup is one cube's rollups plus the dimension its scope filter uses.
type cubeRollup struct {
	Name           string
	ScopeDimension string
	Rollups        []struct {
		Name       string   `yaml:"name"`
		Dimensions []string `yaml:"dimensions"`
	}
}

func cubeRollups(dir string) ([]cubeRollup, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var out []cubeRollup
	for _, entry := range entries {
		if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".yml") && !strings.HasSuffix(entry.Name(), ".yaml")) {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var file struct {
			Cubes []struct {
				Name    string `yaml:"name"`
				Rollups []struct {
					Name       string   `yaml:"name"`
					Dimensions []string `yaml:"dimensions"`
				} `yaml:"pre_aggregations"`
			} `yaml:"cubes"`
		}
		if err := yaml.Unmarshal(body, &file); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		for _, cube := range file.Cubes {
			out = append(out, cubeRollup{Name: cube.Name, Rollups: cube.Rollups})
		}
	}
	return out, nil
}

// factCubes reads the cube model and returns the names of the cubes built on
// fact tables.
func factCubes(dir string) ([]string, error) {
	return cubesOn(dir, factTable)
}

// snapshotCubes returns the names of the cubes built on month-end tables.
func snapshotCubes(dir string) ([]string, error) {
	return cubesOn(dir, snapshotTable)
}

// cubesOn returns the names of the cubes whose sql_table matches the pattern.
func cubesOn(dir string, pattern *regexp.Regexp) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var names []string
	for _, entry := range entries {
		if entry.IsDir() || (!strings.HasSuffix(entry.Name(), ".yml") && !strings.HasSuffix(entry.Name(), ".yaml")) {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var file struct {
			Cubes []struct {
				Name     string `yaml:"name"`
				SQLTable string `yaml:"sql_table"`
			} `yaml:"cubes"`
		}
		if err := yaml.Unmarshal(body, &file); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		for _, cube := range file.Cubes {
			if pattern.MatchString(strings.TrimSpace(cube.SQLTable)) {
				names = append(names, cube.Name)
			}
		}
	}
	sort.Strings(names)
	return names, nil
}

// cubeTable reads one of the query layer's tables — SCOPED_CUBES,
// SNAPSHOT_CUBES — as cube name to the dimension the rule applies through,
// exactly as the semantic layer itself will read it.
func cubeTable(path, name string) (map[string]string, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text := string(body)
	open := strings.Index(text, "const "+name)
	if open < 0 {
		return nil, fmt.Errorf("%s declares no %s", path, name)
	}
	close := strings.Index(text[open:], "}")
	if close < 0 {
		return nil, fmt.Errorf("%s: %s is not closed", path, name)
	}

	out := map[string]string{}
	for _, m := range tableEntry.FindAllStringSubmatch(text[open:open+close], -1) {
		// The value is written as Cube.dimension; only the dimension half is
		// needed to check a rollup's dimension list.
		out[m[1]] = strings.TrimPrefix(m[2], m[1]+".")
	}
	return out, nil
}

// ownerRole reads the role a connection string signs in as. That role runs
// the schema and owns what it creates, which is what makes reusing it
// elsewhere dangerous.
func ownerRole(dsn string) (string, error) {
	if dsn == "" {
		return "", errors.New("empty")
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		parsed, err := url.Parse(dsn)
		if err != nil {
			return "", fmt.Errorf("cannot be read as a connection string")
		}
		if name := parsed.User.Username(); name != "" {
			return name, nil
		}
		return "", errors.New("the connection string names no role, so the server picks one and this check cannot run")
	}
	for _, field := range strings.Fields(dsn) {
		if key, value, ok := strings.Cut(field, "="); ok && key == "user" {
			return value, nil
		}
	}
	return "", errors.New("the connection string names no role, so the server picks one and this check cannot run")
}

// isAdminRole spots the role names that come with the cluster and own
// everything in it.
func isAdminRole(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "postgres", "root", "superuser":
		return true
	}
	return false
}
