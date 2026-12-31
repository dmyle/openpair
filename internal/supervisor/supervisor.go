// Package supervisor runs and supervises the background openpair processes.
package supervisor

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

// Error carries a label, message and fix from the supervisor to the CLI.
type Error struct {
	Label string
	Msg   string
	Fix   string
}

func (e *Error) Error() string { return e.Label + ": " + e.Msg }

// Report is the readiness report sent from a background child to its parent.
type Report struct {
	OK    bool   `json:"ok"`
	Label string `json:"label,omitempty"`
	Msg   string `json:"msg,omitempty"`
	Fix   string `json:"fix,omitempty"`
}

// SpawnDetached starts a new-session background copy of this binary with stdout/stderr to logFile
// and a readiness pipe connected to the child's fd 3.
func SpawnDetached(logFile *os.File, args ...string) (*exec.Cmd, *os.File, error) {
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

// Reporter returns a function that writes one readiness report over fd 3.
func Reporter() func(Report) {
	f := os.NewFile(3, "ready-pipe")
	used := false
	return func(rep Report) {
		if used || f == nil {
			return
		}
		used = true
		_ = json.NewEncoder(f).Encode(rep)
		_ = f.Close()
	}
}

// WaitStartReport reads one readiness report from the child's fd 3 pipe.
func WaitStartReport(r *os.File, timeout time.Duration) (Report, error) {
	type res struct {
		rep Report
		err error
	}
	ch := make(chan res, 1)
	go func() {
		var rep Report
		err := json.NewDecoder(r).Decode(&rep)
		_ = r.Close()
		ch <- res{rep, err}
	}()
	select {
	case out := <-ch:
		return out.rep, out.err
	case <-time.After(timeout):
		_ = r.Close()
		return Report{}, fmt.Errorf("timed out waiting for readiness")
	}
}

// OpenLogFile opens (and appends to) the shared openpair log file.
func OpenLogFile() (string, *os.File, error) {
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

// IsManagedProcess reports whether pid is alive and matches marker.
func IsManagedProcess(pid int, marker string) bool {
	if !procAlive(pid) {
		return false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return false
	}
	return strings.Contains(string(data), marker)
}

// ReadManagedPID returns the PID from path only if it is a managed process.
func ReadManagedPID(path, marker string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if !IsManagedProcess(pid, marker) {
		return 0
	}
	return pid
}

// WritePIDFile writes pid to path in the state dir.
func WritePIDFile(path string, pid int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), 0o600)
}

// RemoveFileIfPID removes path only if it still points at pid.
func RemoveFileIfPID(path string, pid int) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	cur, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if cur == pid {
		_ = os.Remove(path)
	}
}

// WaitPIDGone waits until pid is gone or timeout expires.
func WaitPIDGone(pid int, timeout time.Duration) bool {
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

// StopSupervisor sends SIGTERM, then SIGKILL if it does not exit in time.
func StopSupervisor(pid int, timeout time.Duration) {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = proc.Signal(syscall.SIGTERM)
	if !WaitPIDGone(pid, timeout) {
		_ = proc.Signal(syscall.SIGKILL)
		_ = WaitPIDGone(pid, time.Second)
	}
}

// MustConfigDir returns the config dir, or "" on error.
func MustConfigDir() string {
	d, _ := config.Dir()
	return d
}

// ProcessStartTime returns when a Linux process started, if that can be determined.
func ProcessStartTime(pid int) (time.Time, bool) {
	if pid <= 0 {
		return time.Time{}, false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return time.Time{}, false
	}
	// comm may contain spaces or parentheses, so parse the fields after the final ')'.
	idx := strings.LastIndex(string(data), ")")
	if idx < 0 || idx+2 > len(data) {
		return time.Time{}, false
	}
	fields := strings.Fields(string(data[idx+2:]))
	// After comm, field 0 is state and field 19 is starttime (field 22 in proc(5)).
	if len(fields) < 20 {
		return time.Time{}, false
	}
	ticks, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	boot := bootTime()
	if boot.IsZero() {
		return time.Time{}, false
	}
	start := boot.Add(time.Duration(float64(ticks) / 100 * float64(time.Second)))
	return start, true
}

func bootTime() time.Time {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "btime ") {
			continue
		}
		seconds, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "btime ")), 10, 64)
		if err != nil {
			return time.Time{}
		}
		return time.Unix(seconds, 0)
	}
	return time.Time{}
}

// RunSuperviseChild runs the supervisor child process and reports readiness over fd 3.
func RunSuperviseChild() error {
	lp := filepath.Join(MustConfigDir(), "openpair.log")
	report := Reporter()
	defer report(Report{OK: false, Label: "OpenPair", Msg: "supervisor exited before becoming ready", Fix: "Logs: " + lp})

	cfg, err := config.Load()
	if err != nil {
		report(Report{OK: false, Label: "Config", Msg: "could not read config", Fix: err.Error()})
		return &Error{Label: "Config", Msg: "could not read config", Fix: err.Error()}
	}
	return supervise(cfg, report)
}

