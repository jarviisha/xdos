package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const longKey = "0123456789abcdef0123456789abcdef"

func setServeEnv(t *testing.T) {
	t.Helper()
	t.Setenv(DatabaseURL, "postgres://localhost/xdos")
	t.Setenv(Tenant, "acme")
	t.Setenv(SessionKey, longKey)
	t.Setenv(CubeAPISecret, strings.Repeat("f", 32))
}

func TestLoadServe(t *testing.T) {
	setServeEnv(t)
	cfg, err := LoadServe()
	if err != nil {
		t.Fatalf("LoadServe: %v", err)
	}
	if cfg.ListenAddr != DefaultListenAddr {
		t.Errorf("listen address %q, want the default %q", cfg.ListenAddr, DefaultListenAddr)
	}
	if cfg.Tenant != "acme" {
		t.Errorf("tenant %q", cfg.Tenant)
	}
}

func TestLoadServeReportsEveryProblemAtOnce(t *testing.T) {
	t.Setenv(DatabaseURL, "")
	t.Setenv(Tenant, "")
	t.Setenv(SessionKey, "")
	t.Setenv(CubeAPISecret, "")

	_, err := LoadServe()
	if err == nil {
		t.Fatal("an empty environment was accepted")
	}
	for _, key := range []string{DatabaseURL, Tenant, SessionKey, CubeAPISecret} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("error does not mention %s:\n%v", key, err)
		}
	}
}

func TestLoadServeRejectsWeakKeys(t *testing.T) {
	t.Run("short session key", func(t *testing.T) {
		setServeEnv(t)
		t.Setenv(SessionKey, "short")
		if _, err := LoadServe(); err == nil {
			t.Fatal("accepted a short session key")
		}
	})

	t.Run("one key for both credentials", func(t *testing.T) {
		setServeEnv(t)
		t.Setenv(CubeAPISecret, longKey)
		_, err := LoadServe()
		if err == nil {
			t.Fatal("accepted the same key for sessions and query tokens")
		}
		if !strings.Contains(err.Error(), CubeAPISecret) {
			t.Errorf("error does not explain the collision:\n%v", err)
		}
	})
}

// A collection run needs a database and nothing else from the environment:
// what it collects from is the configuration saved in that database, and the
// run says so itself when there is none.
func TestLoadETLNeedsOnlyTheDatabase(t *testing.T) {
	t.Setenv(DatabaseURL, "postgres://localhost/xdos")
	t.Setenv(SourceName, "")
	cfg, err := LoadETL()
	if err != nil {
		t.Fatalf("a run with no SOURCE was refused: %v", err)
	}
	if cfg.SourceName != "" {
		t.Errorf("SourceName = %q, want empty", cfg.SourceName)
	}
}

func TestParseEnvFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	body := "# a comment\n\nexport A=1\nB=\"quoted value\"\nC='single'\nD=has=equals\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	values, err := ParseEnvFile(path)
	if err != nil {
		t.Fatalf("ParseEnvFile: %v", err)
	}
	for key, want := range map[string]string{"A": "1", "B": "quoted value", "C": "single", "D": "has=equals"} {
		if got := values[key]; got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if len(values) != 4 {
		t.Errorf("parsed %d entries, want 4: %v", len(values), values)
	}
}

func TestParseEnvFileRejectsGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("A=1\nnot a setting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseEnvFile(path); err == nil {
		t.Fatal("a malformed line was accepted")
	}
}

func TestASizeIsReadTheWayADiskIsTalkedAbout(t *testing.T) {
	for _, tc := range []struct {
		set  string
		want int64
	}{
		{"", 0},
		{"50GB", 50 << 30},
		{"500 MB", 500 << 20},
		{"1.5TB", int64(1.5 * float64(int64(1)<<40))},
		{"1024", 1024},
	} {
		t.Setenv("XDOS_STORAGE_WARN", tc.set)
		var e reader
		if got := e.size("XDOS_STORAGE_WARN"); got != tc.want {
			t.Errorf("%q read as %d, want %d", tc.set, got, tc.want)
		}
		if err := e.err(); err != nil {
			t.Errorf("%q: %v", tc.set, err)
		}
	}

	t.Setenv("XDOS_STORAGE_WARN", "quite big")
	var e reader
	e.size("XDOS_STORAGE_WARN")
	if err := e.err(); err == nil {
		t.Error("a size nobody can read was accepted")
	}
}
