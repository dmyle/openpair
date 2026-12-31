package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dmyle/openpair/internal/caddy"
	"github.com/dmyle/openpair/internal/config"
	"github.com/dmyle/openpair/internal/tailscale"
)

type startReport struct {
	OK    bool   `json:"ok"`
	Label string `json:"label,omitempty"`
	Msg   string `json:"msg,omitempty"`
	Fix   string `json:"fix,omitempty"`
}

// spawnDetached starts a new-session background copy of this binary with stdout/stderr to logFile
// and a readiness pipe connected to the child's fd 3.
func spawnDetached(logFile *os.File, args ...string) (*exec.Cmd, *os.File, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		_ = r.Close()
		_ = w.Close()
		return nil, nil, err
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdin = devNull
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.ExtraFiles = []*os.File{w}
	err = cmd.Start()
	_ = devNull.Close()
	_ = w.Close() // close parent's copy so reader gets EOF if child dies
	if err != nil {
		_ = r.Close()
		return nil, nil, err
	}
	return cmd, r, nil
}

func childReporter() func(startReport) {
	f := os.NewFile(3, "ready-pipe")
	used := false
	return func(rep startReport) {
		if used || f == nil {
			return
		}
		used = true
		_ = json.NewEncoder(f).Encode(rep)
		_ = f.Close()
	}
}

func waitStartReport(r *os.File, timeout time.Duration) (startReport, error) {
	type res struct {
		rep startReport
		err error
	}
	ch := make(chan res, 1)
	go func() {
		var rep startReport
		err := json.NewDecoder(r).Decode(&rep)
		_ = r.Close()
		ch <- res{rep, err}
	}()
	select {
	case out := <-ch:
		return out.rep, out.err
	case <-time.After(timeout):
		_ = r.Close()
		return startReport{}, fmt.Errorf("timed out waiting for readiness")
	}
}

func openLogFile() (string, *os.File, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, "openpair.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return "", nil, err
	}
	fmt.Fprintf(f, "\n=== %s (%s) ===\n", strings.Join(os.Args[1:], " "), time.Now().Format(time.RFC3339))
	return path, f, nil
}

func procAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if err := syscall.Kill(pid, 0); err != nil && err != syscall.EPERM {
		return false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err == nil {
		// stat format: pid (comm) state ... ; comm may contain spaces/parens, so cut after last ')'.
		s := string(data)
		if idx := strings.LastIndex(s, ")"); idx >= 0 && idx+2 < len(s) {
			if s[idx+2] == 'Z' { // zombie
				return false
			}
		}
	}
	return true
}

func isManagedProcess(pid int, marker string) bool {
	if !procAlive(pid) {
		return false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return false
	}
	return strings.Contains(string(data), marker)
}

func readManagedPID(path, marker string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if !isManagedProcess(pid, marker) {
		return 0
	}
	return pid
}

func writePIDFile(path string, pid int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), 0o600)
}

func removeFileIfPID(path string, pid int) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	cur, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if cur == pid {
		_ = os.Remove(path)
	}
}

func waitPIDGone(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !procAlive(pid) {
			return true
		}
		if time.Now().After(deadline) {
			return !procAlive(pid)
		}
		time.Sleep(80 * time.Millisecond)
	}
}

func stopSupervisor(pid int, timeout time.Duration) {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = proc.Signal(syscall.SIGTERM)
	if !waitPIDGone(pid, timeout) {
		_ = proc.Signal(syscall.SIGKILL)
		_ = waitPIDGone(pid, time.Second)
	}
}

func runSuperviseChild() int {
	lp := filepath.Join(mustConfigDir(), "openpair.log")
	report := childReporter()
	defer report(startReport{OK: false, Label: "OpenPair", Msg: "supervisor exited before becoming ready", Fix: "Logs: " + lp})

	cfg, err := config.Load()
	if err != nil {
		report(startReport{OK: false, Label: "Config", Msg: "could not read config", Fix: err.Error()})
		return 1
	}
	return supervise(cfg, report)
}

