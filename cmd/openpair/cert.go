package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dmyle/openpair/internal/config"
	"github.com/dmyle/openpair/internal/supervisor"
	qrcode "github.com/skip2/go-qrcode"
	"github.com/urfave/cli/v2"
)

func certCommand() *cli.Command {
	return &cli.Command{
		Name:  "cert",
		Usage: "Install the LAN certificate on your phone",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "out", Usage: "Write CA cert to this file and exit"},
			&cli.StringFlag{Name: "listen", Value: ":8444", Usage: "Port or address for cert download page (binds LAN IP by default)"},
			&cli.DurationFlag{Name: "timeout", Value: 5 * time.Minute, Usage: "Auto-stop timer for background cert server"},
			&cli.StringFlag{Name: "lan-ip", Usage: "LAN IPv4 address for QR/download URL (auto-detected if empty)"},
			&cli.BoolFlag{Name: "no-qr", Usage: "Do not render terminal QR, just print URL"},
		},
		Action: func(c *cli.Context) error {
			return exitCode(runCert(c.String("out"), c.String("listen"), c.String("lan-ip"), c.Bool("no-qr"), c.Duration("timeout")))
		},
	}
}

func certServeCommand() *cli.Command {
	return &cli.Command{
		Name:   "__cert-serve",
		Hidden: true,
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "listen", Value: ":8444"},
			&cli.StringFlag{Name: "lan-ip"},
			&cli.DurationFlag{Name: "timeout", Value: 5 * time.Minute},
		},
		Action: func(c *cli.Context) error {
			return exitCode(runCertChild(c.String("listen"), c.String("lan-ip"), c.Duration("timeout")))
		},
	}
}

//go:embed cert.html
var certPageTemplate string

func caddyCAPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "caddy", "pki", "authorities", "local", "root.crt")
}

func certFingerprint(pemData []byte) (string, error) {
	block, _ := pem.Decode(pemData)
	if block == nil {
		return "", fmt.Errorf("no PEM block found in CA file")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(cert.Raw)
	parts := make([]string, 0, len(sum))
	for _, b := range sum {
		parts = append(parts, fmt.Sprintf("%02X", b))
	}
	return strings.Join(parts, ":"), nil
}

type certState struct {
	PID        int       `json:"pid"`
	URL        string    `json:"url"`
	StartedAt  time.Time `json:"started_at"`
	TimeoutSec int64     `json:"timeout_sec"`
}

func (st certState) URLHostPort() string {
	u := strings.TrimPrefix(st.URL, "http://")
	return strings.TrimSuffix(u, "/")
}

func certStatePath() string {
	dir, err := config.StateDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "cert.json")
}

func qrcodeEncode(text string) ([]byte, error) {
	return qrcode.Encode(text, qrcode.Medium, 256)
}

// certAddr turns a --listen value into a host:port bound to the LAN IP.
// Wildcard/empty hosts (:8444, 0.0.0.0:8444, [::]:8444) become <LAN IP>:port.
func certAddr(lanIP, listen string) (string, error) {
	l := strings.TrimSpace(listen)
	if l == "" {
		l = ":8444"
	}
	host, port, err := net.SplitHostPort(l)
	if err != nil {
		if strings.HasPrefix(l, ":") {
			host, port = "", strings.TrimPrefix(l, ":")
		} else if n, nerr := strconv.Atoi(l); nerr == nil {
			host, port = "", strconv.Itoa(n)
		} else {
			return "", fmt.Errorf("invalid --listen %q (use :8444 or IP:8444)", listen)
		}
	}
	if port == "" {
		return "", fmt.Errorf("invalid --listen %q: missing port", listen)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = strings.TrimSpace(lanIP)
	}
	if host == "" {
		return "", fmt.Errorf("no LAN IP to bind (pass --lan-ip)")
	}
	return net.JoinHostPort(host, port), nil
}

