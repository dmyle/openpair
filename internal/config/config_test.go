package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dmyle/openpair/internal/config"
)

func TestConfigSaveLoadRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	want := config.Config{
		OpenCodePort: 18096,
		LanPort:      18443,
		LanEnabled:   true,
		LanIP:        "192.0.2.10",
		Caddyfile:    "/tmp/openpair-test/Caddyfile",
		Initialized:  true,
	}
	if err := config.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got != want {
		t.Fatalf("round-trip mismatch:\nwant %#v\ngot  %#v", want, got)
	}
}

func TestConfigLoadMissingFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load missing config: %v", err)
	}
	if want := config.Default(); got != want {
		t.Fatalf("missing config should return defaults:\nwant %#v\ngot  %#v", want, got)
	}
}

func TestConfigLanEnabledDefaultsAndLegacy(t *testing.T) {
	write := func(t *testing.T, data string) {
		t.Helper()
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		if err := os.MkdirAll(filepath.Join(dir, "openpair"), 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "openpair", "config.json"), []byte(data), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	t.Run("fresh default is disabled", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		got, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got.LanEnabled {
			t.Fatal("fresh config should have LAN disabled")
		}
	})

	t.Run("legacy caddyfile enables LAN", func(t *testing.T) {
		write(t, `{"opencode_port":4096,"lan_port":8443,"caddyfile":"/tmp/Caddyfile","initialized":true}`)
		got, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if !got.LanEnabled {
			t.Fatal("legacy config with a Caddyfile should enable LAN")
		}
	})

	t.Run("explicit false stays disabled", func(t *testing.T) {
		write(t, `{"opencode_port":4096,"lan_port":8443,"lan_enabled":false,"caddyfile":"/tmp/Caddyfile","initialized":true}`)
		got, err := config.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got.LanEnabled {
			t.Fatal("explicit lan_enabled=false should stay disabled")
		}
	})
}

func TestConfigLoadInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "openpair"), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	path := filepath.Join(dir, "openpair", "config.json")
	if err := os.WriteFile(path, []byte("{not-json"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if _, err := config.Load(); err == nil {
		t.Fatal("Load invalid JSON: expected error")
	}
}

func TestConfigZeroPortsFallBackToDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "openpair"), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	path := filepath.Join(dir, "openpair", "config.json")
	data := `{"opencode_port":0,"lan_port":0}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	got, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.OpenCodePort != 4096 || got.LanPort != 8443 {
		t.Fatalf("ports not defaulted: %#v", got)
	}
}

func TestConfigPathsUseXDGOverrides(t *testing.T) {
	cfgBase := filepath.Join(t.TempDir(), "config")
	stateBase := filepath.Join(t.TempDir(), "state")
	t.Setenv("XDG_CONFIG_HOME", cfgBase)
	t.Setenv("XDG_STATE_HOME", stateBase)

	wantDir := filepath.Join(cfgBase, "openpair")
	gotDir, err := config.Dir()
	if err != nil {
		t.Fatalf("Dir: %v", err)
	}
	if gotDir != wantDir {
		t.Fatalf("Dir = %q, want %q", gotDir, wantDir)
	}

	wantState := filepath.Join(stateBase, "openpair")
	gotState, err := config.StateDir()
	if err != nil {
		t.Fatalf("StateDir: %v", err)
	}
	if gotState != wantState {
		t.Fatalf("StateDir = %q, want %q", gotState, wantState)
	}

	gotPID, err := config.PIDPath()
	if err != nil {
		t.Fatalf("PIDPath: %v", err)
	}
	if wantPID := filepath.Join(wantState, "up.pid"); gotPID != wantPID {
		t.Fatalf("PIDPath = %q, want %q", gotPID, wantPID)
	}
}

func TestConfigFilePermissions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	if err := config.Save(config.Default()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	path := filepath.Join(dir, "openpair", "config.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("config perms = %o, want 600", perm)
	}
	if data, err := os.ReadFile(path); err != nil {
		t.Fatalf("ReadFile: %v", err)
	} else if !strings.HasSuffix(string(data), "\n") {
		t.Fatal("saved config should end with a newline")
	}
}
