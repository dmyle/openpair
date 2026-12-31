package tailscale

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"sync"
	"time"
)

func LookPath() (string, error) {
	path, err := exec.LookPath("tailscale")
	if err != nil {
		return "", fmt.Errorf("tailscale not found in PATH: %w", err)
	}
	return path, nil
}

func Status() (string, error) {
	cmd := exec.Command("tailscale", "serve", "status")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

func HasExistingConfig() (bool, string, error) {
	targets, err := ServeTargets()
	if err != nil {
		return false, "", err
	}
	if len(targets) == 0 {
		return false, "", nil
	}
	lines := make([]string, 0, len(targets))
	for _, t := range targets {
		lines = append(lines, fmt.Sprintf("https://%s:%s -> %s", t.Host, t.Port, t.Proxy))
	}
	return true, strings.Join(lines, "\n"), nil
}

// SafeBuffer collects subprocess output for inspection without racing with the writer goroutine.
type SafeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *SafeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// Cap retained output to 256 KiB to bound memory on long runs.
	if b.buf.Len() > 256*1024 {
		b.buf.Reset()
	}
	return b.buf.Write(p)
}

func (b *SafeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func ServeCommandCapture(port int, logOut io.Writer) (*exec.Cmd, *SafeBuffer) {
	// Foreground (no --bg). Maps https://<magicdns>/ -> http://127.0.0.1:<port>
	cmd := exec.Command("tailscale", "serve", "--yes", fmt.Sprintf("%d", port))
	out := &SafeBuffer{}
	if logOut != nil {
		w := io.MultiWriter(logOut, out)
		cmd.Stdout = w
		cmd.Stderr = w
	} else {
		cmd.Stdout = out
		cmd.Stderr = out
	}
	cmd.Stdin = os.Stdin
	return cmd, out
}

func LooksLikeServeNotEnabled(output string) bool {
	return strings.Contains(strings.ToLower(output), "serve is not enabled on your tailnet")
}

func LooksLikeOperatorDenied(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "serve config denied") || strings.Contains(lower, "use 'sudo tailscale")
}

type tsServeEntry struct {
	TCP map[string]struct {
		HTTPS bool `json:"HTTPS"`
	} `json:"TCP"`
	Web map[string]struct {
		Handlers map[string]struct {
			Proxy string `json:"Proxy"`
		} `json:"Handlers"`
	} `json:"Web"`
}

type ServeTarget struct {
	Host  string
	Port  string
	Proxy string
	HTTPS bool
}