func supervise(cfg config.Config, report func(Report)) *Error {
	fail := func(label, msg, fix string) *Error {
		report(Report{OK: false, Label: label, Msg: msg, Fix: fix})
		return &Error{Label: label, Msg: msg, Fix: fix}
	}

	hasConfig, configText, err := tailscale.HasExistingConfig()
	if err != nil {
		return fail("Tailscale", "could not check serve status", err.Error())
	}
	if hasConfig {
		return fail("Tailscale", "existing serve config detected: "+firstLine(configText),
			"openpair will not overwrite it (and never runs 'tailscale serve reset').\nCheck: tailscale serve status")
	}

	_, logFile, err := OpenLogFile()
	if err != nil {
		return fail("Logs", "could not open log file", err.Error())
	}
	defer logFile.Close()
	logPath := filepath.Join(MustConfigDir(), "openpair.log")

	pidPath, _ := config.PIDPath()
	defer RemoveFileIfPID(pidPath, os.Getpid())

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

	var caddyCmd *exec.Cmd
	var caddyDone chan error
	var caddyExited *bool
	if cfg.LanEnabled {
		p, cerr := startCaddy(cfg, logFile, logPath)
		if cerr != nil {
			stopTailscale(tsCmd, tsDone, &tsExited)
			_ = tailscale.Clear(cfg.OpenCodePort)
			return fail(cerr.Label, cerr.Msg, cerr.Fix)
		}
		caddyCmd = p.cmd
		caddyDone = p.done
		caddyExited = &p.exited
	}

	// Ready: hand control back to `openpair up` (which exits immediately).
	report(Report{OK: true})

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case <-sigCh:
	case <-caddyDone:
		if caddyExited != nil {
			*caddyExited = true
		}
	case <-tsDone:
		tsExited = true
	}

	stopCaddy(caddyCmd, caddyDone, caddyExited)
	stopTailscale(tsCmd, tsDone, &tsExited)
	_ = tailscale.Clear(cfg.OpenCodePort)
	fmt.Fprintln(logFile, "supervisor stopped cleanly")
	return nil
}

type caddyProc struct {
	cmd    *exec.Cmd
	done   chan error
	exited bool
}

func startCaddy(cfg config.Config, logFile *os.File, logPath string) (*caddyProc, *Error) {
	out := &lockedBuffer{}
	writer := io.MultiWriter(logFile, out)
	cmd := caddy.Command(cfg.Caddyfile, cfg.LanIP)
	cmd.Stdout = writer
	cmd.Stderr = writer
	if err := cmd.Start(); err != nil {
		return nil, &Error{Label: "Caddy", Msg: "could not start caddy", Fix: err.Error()}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	p := &caddyProc{cmd: cmd, done: done}

	addr := net.JoinHostPort(cfg.LanIP, strconv.Itoa(cfg.LanPort))
	deadline := time.Now().Add(8 * time.Second)
	for {
		select {
		case err := <-done:
			p.exited = true
			msg, fix := caddyFailureReason(out.String(), cfg, logPath)
			if msg == "" && err != nil {
				msg = err.Error()
			}
			return nil, &Error{Label: "Caddy", Msg: msg, Fix: fix}
		default:
		}
		if TCPReachable(addr) {
			return p, nil
		}
		if time.Now().After(deadline) {
			msg, fix := caddyFailureReason(out.String(), cfg, logPath)
			if msg == "" {
				msg = "not listening on " + addr
			}
			stopCaddy(cmd, done, &p.exited)
			return nil, &Error{Label: "Caddy", Msg: msg, Fix: fix}
		}
		time.Sleep(150 * time.Millisecond)
	}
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

// TCPReachable dials addr once with a short timeout.
func TCPReachable(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// WaitTCPClosed waits until addr stops accepting connections.
func WaitTCPClosed(addr string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !TCPReachable(addr) {
			return true
		}
		if time.Now().After(deadline) {
			return !TCPReachable(addr)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// KillOrphans stops leftover openpair-managed Caddy / tailscale serve processes
// (only exact matches; never foreign servers).
func KillOrphans(cfg config.Config) {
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
		if !WaitPIDGone(v.pid, 1500*time.Millisecond) {
			if proc, err := os.FindProcess(v.pid); err == nil {
				_ = proc.Signal(syscall.SIGKILL)
				_ = WaitPIDGone(v.pid, 500*time.Millisecond)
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

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return strings.TrimSpace(s)
}