func supervise(cfg config.Config, report func(startReport)) int {
	fail := func(label, msg, fix string) int {
		report(startReport{OK: false, Label: label, Msg: msg, Fix: fix})
		return 1
	}

	hasConfig, configText, err := tailscale.HasExistingConfig()
	if err != nil {
		return fail("Tailscale", "could not check serve status", err.Error())
	}
	if hasConfig {
		return fail("Tailscale", "existing serve config detected: "+firstLine(configText),
			"openpair will not overwrite it (and never runs 'tailscale serve reset').\nCheck: tailscale serve status")
	}

	_, logFile, err := openLogFile()
	if err != nil {
		return fail("Logs", "could not open log file", err.Error())
	}
	defer logFile.Close()
	logPath := filepath.Join(mustConfigDir(), "openpair.log")

	pidPath, _ := config.PIDPath()
	defer removeFileIfPID(pidPath, os.Getpid())

	// Start Tailscale serve first so Tailscale prerequisites fail fast before Caddy starts.
	tsCmd, tsOut := tailscale.ServeCommandCapture(cfg.OpenCodePort, logFile)
	if err := tsCmd.Start(); err != nil {
		return fail("Tailscale", "could not start tailscale serve", err.Error())
	}
	tsDone := make(chan error, 1)
	go func() { tsDone <- tsCmd.Wait() }()
	tsExited := false

	deadline := time.Now().Add(6 * time.Second)
	tsReady := false
	for !tsReady {
		select {
		case <-tsDone:
			tsExited = true
			msg, fix := tsFailureReason(tsOut.String(), logPath)
			_ = tailscale.Clear(cfg.OpenCodePort)
			return fail("Tailscale", msg, fix)
		default:
		}

		out := tsOut.String()
		if tailscale.LooksLikeServeNotEnabled(out) || tailscale.LooksLikeOperatorDenied(out) {
			msg, fix := tsFailureReason(out, logPath)
			stopTailscale(tsCmd, tsDone, &tsExited)
			_ = tailscale.Clear(cfg.OpenCodePort)
			return fail("Tailscale", msg, fix)
		}
		if _, serving, serr := tailscale.ServeHost(cfg.OpenCodePort); serr == nil && serving {
			tsReady = true
			break
		}
		if time.Now().After(deadline) {
			msg, fix := tsFailureReason(out, logPath)
			if out == "" {
				msg = "serve did not become ready in time"
			}
			stopTailscale(tsCmd, tsDone, &tsExited)
			_ = tailscale.Clear(cfg.OpenCodePort)
			return fail("Tailscale", msg, fix)
		}
		time.Sleep(100 * time.Millisecond)
	}

	caddyOut := &lockedBuffer{}
	caddyWriter := io.MultiWriter(logFile, caddyOut)
	caddyCmd := caddy.Command(cfg.Caddyfile, cfg.LanIP)
	caddyCmd.Stdout = caddyWriter
	caddyCmd.Stderr = caddyWriter
	if err := caddyCmd.Start(); err != nil {
		stopTailscale(tsCmd, tsDone, &tsExited)
		_ = tailscale.Clear(cfg.OpenCodePort)
		return fail("Caddy", "could not start caddy", err.Error())
	}
	caddyDone := make(chan error, 1)
	go func() { caddyDone <- caddyCmd.Wait() }()
	caddyExited := false

	caddyAddr := net.JoinHostPort(cfg.LanIP, strconv.Itoa(cfg.LanPort))
	caddyDeadline := time.Now().Add(8 * time.Second)
	caddyReady := false
	for !caddyReady {
		select {
		case err := <-caddyDone:
			caddyExited = true
			msg, fix := caddyFailureReason(caddyOut.String(), cfg, logPath)
			if msg == "" && err != nil {
				msg = err.Error()
			}
			stopTailscale(tsCmd, tsDone, &tsExited)
			_ = tailscale.Clear(cfg.OpenCodePort)
			return fail("Caddy", msg, fix)
		default:
		}
		if tcpReachable(caddyAddr) {
			caddyReady = true
			break
		}
		if time.Now().After(caddyDeadline) {
			msg, fix := caddyFailureReason(caddyOut.String(), cfg, logPath)
			if msg == "" {
				msg = "not listening on " + caddyAddr
			}
			stopCaddy(caddyCmd, caddyDone, &caddyExited)
			stopTailscale(tsCmd, tsDone, &tsExited)
			_ = tailscale.Clear(cfg.OpenCodePort)
			return fail("Caddy", msg, fix)
		}
		time.Sleep(150 * time.Millisecond)
	}

	// Ready: hand control back to `openpair up` (which exits immediately).
	report(startReport{OK: true})

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case <-sigCh:
	case <-caddyDone:
		caddyExited = true
	case <-tsDone:
		tsExited = true
	}

	stopCaddy(caddyCmd, caddyDone, &caddyExited)
	stopTailscale(tsCmd, tsDone, &tsExited)
	_ = tailscale.Clear(cfg.OpenCodePort)
	fmt.Fprintln(logFile, "supervisor stopped cleanly")
	return 0
}

func mustConfigDir() string {
	d, _ := config.Dir()
	return d
}