func certHTTPHandler(pageURL string, certData []byte, fingerprint string) http.Handler {
	qrPNG, qrErr := qrcodeEncode(pageURL)
	page := certPageHTML(pageURL, fingerprint)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	})
	mux.HandleFunc("/caddy-local-ca.crt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", "attachment; filename=\"caddy-local-ca.crt\"")
		_, _ = w.Write(certData)
	})
	mux.HandleFunc("/qr.png", func(w http.ResponseWriter, r *http.Request) {
		if qrErr != nil {
			http.Error(w, "qr unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(qrPNG)
	})
	return mux
}

func probeCertServer(addr string) bool {
	transport := &http.Transport{Proxy: nil} // ignore HTTP_PROXY env for local check
	client := &http.Client{Transport: transport, Timeout: 800 * time.Millisecond}
	resp, err := client.Get("http://" + addr + "/")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	buf := new(bytes.Buffer)
	_, _ = buf.ReadFrom(io.LimitReader(resp.Body, 32*1024))
	body := buf.String()
	return strings.Contains(body, "caddy-local-ca.crt") && strings.Contains(body, "openpair")
}

func runCert(outPath string, listen string, lanIPFlag string, noQR bool, timeout time.Duration) int {
	src := caddyCAPath()
	info, err := os.Stat(src)
	if err != nil || info.IsDir() {
		printFail("Caddy CA", "not found yet", "Run `openpair up` once so Caddy generates its CA, then run: openpair cert")
		return 1
	}
	data, err := os.ReadFile(src)
	if err != nil {
		printFail("Caddy CA", "could not read CA cert", err.Error())
		return 1
	}
	fingerprint, err := certFingerprint(data)
	if err != nil {
		printFail("Caddy CA", "could not parse CA cert", err.Error())
		return 1
	}

	if strings.TrimSpace(outPath) != "" {
		dst := outPath
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			printFail("Caddy CA", "could not create output dir", err.Error())
			return 1
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			printFail("Caddy CA", "could not write CA file", err.Error())
			return 1
		}
		printOK("Caddy CA", "exported to "+dst)
		fmt.Println("Fingerprint:", fingerprint)
		fmt.Println("Install/trust this CA on your phone once (Android user CA or iOS profile).")
		return 0
	}

	ip, err := resolveLanIP(lanIPFlag)
	if err != nil {
		printFail("Network", err.Error(), "Connect to Wi-Fi/LAN or pass --lan-ip <LAN IPv4>.")
		return 1
	}
	addr, err := certAddr(ip, listen)
	if err != nil {
		printFail("Cert server", err.Error(), "Use --listen :8444 or --listen <LAN IP>:8444.")
		return 1
	}
	pageURL := "http://" + addr + "/"

	// 1) Reuse an already-running managed cert server from state file.
	sp := certStatePath()
	if sp != "" {
		if raw, rerr := os.ReadFile(sp); rerr == nil {
			var st certState
			if json.Unmarshal(raw, &st) == nil && st.PID > 0 && supervisor.IsManagedProcess(st.PID, "__cert-serve") {
				if probeCertServer(st.URLHostPort()) {
					rem := time.Duration(st.TimeoutSec)*time.Second - time.Since(st.StartedAt)
					printCertInfo(st.URL, fingerprint, rem, noQR, true)
					return 0
				}
				// Stale/unreachable managed server: stop it before starting a new one.
				if proc, perr := os.FindProcess(st.PID); perr == nil {
					_ = proc.Signal(syscall.SIGTERM)
					if !supervisor.WaitPIDGone(st.PID, 2*time.Second) {
						_ = proc.Signal(syscall.SIGKILL)
						_ = supervisor.WaitPIDGone(st.PID, time.Second)
					}
				}
			}
		}
		_ = os.Remove(sp)
	}

	// 2) Reuse an openpair cert server already listening on this address.
	if probeCertServer(addr) {
		printCertInfo(pageURL, fingerprint, 0, noQR, true)
		return 0
	}
	if supervisor.TCPReachable(addr) {
		printFail("Cert server", "address "+addr+" is already in use", "Pick another port: openpair cert --listen :8445")
		return 1
	}

	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	logPath, logFile, err := supervisor.OpenLogFile()
	if err != nil {
		printFail("Logs", "could not open log file", err.Error())
		return 1
	}
	defer logFile.Close()

	cmd, readyR, err := supervisor.SpawnDetached(logFile, "__cert-serve",
		"--listen", addr, "--lan-ip", ip, "--timeout", timeout.String())
	if err != nil {
		printFail("Cert server", "could not start background server", err.Error())
		return 1
	}

	rep, err := supervisor.WaitStartReport(readyR, 6*time.Second)
	if err != nil {
		_ = cmd.Process.Kill()
		printFail("Cert server", "failed to start in time", "Logs: "+logPath)
		return 1
	}
	if !rep.OK {
		printFail(rep.Label, rep.Msg, rep.Fix)
		return 1
	}

	printCertInfo(pageURL, fingerprint, timeout, noQR, false)
	return 0
}

func printCertInfo(pageURL, fingerprint string, rem time.Duration, noQR, reused bool) {
	if reused {
		printOK("Cert server", "already running")
	} else {
		printOK("Cert server", "running in background")
	}
	if !noQR {
		fmt.Println("Scan with your phone camera (same Wi-Fi):")
		printTerminalQR(pageURL)
	}
	fmt.Println(pageURL)
	fmt.Println()
	fmt.Println("Check the fingerprint matches:", fingerprint)
	if rem > 0 {
		fmt.Println("Closes in ~" + fmtDurationShort(rem) + ".")
	}
}

