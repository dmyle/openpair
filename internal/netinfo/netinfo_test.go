package netinfo

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestIsSkippableInterface(t *testing.T) {
	up := net.FlagUp
	cases := []struct {
		name  string
		flags net.Flags
		want  bool
	}{
		{"wlp1s0", up, false},
		{"eth0", up, false},
		{"docker0", up, true},
		{"br-abc", up, true},
		{"virbr0", up, true},
		{"veth123", up, true},
		{"tailscale0", up, true},
		{"tun0", up, true},
		{"tap0", up, true},
		{"lo", up | net.FlagLoopback, true},
		{"ppp0", up | net.FlagPointToPoint, true},
		{"wlp1s0", 0, true}, // not up
	}

	for _, tc := range cases {
		if got := isSkippableIface(tc.name, tc.flags); got != tc.want {
			t.Fatalf("isSkippableIface(%q, %#v) = %v, want %v", tc.name, tc.flags, got, tc.want)
		}
	}
}

func TestHasIP(t *testing.T) {
	if HasIP("not-an-ip") {
		t.Fatal("HasIP accepted an invalid IP")
	}
	if HasIP("") {
		t.Fatal("HasIP accepted an empty IP")
	}
	if HasIP("127.0.0.1") {
		t.Fatal("HasIP should ignore loopback addresses")
	}

	var lanIP string
	ifaces, err := net.Interfaces()
	if err != nil {
		t.Skipf("cannot inspect interfaces: %v", err)
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if ip[0] == 100 && (ip[1]&0xc0) == 64 {
				continue
			}
			if ip[0] == 169 && ip[1] == 254 {
				continue
			}
			lanIP = ip.String()
			break
		}
		if lanIP != "" {
			break
		}
	}

	if lanIP == "" {
		t.Skip("no non-loopback IPv4 address available")
	}
	if !HasIP(lanIP) {
		t.Fatalf("HasIP(%q) = false, want true", lanIP)
	}
	if !HasIP(" " + lanIP + " ") {
		t.Fatalf("HasIP should trim surrounding whitespace for %q", lanIP)
	}
}

func TestTailscaleDNSNameParsesStatusJSON(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "tailscale")
	body := `#!/bin/sh
if [ "$1" = status ] && [ "$2" = --json ]; then
	cat "$OPENPAIR_FAKE_TS_STATUS"
	exit 0
fi
exit 1
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write fake tailscale: %v", err)
	}
	status := filepath.Join(dir, "status.json")
	statusJSON := `{"Self":{"DNSName":"host.tailnet.ts.net.","TailscaleIPs":["100.64.0.1"]}}`
	if err := os.WriteFile(status, []byte(statusJSON), 0o600); err != nil {
		t.Fatalf("write status json: %v", err)
	}

	t.Setenv("OPENPAIR_FAKE_TS_STATUS", status)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	name, err := TailscaleDNSName()
	if err != nil {
		t.Fatalf("TailscaleDNSName: %v", err)
	}
	if name != "host.tailnet.ts.net" {
		t.Fatalf("TailscaleDNSName = %q", name)
	}
}
