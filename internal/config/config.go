// Package config reads a deployment's settings from the environment. Every
// deployment runs the same binary and the same images; what differs between
// them is configuration data, so nothing here is ever selected by a name in
// code.
package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Environment variable names, in one place so that a deployment's env file and
// the code that reads it cannot drift apart quietly.
const (
	DatabaseURL  = "XDOS_DATABASE_URL"
	SourceName   = "SOURCE"
	SourceConfig = "XDOS_SOURCE_CONFIG"
	Tenant       = "XDOS_TENANT"
	SessionKey   = "XDOS_SESSION_KEY"
	// The key the values a configuration names are stored under. Optional:
	// without it they are stored as they are given, which is what every
	// deployment did before there was one.
	SecretKey = "XDOS_SECRET_KEY"
	// The key this deployment used before the current one. Set only while a
	// key is being changed: it opens what it sealed and seals nothing, and
	// comes out of the settings once the reseal has rewritten those values.
	SecretKeyOld = "XDOS_SECRET_KEY_OLD"
	// Where this deployment says so when a collection or a build fails. A
	// url that is posted to; empty means nobody is told.
	AlertWebhook = "XDOS_ALERT_WEBHOOK"
	// How large this deployment may grow before the console says so. A size
	// with a unit, such as 50GB; empty means no threshold and no warning.
	StorageWarn   = "XDOS_STORAGE_WARN"
	ListenAddr    = "XDOS_LISTEN"
	CubeAPISecret = "CUBEJS_API_SECRET"
	CubeDevMode   = "CUBEJS_DEV_MODE"
	CubeDBUser    = "CUBEJS_DB_USER"
	CubeStoreHost = "CUBEJS_CUBESTORE_HOST"
	CubeStorePort = "CUBEJS_CUBESTORE_PORT"
	// The assistant. Without a key the api serves everything but the chat
	// endpoint, and says so on /api/meta, so a deployment opts in by setting
	// one rather than opting out by unsetting something.
	GeminiAPIKey = "XDOS_GEMINI_API_KEY"
	GeminiModel  = "XDOS_GEMINI_MODEL"
	// The assistant's voice: a speech model and one of its voices. An
	// empty voice means answers are written only.
	GeminiSpeechModel = "XDOS_GEMINI_SPEECH_MODEL"
	GeminiVoice       = "XDOS_GEMINI_VOICE"
	// Where the api reaches the semantic layer from inside the network, for
	// the queries the assistant runs on a person's behalf.
	CubeURL = "XDOS_CUBE_URL"

	// The same database the url above names, spelled the way the postgres
	// image needs it. Two spellings of one thing, which is why they are
	// checked against each other rather than trusted.
	PostgresUser     = "POSTGRES_USER"
	PostgresPassword = "POSTGRES_PASSWORD"
	PostgresDB       = "POSTGRES_DB"
)

// DefaultListenAddr is the address the api service binds when none is given.
// Only the edge proxy is published to the host, so this is an internal port.
const DefaultListenAddr = ":8080"

// DefaultCubeURL is the semantic layer's address on the deployment network,
// the service name the stack gives it.
const DefaultCubeURL = "http://cube:4000"

// DefaultGeminiModel is the model the assistant runs on when the deployment
// names none.
const DefaultGeminiModel = "gemini-3.8-flash"

// minSecretSize matches the smallest key the signer will accept. Checking it
// at startup turns a weak key into a boot failure instead of a surprise on the
// day someone tries to forge a token.
const minSecretSize = 32

// ETL is what a collection run needs.
type ETL struct {
	DatabaseURL string
	SourceName  string

	// SecretKey opens the values this deployment has stored. Empty on a
	// deployment that stores them as they are; SecretKeyOld is the one it
	// used before, set only while a key is being changed.
	SecretKey    []byte
	SecretKeyOld []byte

	// Tenant names this deployment in what it says outward, and
	// AlertWebhook is where it says it. Empty means nobody is told.
	Tenant       string
	AlertWebhook string

	// SourceConfig points at a source described by configuration. Empty means
	// the source is one of the hand-written implementations, named by
	// SourceName.
	SourceConfig string
}

// Serve is what the api service needs.
type Serve struct {
	DatabaseURL string
	Tenant      string
	// SourceName and SourceConfig are what the collector runs on, read here
	// so that the console can say which system this deployment collects from
	// and how. The api never opens a source with them: it reads the file to
	// describe it, and leaves collecting to the scheduled job.
	SourceName    string
	SourceConfig  string
	ListenAddr    string
	SessionKey    []byte
	SecretKey     []byte
	SecretKeyOld  []byte
	CubeAPISecret []byte
	// StorageWarn is how large the database may grow before the console
	// warns. Zero means nobody has said, and nothing is warned about.
	StorageWarn int64
	// AlertWebhook is where a failed collection or build is reported. The
	// api sends nothing itself; it reads this to say whether anybody is
	// told at all.
	AlertWebhook string
	CubeURL      string
	// GeminiAPIKey is empty on a deployment without the assistant.
	GeminiAPIKey string
	GeminiModel  string
	// GeminiVoice is empty on a deployment whose assistant does not speak.
	GeminiSpeechModel string
	GeminiVoice       string
}

