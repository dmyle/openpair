package tailscale

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ourServeJSON = `{
  "Foreground": {
    "test-id": {
      "TCP": {"443": {"HTTPS": true}},
      "Web": {
        "host.tailnet.ts.net:443": {
          "Handlers": {"/": {"Proxy": "http://127.0.0.1:4096"}}
        }
      }
    }
  }
}`

const foreignServeJSON = `{
  "Foreground": {
    "test-id": {
      "TCP": {"443": {"HTTPS": true}},
      "Web": {
        "host.tailnet.ts.net:443": {
          "Handlers": {"/": {"Proxy": "http://127.0.0.1:9999"}}
        }
      }
    }
  }
}`

// fakeTailscale puts a deterministic fake `tailscale` command first in PATH.
func fakeTailscale(t *testing.T, statusJSON string) {
	t.Helper()
	dir := t.TempDir()
	statusPath := filepath.Join(dir, "status.json")
	offPath := filepath.Join(dir, "off-done")
	script := filepath.Join(dir, "tailscale")

	if err := os.WriteFile(statusPath, []byte(statusJSON), 0o600); err != nil {
		t.Fatalf("write status json: %v", err)
	}
	body := `#!/bin/sh
if [ "$1" = serve ] && [ "$2" = status ] && [ "$3" = --json ]; then
	if [ -f "$OPENPAIR_FAKE_TS_OFF" ]; then
		echo '{}'
		exit 0
	fi
	cat "$OPENPAIR_FAKE_TS_STATUS_FILE"
	exit 0
fi
if [ "$1" = serve ] && [ "$2" = "--https=443" ] && [ "$3" = off ]; then
	: > "$OPENPAIR_FAKE_TS_OFF"
	echo off
	exit 0
fi
exit 0
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write fake tailscale: %v", err)
	}

	t.Setenv("OPENPAIR_FAKE_TS_STATUS_FILE", statusPath)
	t.Setenv("OPENPAIR_FAKE_TS_OFF", offPath)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(func() { _ = os.Remove(offPath) })
}

func TestProxyMatches(t *testing.T) {
	cases := []struct {
		proxy string
		port  int
		want  bool
	}{
		{"http://127.0.0.1:4096", 4096, true},
		{"http://127.0.0.1:4096/", 4096, true},
		{"http://localhost:4096", 4096, true},
		{" http://127.0.0.1:4096 ", 4096, true},
		{"http://127.0.0.1:9999", 4096, false},
		{"http://192.0.2.1:4096", 4096, false},
		{"", 4096, false},
	}
	for _, tc := range cases {
		if got := proxyMatches(tc.proxy, tc.port); got != tc.want {
			t.Fatalf("proxyMatches(%q, %d) = %v, want %v", tc.proxy, tc.port, got, tc.want)
		}
	}
}

func TestServeTargetsAndServeHost(t *testing.T) {
	fakeTailscale(t, ourServeJSON)

	targets, err := ServeTargets()
	if err != nil {
		t.Fatalf("ServeTargets: %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("ServeTargets returned %d targets, want 1: %#v", len(targets), targets)
	}
	want := ServeTarget{
		Host:  "host.tailnet.ts.net",
		Port:  "443",
		Proxy: "http://127.0.0.1:4096",
		HTTPS: true,
	}
	if targets[0] != want {
		t.Fatalf("target mismatch:\nwant %#v\ngot  %#v", want, targets[0])
	}

	host, serving, err := ServeHost(4096)
	if err != nil {
		t.Fatalf("ServeHost: %v", err)
	}
	if !serving || host != "host.tailnet.ts.net" {
		t.Fatalf("ServeHost = %q, %v; want host, true", host, serving)
	}

	if _, serving, _ := ServeHost(9999); serving {
		t.Fatal("ServeHost matched a different OpenCode port")
	}
}

func TestHasExistingConfig(t *testing.T) {
	fakeTailscale(t, ourServeJSON)
	has, text, err := HasExistingConfig()
	if err != nil {
		t.Fatalf("HasExistingConfig: %v", err)
	}
	if !has || !strings.Contains(text, "host.tailnet.ts.net") {
		t.Fatalf("HasExistingConfig = %v, %q; want true with host", has, text)
	}

	fakeTailscale(t, "{}")
	has, _, err = HasExistingConfig()
	if err != nil {
		t.Fatalf("HasExistingConfig empty: %v", err)
	}
	if has {
		t.Fatal("HasExistingConfig = true for empty serve config")
	}
}

func TestClearScopedBehavior(t *testing.T) {
	t.Run("our config is cleared", func(t *testing.T) {
		fakeTailscale(t, ourServeJSON)
		offPath := os.Getenv("OPENPAIR_FAKE_TS_OFF")

		if err := Clear(4096); err != nil {
			t.Fatalf("Clear our config: %v", err)
		}
		if _, err := os.Stat(offPath); err != nil {
			t.Fatalf("fake tailscale off command was not run: %v", err)
		}
	})

	t.Run("foreign config is left untouched", func(t *testing.T) {
		fakeTailscale(t, foreignServeJSON)
		offPath := os.Getenv("OPENPAIR_FAKE_TS_OFF")

		err := Clear(4096)
		if err == nil {
			t.Fatal("Clear foreign config: expected error")
		}
		if !strings.Contains(err.Error(), "isn't openpair's") {
			t.Fatalf("Clear foreign config error = %v", err)
		}
		if _, err := os.Stat(offPath); !os.IsNotExist(err) {
			t.Fatalf("foreign config should not be cleared, stat err = %v", err)
		}
	})

	t.Run("empty config is a no-op", func(t *testing.T) {
		fakeTailscale(t, "{}")
		offPath := os.Getenv("OPENPAIR_FAKE_TS_OFF")

		if err := Clear(4096); err != nil {
			t.Fatalf("Clear empty config: %v", err)
		}
		if _, err := os.Stat(offPath); !os.IsNotExist(err) {
			t.Fatalf("off command should not run for empty config, stat err = %v", err)
		}
	})
}

func TestServeFailureDetection(t *testing.T) {
	if !LooksLikeServeNotEnabled("Serve is not enabled on your tailnet") {
		t.Fatal("Serve not enabled output was not detected")
	}
	if LooksLikeServeNotEnabled("all good") {
		t.Fatal("ordinary output was treated as Serve-not-enabled")
	}
	if !LooksLikeOperatorDenied("serve config denied for this user") {
		t.Fatal("operator denied output was not detected")
	}
	if !LooksLikeOperatorDenied("use 'sudo tailscale set --operator'") {
		t.Fatal("sudo hint was not detected")
	}

	out := "Enable it at https://login.tailscale.com/f/serve?node=abc."
	if got := ExtractServeEnableURL(out); got != "https://login.tailscale.com/f/serve?node=abc" {
		t.Fatalf("ExtractServeEnableURL = %q", got)
	}

	if got := ServeEnableURL(""); got != "https://login.tailscale.com/f/serve" {
		t.Fatalf("ServeEnableURL(\"\") = %q", got)
	}
	if got := ServeEnableURL("node-1"); got != "https://login.tailscale.com/f/serve?node=node-1" {
		t.Fatalf("ServeEnableURL(node-1) = %q", got)
	}
}
