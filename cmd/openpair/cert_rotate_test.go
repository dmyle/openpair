// cert_rotate_test.go: CLI behavior of `cert --rotate` in isolation.

package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dmyle/openpair/internal/caddy"
	"github.com/dmyle/openpair/internal/config"
	"github.com/dmyle/openpair/internal/supervisor"
)

func TestRunCertRotateRejectsOut(t *testing.T) {
	// The conflict check must fire before anything else happens.
	if code := runCertRotate(filepath.Join(t.TempDir(), "ca.crt"), true, true, "", "", true, time.Minute); code != 1 {
		t.Fatalf("runCertRotate with --out = %d, want 1", code)
	}
}

func TestConfirmRotate(t *testing.T) {
	cases := []struct {
		yes         bool
		interactive bool
		input       string
		want        bool
	}{
		{yes: true, interactive: false, want: true},
		{yes: false, interactive: false, input: "y\n", want: false},
		{yes: false, interactive: true, input: "n\n", want: false},
		{yes: false, interactive: true, input: "\n", want: false},
		{yes: false, interactive: true, input: "y\n", want: true},
		{yes: false, interactive: true, input: "YES\n", want: true},
	}
	for _, tc := range cases {
		got := confirmRotate(tc.yes, tc.interactive, strings.NewReader(tc.input), io.Discard)
		if got != tc.want {
			t.Fatalf("confirmRotate(yes=%v, interactive=%v, input=%q) = %v, want %v",
				tc.yes, tc.interactive, tc.input, got, tc.want)
		}
	}
}

// isolateRotateEnv points config, state and Caddy data at temp dirs.
func isolateRotateEnv(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
}

func makeTestCA(t *testing.T) string {
	t.Helper()
	dataDir, err := caddy.DataDir()
	if err != nil {
		t.Fatalf("DataDir: %v", err)
	}
	authority := caddy.AuthorityDir(dataDir)
	if err := os.MkdirAll(authority, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(authority, "root.crt"), []byte("OLD-ROOT"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return dataDir
}

func startForeignCaddy(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "caddy")
	scriptBody := "#!/bin/sh\ntrap 'exit 0' TERM INT\nsleep 30 &\nwait $!\n"
	if err := os.WriteFile(script, []byte(scriptBody), 0o755); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cmd := exec.Command(script, "run", "--config", "/etc/caddy/Caddyfile")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start foreign caddy: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGKILL)
		_ = supervisor.WaitPIDGone(cmd.Process.Pid, time.Second)
	})
}

func TestRunCertRotateRefusesLANDisabled(t *testing.T) {
	isolateRotateEnv(t)
	cfg := config.Config{OpenCodePort: 18096, LanPort: 18443}
	if err := config.Save(cfg); err != nil {
		t.Fatalf("Save config: %v", err)
	}
	if code := runCertRotate("", true, true, "", "", true, time.Minute); code != 1 {
		t.Fatalf("runCertRotate with LAN disabled = %d, want 1", code)
	}
}

func TestRunCertRotateRefusesForeignCaddy(t *testing.T) {
	isolateRotateEnv(t)
	cfg := config.Config{OpenCodePort: 18096, LanPort: 18443, LanEnabled: true}
	cfg.Caddyfile = "definitely-not-in-our-cmdline-Caddyfile"
	if err := config.Save(cfg); err != nil {
		t.Fatalf("Save config: %v", err)
	}
	makeTestCA(t)
	startForeignCaddy(t)

	if code := runCertRotate("", true, true, "", "", true, time.Minute); code != 1 {
		t.Fatalf("runCertRotate = %d, want 1", code)
	}
	if _, err := os.Stat(caddyCAPath()); err != nil {
		t.Fatalf("old CA was touched during refused rotation: %v", err)
	}
}

func TestRunCertRotateWithoutStack(t *testing.T) {
	isolateRotateEnv(t)
	cfg := config.Config{OpenCodePort: 18096, LanPort: 18443, LanEnabled: true}
	cfg.Caddyfile = filepath.Join(t.TempDir(), "test-Caddyfile")
	if err := config.Save(cfg); err != nil {
		t.Fatalf("Save config: %v", err)
	}
	if pids := supervisor.ForeignCaddyPIDs(cfg.Caddyfile); len(pids) > 0 {
		t.Skipf("a foreign Caddy (pid %d) is running on this machine", pids[0])
	}
	dataDir := makeTestCA(t)
	unrelated := filepath.Join(dataDir, "unrelated.txt")
	if err := os.WriteFile(unrelated, []byte("KEEP"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if code := runCertRotate("", true, true, "", "", true, time.Minute); code != 0 {
		t.Fatalf("runCertRotate = %d, want 0", code)
	}
	if _, err := os.Stat(caddyCAPath()); !os.IsNotExist(err) {
		t.Fatalf("authority dir should be renamed, stat err = %v", err)
	}
	backups, err := filepath.Glob(caddy.AuthorityDir(dataDir) + ".pre-rotate-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected one backup dir, got %v (err %v)", backups, err)
	}
	if data, rerr := os.ReadFile(filepath.Join(backups[0], "root.crt")); rerr != nil || string(data) != "OLD-ROOT" {
		t.Fatalf("backup root.crt: data = %q, err = %v", data, rerr)
	}
	if data, rerr := os.ReadFile(unrelated); rerr != nil || string(data) != "KEEP" {
		t.Fatalf("unrelated data was touched: data = %q, err = %v", data, rerr)
	}
}