// Database is the one setting every command needs.
type Database struct {
	URL string
}

// LoadDatabase reads just the storage settings, for commands that touch
// nothing else.
func LoadDatabase() (Database, error) {
	var e reader
	cfg := Database{URL: e.required(DatabaseURL)}
	return cfg, e.err()
}

// LoadETL reads the collection settings, reporting every missing variable at
// once rather than one per restart.
func LoadETL() (ETL, error) {
	var e reader
	cfg := ETL{
		DatabaseURL: e.required(DatabaseURL),
		// The name a deployment collects under is fixed by the first
		// configuration saved to it, so this is only what a deployment that
		// has saved none is still running on: its file, or one of the
		// hand-written sources named here and nowhere else.
		SourceName:   e.optional(SourceName, ""),
		SourceConfig: e.optional(SourceConfig, ""),
		SecretKey:    []byte(e.optional(SecretKey, "")),
		SecretKeyOld: []byte(e.optional(SecretKeyOld, "")),
		Tenant:       e.optional(Tenant, ""),
		AlertWebhook: e.optional(AlertWebhook, ""),
	}
	return cfg, e.err()
}

// LoadServe reads the api settings.
func LoadServe() (Serve, error) {
	var e reader
	cfg := Serve{
		DatabaseURL:   e.required(DatabaseURL),
		Tenant:        e.required(Tenant),
		SourceName:    e.optional(SourceName, ""),
		SourceConfig:  e.optional(SourceConfig, ""),
		ListenAddr:    e.optional(ListenAddr, DefaultListenAddr),
		SessionKey:    []byte(e.secret(SessionKey)),
		SecretKey:     []byte(e.optional(SecretKey, "")),
		SecretKeyOld:  []byte(e.optional(SecretKeyOld, "")),
		StorageWarn:   e.size(StorageWarn),
		AlertWebhook:  e.optional(AlertWebhook, ""),
		CubeAPISecret: []byte(e.secret(CubeAPISecret)),
		CubeURL:       e.optional(CubeURL, DefaultCubeURL),
		GeminiAPIKey:  e.optional(GeminiAPIKey, ""),
		GeminiModel:   e.optional(GeminiModel, DefaultGeminiModel),

		GeminiSpeechModel: e.optional(GeminiSpeechModel, ""),
		GeminiVoice:       e.optional(GeminiVoice, ""),
	}
	// Two credentials with two lifetimes and two audiences. Signing both with
	// one key means a leaked semantic-layer token, which reaches the browser,
	// is also a session forging key.
	if len(cfg.SessionKey) > 0 && string(cfg.SessionKey) == string(cfg.CubeAPISecret) {
		e.reject(SessionKey, "must differ from "+CubeAPISecret)
	}
	return cfg, e.err()
}

// reader collects everything wrong with the environment before failing, so a
// misconfigured deployment is fixed in one pass.
type reader struct {
	problems []string
}

func (r *reader) required(key string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		r.problems = append(r.problems, key+" is not set")
	}
	return v
}

func (r *reader) secret(key string) string {
	v := r.required(key)
	if v != "" && len(v) < minSecretSize {
		r.reject(key, fmt.Sprintf("is %d bytes, need at least %d", len(v), minSecretSize))
		return ""
	}
	return v
}

func (r *reader) optional(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func (r *reader) reject(key, why string) {
	r.problems = append(r.problems, key+" "+why)
}

func (r *reader) err() error {
	if len(r.problems) == 0 {
		return nil
	}
	return fmt.Errorf("environment:\n  %s", strings.Join(r.problems, "\n  "))
}

// ParseEnvFile reads a deployment's env file into a map. It exists so that
// checks can inspect what a deployment will actually run with, rather than
// what the process running the check happens to have inherited.
func ParseEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	values := map[string]string{}
	scanner := bufio.NewScanner(f)
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		text = strings.TrimPrefix(text, "export ")
		key, value, ok := strings.Cut(text, "=")
		if !ok {
			return nil, fmt.Errorf("%s:%d: not KEY=VALUE", path, line)
		}
		values[strings.TrimSpace(key)] = unquote(strings.TrimSpace(value))
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func unquote(v string) string {
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			return v[1 : len(v)-1]
		}
	}
	return v
}

// size reads a setting written the way a disk is talked about — 50GB, 500MB,
// 1TB — and answers in bytes. Empty is no answer rather than zero bytes:
// nobody has said how large is too large, so nothing is too large.
func (r *reader) size(key string) int64 {
	text := strings.TrimSpace(os.Getenv(key))
	if text == "" {
		return 0
	}
	upper := strings.ToUpper(strings.ReplaceAll(text, " ", ""))
	multiplier := int64(1)
	for _, unit := range []struct {
		suffix string
		scale  int64
	}{
		{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"B", 1},
	} {
		if strings.HasSuffix(upper, unit.suffix) {
			upper = strings.TrimSuffix(upper, unit.suffix)
			multiplier = unit.scale
			break
		}
	}
	value, err := strconv.ParseFloat(upper, 64)
	if err != nil || value < 0 {
		r.reject(key, "is not a size: write it as 50GB")
		return 0
	}
	return int64(value * float64(multiplier))
}
