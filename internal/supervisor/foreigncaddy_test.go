package supervisor

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestForeignCaddyPIDs(t *testing.T) {
	ourCaddyfile := filepath.Join("/cfg", "openpair", "Caddyfile")
	fake := func() (map[int]string, error) {
		return map[int]string{
			11: "caddy run --config " + ourCaddyfile + " --adapter caddyfile",
			12: "caddy run --config /etc/caddy/Caddyfile",
			13: "caddy file-server --root /srv",
			14: "opencode __supervise",
			15: "tail -f something-caddy-ish",
		}, nil
	}

	got := foreignCaddyPIDs(fake, ourCaddyfile)
	want := []int{12, 13}
	if !slices.Equal(got, want) {
		t.Fatalf("foreignCaddyPIDs = %v, want %v", got, want)
	}

	// Without a configured Caddyfile every Caddy is foreign.
	got = foreignCaddyPIDs(fake, "")
	want = []int{11, 12, 13}
	if !slices.Equal(got, want) {
		t.Fatalf("foreignCaddyPIDs(empty caddyfile) = %v, want %v", got, want)
	}

	// Scan failures are reported as no foreign Caddy.
	failing := func() (map[int]string, error) { return nil, errors.New("no /proc") }
	if got := foreignCaddyPIDs(failing, ourCaddyfile); got != nil {
		t.Fatalf("foreignCaddyPIDs(failing scan) = %v, want nil", got)
	}
}

func TestForeignCaddyPIDsRealScan(t *testing.T) {
	// The real scan must work and exclude our own test process.
	procs, err := scanProcCmdlinesReal()
	if err != nil {
		t.Fatalf("scanProcCmdlinesReal: %v", err)
	}
	if _, ok := procs[os.Getpid()]; ok {
		t.Fatal("scanProcCmdlinesReal included the test process itself")
	}
}