func fmtDurationShort(d time.Duration) string {
	if d < time.Minute {
		s := int(d.Seconds())
		if s < 1 {
			s = 1
		}
		return fmt.Sprintf("%ds", s)
	}
	return fmt.Sprintf("%dm", int(d.Round(time.Minute)/time.Minute))
}

func runCertChild(listen string, lanIPFlag string, timeout time.Duration) int {
	report := supervisor.Reporter()
	defer report(supervisor.Report{OK: false, Label: "Cert server", Msg: "exited before becoming ready", Fix: "Logs: " + filepath.Join(supervisor.MustConfigDir(), "openpair.log")})

	data, err := os.ReadFile(caddyCAPath())
	if err != nil {
		report(supervisor.Report{OK: false, Label: "Caddy CA", Msg: "could not read CA cert", Fix: err.Error()})
		return 1
	}
	fingerprint, err := certFingerprint(data)
	if err != nil {
		report(supervisor.Report{OK: false, Label: "Caddy CA", Msg: "could not parse CA cert", Fix: err.Error()})
		return 1
	}
	ip, err := resolveLanIP(lanIPFlag)
	if err != nil {
		report(supervisor.Report{OK: false, Label: "Network", Msg: "could not detect LAN IP", Fix: err.Error()})
		return 1
	}
	addr, err := certAddr(ip, listen)
	if err != nil {
		report(supervisor.Report{OK: false, Label: "Cert server", Msg: err.Error(), Fix: "Use --listen :8444"})
		return 1
	}
	pageURL := "http://" + addr + "/"

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		report(supervisor.Report{OK: false, Label: "Cert server", Msg: "could not listen on " + addr, Fix: err.Error() + "\nTry another port: openpair cert --listen :8445"})
		return 1
	}

	// Clean up state file on exit (only if it points to us).
	defer func() {
		if sp := certStatePath(); sp != "" {
			if raw, rerr := os.ReadFile(sp); rerr == nil {
				var st certState
				if json.Unmarshal(raw, &st) == nil && st.PID == os.Getpid() {
					_ = os.Remove(sp)
				}
			}
		}
	}()

	if sp := certStatePath(); sp != "" {
		_ = os.MkdirAll(filepath.Dir(sp), 0o700)
		st := certState{PID: os.Getpid(), URL: pageURL, StartedAt: time.Now(), TimeoutSec: int64(timeout.Seconds())}
		if raw, merr := json.Marshal(st); merr == nil {
			_ = os.WriteFile(sp, raw, 0o600)
		}
	}

	srv := &http.Server{
		Handler:           certHTTPHandler(pageURL, data, fingerprint),
		ReadHeaderTimeout: 5 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	report(supervisor.Report{OK: true})

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-timer.C:
	case <-sigCh:
	case err := <-serveErr:
		if err != nil && err != http.ErrServerClosed {
			return 1
		}
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = srv.Shutdown(ctx)
	cancel()
	return 0
}

// stopCertServer stops the managed background cert server (if running) and verifies it is gone.
func stopCertServer() (addr string, wasRunning bool, err error) {
	sp := certStatePath()
	if sp == "" {
		return "", false, nil
	}
	raw, rerr := os.ReadFile(sp)
	if rerr != nil {
		return "", false, nil
	}
	var st certState
	if json.Unmarshal(raw, &st) != nil {
		_ = os.Remove(sp)
		return "", false, nil
	}
	addr = st.URLHostPort()
	if st.PID > 0 && supervisor.IsManagedProcess(st.PID, "__cert-serve") {
		wasRunning = true
		if proc, e := os.FindProcess(st.PID); e == nil {
			_ = proc.Signal(syscall.SIGTERM)
			if !supervisor.WaitPIDGone(st.PID, 2*time.Second) {
				_ = proc.Signal(syscall.SIGKILL)
				_ = supervisor.WaitPIDGone(st.PID, time.Second)
			}
		}
	}
	_ = os.Remove(sp)
	if wasRunning && addr != "" && !supervisor.WaitTCPClosed(addr, 2*time.Second) {
		return addr, true, fmt.Errorf("still listening on %s", addr)
	}
	return addr, wasRunning, nil
}

func certPageHTML(pageURL, fingerprint string) string {
	data := struct {
		URL         string
		Fingerprint string
	}{URL: pageURL, Fingerprint: fingerprint}
	t, err := template.New("cert").Parse(certPageTemplate)
	if err != nil {
		return "<html><body><h1>openpair</h1><p><a href=\"/caddy-local-ca.crt\">Download CA certificate</a></p><p>" +
			template.HTMLEscapeString(fingerprint) + "</p></body></html>"
	}
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "<html><body><h1>openpair</h1><p><a href=\"/caddy-local-ca.crt\">Download CA certificate</a></p></body></html>"
	}
	return b.String()
}