func tsFailureReason(out, logPath string) (string, string) {
	if tailscale.LooksLikeServeNotEnabled(out) {
		url := tailscale.ExtractServeEnableURL(out)
		if url == "" {
			if info, err := tailscale.SelfStatus(); err == nil {
				url = tailscale.ServeEnableURL(info.ID)
			} else {
				url = tailscale.ServeEnableURL("")
			}
		}
		return "Serve not enabled. Enable it: " + url, ""
	}
	if tailscale.LooksLikeOperatorDenied(out) {
		return "serve permission denied for this user", "Run once: sudo tailscale set --operator=$USER"
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return firstLine(line), "Logs: " + logPath
		}
	}
	return "tailscale serve failed", "Logs: " + logPath
}

func stopTailscale(cmd *exec.Cmd, done <-chan error, exited *bool) {
	if exited != nil && *exited {
		return
	}
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(os.Interrupt)
	if waitChan(done, 3*time.Second) {
		if exited != nil {
			*exited = true
		}
		return
	}
	_ = cmd.Process.Kill()
	_ = waitChan(done, 2*time.Second)
	if exited != nil {
		*exited = true
	}
}

func stopCaddy(cmd *exec.Cmd, done <-chan error, exited *bool) {
	if exited != nil && *exited {
		return
	}
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if waitChan(done, 3*time.Second) {
		if exited != nil {
			*exited = true
		}
		return
	}
	_ = cmd.Process.Kill()
	_ = waitChan(done, 2*time.Second)
	if exited != nil {
		*exited = true
	}
}

func waitChan(ch <-chan error, timeout time.Duration) bool {
	select {
	case <-ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

func tcpReachable(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func waitTCPClosed(addr string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !tcpReachable(addr) {
			return true
		}
		if time.Now().After(deadline) {
			return !tcpReachable(addr)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// killOrphans stops leftover openpair-managed Caddy / tailscale serve processes
// (only exact matches; never foreign servers).
func killOrphans(cfg config.Config) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	self := os.Getpid()
	caddyfile := cfg.Caddyfile
	portArg := strconv.Itoa(cfg.OpenCodePort)
	type victim struct {
		pid     int
		isCaddy bool
	}
	var victims []victim
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || len(data) == 0 {
			continue
		}
		cmdline := strings.ReplaceAll(string(data), "\x00", " ")
		isOurCaddy := caddyfile != "" && strings.Contains(cmdline, "caddy") && strings.Contains(cmdline, caddyfile)
		isOurTS := strings.Contains(cmdline, "tailscale") && strings.Contains(cmdline, "serve") &&
			strings.Contains(cmdline, "--yes") && strings.HasSuffix(strings.TrimSpace(cmdline), portArg)
		if isOurCaddy {
			victims = append(victims, victim{pid: pid, isCaddy: true})
		} else if isOurTS {
			victims = append(victims, victim{pid: pid})
		}
	}
	for _, v := range victims {
		if proc, err := os.FindProcess(v.pid); err == nil {
			if v.isCaddy {
				_ = proc.Signal(syscall.SIGTERM)
			} else {
				_ = proc.Signal(os.Interrupt)
			}
		}
	}
	for _, v := range victims {
		if !waitPIDGone(v.pid, 1500*time.Millisecond) {
			if proc, err := os.FindProcess(v.pid); err == nil {
				_ = proc.Signal(syscall.SIGKILL)
				_ = waitPIDGone(v.pid, 500*time.Millisecond)
			}
		}
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len() > 256*1024 {
		b.buf.Reset()
	}
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func caddyFailureReason(out string, cfg config.Config, logPath string) (string, string) {
	lastErr := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var entry struct {
			Level string `json:"level"`
			Msg   string `json:"msg"`
		}
		if json.Unmarshal([]byte(line), &entry) == nil && strings.EqualFold(entry.Level, "error") && entry.Msg != "" {
			lastErr = entry.Msg
		}
	}

	lower := strings.ToLower(lastErr)
	portStr := strconv.Itoa(cfg.LanPort)
	switch {
	case strings.Contains(lower, "cannot assign requested address"):
		return "cannot bind " + cfg.LanIP + " (address not available)",
			"LAN IP " + cfg.LanIP + " was not assigned when Caddy started (Wi-Fi/DHCP dropped).\nRerun: openpair up\nLogs: " + logPath
	case strings.Contains(lower, "address already in use"):
		return "port " + portStr + " already in use on " + cfg.LanIP,
			"Stop whatever is using " + cfg.LanIP + ":" + portStr + ", then rerun: openpair up\nLogs: " + logPath
	}
	if lastErr != "" {
		return firstLine(lastErr), "Logs: " + logPath
	}
	return "", "Logs: " + logPath
}