// ServeTargets lists the https/web proxy targets configured in `tailscale serve status --json`.
func ServeTargets() ([]ServeTarget, error) {
	out, err := exec.Command("tailscale", "serve", "status", "--json").Output()
	if err != nil {
		return nil, fmt.Errorf("tailscale serve status --json: %w", err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(out, &top); err != nil {
		return nil, fmt.Errorf("parse tailscale serve status: %w", err)
	}
	var targets []ServeTarget
	for _, raw := range top {
		var byID map[string]tsServeEntry
		if err := json.Unmarshal(raw, &byID); err != nil {
			continue
		}
		for _, entry := range byID {
			for hostKey, web := range entry.Web {
				host, port := hostKey, ""
				if h, p, err := net.SplitHostPort(hostKey); err == nil {
					host, port = h, p
				} else if i := strings.LastIndex(hostKey, ":"); i > 0 {
					host, port = hostKey[:i], hostKey[i+1:]
				}
				https := false
				if tcp, ok := entry.TCP[port]; ok {
					https = tcp.HTTPS
				}
				for _, h := range web.Handlers {
					targets = append(targets, ServeTarget{Host: host, Port: port, Proxy: h.Proxy, HTTPS: https})
				}
			}
		}
	}
	return targets, nil
}

func proxyMatches(proxy string, port int) bool {
	p := strings.TrimSuffix(strings.TrimSpace(proxy), "/")
	return p == fmt.Sprintf("http://127.0.0.1:%d", port) || p == fmt.Sprintf("http://localhost:%d", port)
}

// ServeHost reports whether https:443 proxies to our OpenCode port and returns its hostname.
func ServeHost(port int) (string, bool, error) {
	targets, err := ServeTargets()
	if err != nil {
		return "", false, err
	}
	for _, t := range targets {
		if t.Port == "443" && t.HTTPS && proxyMatches(t.Proxy, port) {
			return t.Host, true, nil
		}
	}
	return "", false, nil
}

func Clear(port int) error {
	// Clear only the https serve mapping openpair created. Do not use `serve reset`.
	// Refuse to touch a https:443 config that doesn't point at our OpenCode port.
	targets, err := ServeTargets()
	if err != nil {
		return err
	}
	has443 := false
	allOurs := true
	for _, t := range targets {
		if t.Port != "443" {
			continue
		}
		has443 = true
		if !proxyMatches(t.Proxy, port) {
			allOurs = false
		}
	}
	if !has443 {
		return nil
	}
	if !allOurs {
		return fmt.Errorf("https:443 serve config isn't openpair's (left untouched)")
	}
	// Bounded with a timeout so `down`/cleanup never hangs on a stuck tailscaled.
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tailscale", "serve", "--https=443", "off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "handler does not exist") || strings.Contains(lower, "no serve config") || strings.Contains(lower, "not found") {
			return nil
		}
		if msg == "" {
			return err
		}
		return fmt.Errorf("%s: %w", msg, err)
	}
	if _, serving, verr := ServeHost(port); verr == nil && serving {
		return fmt.Errorf("serve still active after off")
	}
	return nil
}

type tsStatus struct {
	BackendState string `json:"BackendState"`
	Self         struct {
		ID      string         `json:"ID"`
		DNSName string         `json:"DNSName"`
		Online  bool           `json:"Online"`
		CapMap  map[string]any `json:"CapMap"`
	} `json:"Self"`
}

type SelfInfo struct {
	ID           string
	DNSName      string
	Online       bool
	BackendState string
	ServeCapable bool
}

func SelfStatus() (SelfInfo, error) {
	out, err := exec.Command("tailscale", "status", "--json").Output()
	if err != nil {
		return SelfInfo{}, err
	}
	var st tsStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return SelfInfo{}, err
	}
	name := strings.TrimSuffix(strings.TrimSpace(st.Self.DNSName), ".")
	if name == "" {
		return SelfInfo{}, fmt.Errorf("tailscale DNS name not found (is tailscale logged in?)")
	}
	_, serveCap := st.Self.CapMap["https"]
	return SelfInfo{
		ID:           st.Self.ID,
		DNSName:      name,
		Online:       st.Self.Online,
		BackendState: st.BackendState,
		ServeCapable: serveCap,
	}, nil
}

func DNSName() (string, error) {
	info, err := SelfStatus()
	return info.DNSName, err
}

// OperatorConfigured reports whether the current user may run `tailscale serve` without sudo.
func OperatorConfigured() bool {
	if os.Geteuid() == 0 {
		return true
	}
	out, err := exec.Command("tailscale", "debug", "prefs").Output()
	if err != nil {
		return false
	}
	var prefs struct {
		OperatorUser string
	}
	if err := json.Unmarshal(out, &prefs); err != nil || strings.TrimSpace(prefs.OperatorUser) == "" {
		return false
	}
	u, err := user.Current()
	if err != nil {
		return false
	}
	return prefs.OperatorUser == u.Username || prefs.OperatorUser == u.Uid
}

func ServeEnableURL(nodeID string) string {
	if strings.TrimSpace(nodeID) == "" {
		return "https://login.tailscale.com/f/serve"
	}
	return "https://login.tailscale.com/f/serve?node=" + nodeID
}

func ExtractServeEnableURL(output string) string {
	for _, field := range strings.Fields(output) {
		field = strings.TrimRight(field, ".,)")
		if strings.HasPrefix(field, "https://login.tailscale.com/") {
			return field
		}
	}
	return ""
}
