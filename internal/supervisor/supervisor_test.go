package supervisor

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/dmyle/openpair/internal/config"
)

func TestWaitStartReportSuccess(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer w.Close()

	want := Report{OK: true, Label: "Caddy", Msg: "ready", Fix: "none"}
	if err := json.NewEncoder(w).Encode(want); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	// WaitStartReport closes r; close the writer here so the decoder sees EOF.
	_ = w.Close()

	got, err := WaitStartReport(r, time.Second)
	if err != nil {
		t.Fatalf("WaitStartReport: %v", err)
	}
	if got != want {
		t.Fatalf("report mismatch:\nwant %#v\ngot  %#v", want, got)
	}
}

func TestWaitStartReportTimeout(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer w.Close()

	start := time.Now()
	if _, err := WaitStartReport(r, 30*time.Millisecond); err == nil {
		t.Fatal("expected timeout error")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("WaitStartReport waited too long: %v", elapsed)
	}
}

func TestPIDFileLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "up.pid")
	marker := os.Args[0]

	if err := WritePIDFile(path, os.Getpid()); err != nil {
		t.Fatalf("WritePIDFile: %v", err)
	}
	if got := ReadManagedPID(path, marker); got != os.Getpid() {
		t.Fatalf("ReadManagedPID = %d, want %d", got, os.Getpid())
	}
	if got := ReadManagedPID(path, "definitely-not-in-cmdline"); got != 0 {
		t.Fatalf("ReadManagedPID with wrong marker = %d, want 0", got)
	}

	RemoveFileIfPID(path, os.Getpid())
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("PID file should be removed, stat err = %v", err)
	}

	if err := WritePIDFile(path, os.Getpid()); err != nil {
		t.Fatalf("WritePIDFile: %v", err)
	}
	RemoveFileIfPID(path, 999999)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("PID file should remain when PID does not match: %v", err)
	}
}

func TestIsManagedProcess(t *testing.T) {
	if !IsManagedProcess(os.Getpid(), os.Args[0]) {
		t.Fatal("current test process should match its own executable marker")
	}
	if IsManagedProcess(os.Getpid(), "definitely-not-in-cmdline") {
		t.Fatal("current test process should not match unrelated marker")
	}
	if IsManagedProcess(-1, os.Args[0]) {
		t.Fatal("invalid PID should not be managed")
	}
}

func TestTCPReachableAndWaitClosed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	addr := ln.Addr().String()

	if !TCPReachable(addr) {
		t.Fatalf("TCPReachable(%q) = false, want true", addr)
	}
	if WaitTCPClosed(addr, 50*time.Millisecond) {
		t.Fatal("WaitTCPClosed = true while listener is open")
	}
	if err := ln.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if TCPReachable(addr) {
		t.Fatalf("TCPReachable(%q) = true after listener closed", addr)
	}
	if !WaitTCPClosed(addr, time.Second) {
		t.Fatalf("WaitTCPClosed(%q) = false after listener closed", addr)
	}
}

func TestKillOrphansOnlyMatchesOpenpairProcesses(t *testing.T) {
	dir := t.TempDir()

	// The paths deliberately contain "caddy" so KillOrphans can identify them,
	// while the Caddyfile argument distinguishes ours from a foreign process.
	ourCaddyfile := filepath.Join(dir, "ours", "Caddyfile")
	foreignCaddyfile := filepath.Join(dir, "foreign", "Caddyfile")

	script := filepath.Join(dir, "caddy")
	scriptBody := "#!/bin/sh\ntrap 'exit 0' TERM INT\nsleep 30 &\nwait $!\n"
	if err := os.WriteFile(script, []byte(scriptBody), 0o755); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	our := exec.Command(script, ourCaddyfile)
	if err := our.Start(); err != nil {
		t.Fatalf("start ours: %v", err)
	}
	foreign := exec.Command(script, foreignCaddyfile)
	if err := foreign.Start(); err != nil {
		t.Fatalf("start foreign: %v", err)
	}
	t.Cleanup(func() {
		_ = foreign.Process.Signal(syscall.SIGKILL)
		_ = WaitPIDGone(foreign.Process.Pid, time.Second)
	})

	cfg := configForTest(ourCaddyfile, 18096)
	KillOrphans(cfg)

	if !WaitPIDGone(our.Process.Pid, 2*time.Second) {
		t.Fatal("our matching process was not stopped")
	}
	if WaitPIDGone(foreign.Process.Pid, 50*time.Millisecond) {
		t.Fatal("foreign process was stopped")
	}
}

func TestKillOrphansMatchesOurTailscaleServe(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "tailscale-fake")
	scriptBody := "#!/bin/sh\ntrap 'exit 0' TERM INT\nsleep 30 &\nwait $!\n"
	if err := os.WriteFile(script, []byte(scriptBody), 0o755); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	our := exec.Command(script, "serve", "--yes", "18096")
	if err := our.Start(); err != nil {
		t.Fatalf("start fake tailscale serve: %v", err)
	}

	cfg := configForTest("", 18096)
	KillOrphans(cfg)

	if !WaitPIDGone(our.Process.Pid, 2*time.Second) {
		t.Fatal("our matching tailscale serve process was not stopped")
	}
}

func configForTest(caddyfile string, opencodePort int) config.Config {
	return config.Config{Caddyfile: caddyfile, OpenCodePort: opencodePort}
}

func TestProcessStartTime(t *testing.T) {
	start, ok := ProcessStartTime(os.Getpid())
	if !ok {
		t.Fatal("ProcessStartTime could not read the current test process")
	}
	now := time.Now()
	if start.After(now.Add(time.Minute)) {
		t.Fatalf("process start is in the future: %v", start)
	}
	if start.Before(now.Add(-24 * time.Hour)) {
		t.Fatalf("process start is implausibly old: %v", start)
	}
	if _, ok := ProcessStartTime(-1); ok {
		t.Fatal("ProcessStartTime accepted an invalid PID")
	}
}
