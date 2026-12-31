package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dmyle/openpair/internal/certserver"
	"github.com/dmyle/openpair/internal/config"
)

func TestCertAddrBindsLANIP(t *testing.T) {
	lanIP := "192.0.2.10"
	cases := []struct {
		listen string
		want   string
	}{
		{listen: ":8444", want: "192.0.2.10:8444"},
		{listen: "", want: "192.0.2.10:8444"},
		{listen: "0.0.0.0:8444", want: "192.0.2.10:8444"},
		{listen: "[::]:8444", want: "192.0.2.10:8444"},
		{listen: "8444", want: "192.0.2.10:8444"},
		{listen: "192.0.2.5:9000", want: "192.0.2.5:9000"},
	}

	for _, tc := range cases {
		got, err := certAddr(lanIP, tc.listen)
		if err != nil {
			t.Fatalf("certAddr(%q): %v", tc.listen, err)
		}
		if got != tc.want {
			t.Fatalf("certAddr(%q) = %q, want %q", tc.listen, got, tc.want)
		}
	}

	if _, err := certAddr(lanIP, "not-a-listen-value"); err == nil {
		t.Fatal("certAddr accepted an invalid listen value")
	}
}

func TestExtractPairLink(t *testing.T) {
	link := "https://host.example/auth/connect/abc-DEF_123"
	out := "\x1b[1mOpen a link to connect.\x1b[0m\n\n" + link + "\n\nScan it now.\n"
	if got := extractPairLink(out); got != link {
		t.Fatalf("extractPairLink = %q, want %q", got, link)
	}

	httpLink := "http://192.0.2.10:8443/auth/connect/http-token"
	if got := extractPairLink("before " + httpLink + " after"); got != httpLink {
		t.Fatalf("extractPairLink = %q, want %q", got, httpLink)
	}
	if got := extractPairLink("no pairing link here"); got != "" {
		t.Fatalf("extractPairLink = %q, want empty", got)
	}
}

func TestEnsureCaddyfileWritesAndRefreshesDefault(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)

	cfg := config.Config{OpenCodePort: 18096, LanPort: 18443}
	if err := ensureCaddyfile(&cfg); err != nil {
		t.Fatalf("ensureCaddyfile: %v", err)
	}

	wantPath := filepath.Join(cfgDir, "openpair", "Caddyfile")
	if cfg.Caddyfile != wantPath {
		t.Fatalf("Caddyfile = %q, want %q", cfg.Caddyfile, wantPath)
	}
	data, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	content := string(data)
	for _, want := range []string{
		"https://{$LAN_IP}:18443",
		"bind {$LAN_IP}",
		"reverse_proxy 127.0.0.1:18096",
		"tls internal",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("Caddyfile missing %q:\n%s", want, content)
		}
	}

	// The tool-managed default Caddyfile is refreshed on later setup runs.
	if err := os.WriteFile(wantPath, []byte("stale"), 0o600); err != nil {
		t.Fatalf("WriteFile stale: %v", err)
	}
	cfg.Caddyfile = wantPath
	if err := ensureCaddyfile(&cfg); err != nil {
		t.Fatalf("refresh ensureCaddyfile: %v", err)
	}
	data, err = os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("refresh ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "reverse_proxy 127.0.0.1:18096") {
		t.Fatalf("Caddyfile was not refreshed:\n%s", data)
	}
}

func TestEnsureCaddyfileLeavesCustomPathAlone(t *testing.T) {
	cfgDir := t.TempDir()
	customDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)

	cfg := config.Config{OpenCodePort: 18096, LanPort: 18443}
	cfg.Caddyfile = filepath.Join(customDir, "custom-Caddyfile")
	if err := ensureCaddyfile(&cfg); err != nil {
		t.Fatalf("ensureCaddyfile: %v", err)
	}
	if _, err := os.Stat(cfg.Caddyfile); !os.IsNotExist(err) {
		t.Fatalf("custom Caddyfile should not be created, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "openpair", "Caddyfile")); !os.IsNotExist(err) {
		t.Fatalf("default Caddyfile should not be written for a custom path, stat err = %v", err)
	}
}

func TestLanChoice(t *testing.T) {
	cases := []struct {
		name    string
		current bool
		set     bool
		flag    bool
		want    bool
	}{
		{name: "fresh without flag stays off", current: false, set: false, flag: false, want: false},
		{name: "fresh with --lan turns on", current: false, set: true, flag: true, want: true},
		{name: "enabled stays on without flag", current: true, set: false, flag: false, want: true},
		{name: "enabled with --lan=false turns off", current: true, set: true, flag: false, want: false},
	}
	for _, tc := range cases {
		cfg := config.Config{LanEnabled: tc.current}
		if got := lanChoice(cfg, tc.set, tc.flag); got != tc.want {
			t.Fatalf("%s: lanChoice = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestResolveLanIPPrefersOverride(t *testing.T) {
	got, err := resolveLanIPPreferCurrent(" 192.0.2.10 ", "192.0.2.20")
	if err != nil {
		t.Fatalf("resolveLanIPPreferCurrent: %v", err)
	}
	if got != "192.0.2.10" {
		t.Fatalf("resolveLanIPPreferCurrent = %q, want 192.0.2.10", got)
	}
}

func TestCertFingerprint(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "openpair-test"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	pemData := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})

	sum := sha256.Sum256(der)
	parts := make([]string, 0, len(sum))
	for _, b := range sum {
		parts = append(parts, fmt.Sprintf("%02X", b))
	}
	want := strings.Join(parts, ":")

	got, err := certFingerprint(pemData)
	if err != nil {
		t.Fatalf("certFingerprint: %v", err)
	}
	if got != want {
		t.Fatalf("certFingerprint = %q, want %q", got, want)
	}

	if _, err := certFingerprint([]byte("not pem")); err == nil {
		t.Fatal("certFingerprint accepted invalid PEM")
	}
}

func TestCaddyCAPathUsesHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	want := filepath.Join(home, ".local", "share", "caddy", "pki", "authorities", "local", "root.crt")
	if got := caddyCAPath(); got != want {
		t.Fatalf("caddyCAPath = %q, want %q", got, want)
	}
}

func TestCaddyCAPathRespectsXDGDataHome(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_DATA_HOME", tmp)
	want := filepath.Join(tmp, "caddy", "pki", "authorities", "local", "root.crt")
	if got := caddyCAPath(); got != want {
		t.Fatalf("caddyCAPath = %q, want %q", got, want)
	}
}

func TestProbeCertServerMatchesOpenpairPage(t *testing.T) {
	handler := certserver.Handler("http://127.0.0.1:0/", []byte("CA-BYTES"), "AA:BB:CC")
	srv := httptest.NewServer(handler)
	defer srv.Close()

	if !probeCertServer(strings.TrimPrefix(srv.URL, "http://")) {
		t.Fatal("probeCertServer did not recognize an openpair cert page")
	}

	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>hello</html>"))
	}))
	defer foreign.Close()

	if probeCertServer(strings.TrimPrefix(foreign.URL, "http://")) {
		t.Fatal("probeCertServer recognized a foreign page")
	}
}

func TestCertStatePathUsesStateDir(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("XDG_STATE_HOME", stateDir)
	want := filepath.Join(stateDir, "openpair", "cert.json")
	if got := certStatePath(); got != want {
		t.Fatalf("certStatePath = %q, want %q", got, want)
	}
}
