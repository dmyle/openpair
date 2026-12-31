// foreigncaddy.go: detect Caddy processes that openpair does not manage.

package supervisor

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// scanProcCmdlines is the /proc scan used to detect foreign Caddy processes.
// It is a variable so tests can inject a fake process table.
var scanProcCmdlines = scanProcCmdlinesReal

func scanProcCmdlinesReal() (map[int]string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	self := os.Getpid()
	procs := make(map[int]string)
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || len(data) == 0 {
			continue
		}
		procs[pid] = strings.ReplaceAll(string(data), "\x00", " ")
	}
	return procs, nil
}

// ForeignCaddyPIDs returns the PIDs of running Caddy processes that do not
// reference our Caddyfile. Such a Caddy may share Caddy's default data
// storage, so CA rotation refuses while any exist. With an empty caddyfile
// (openpair not configured yet) every Caddy counts as foreign.
func ForeignCaddyPIDs(caddyfile string) []int {
	return foreignCaddyPIDs(scanProcCmdlines, caddyfile)
}

func foreignCaddyPIDs(scan func() (map[int]string, error), caddyfile string) []int {
	procs, err := scan()
	if err != nil {
		return nil
	}
	var pids []int
	for pid, cmdline := range procs {
		if !isCaddyCmdline(cmdline) {
			continue
		}
		if caddyfile != "" && strings.Contains(cmdline, caddyfile) {
			continue
		}
		pids = append(pids, pid)
	}
	sort.Ints(pids)
	return pids
}

// isCaddyCmdline reports whether cmdline runs the caddy binary. Tokens are
// compared to the name "caddy" so unrelated text like a watched log file name
// does not match.
func isCaddyCmdline(cmdline string) bool {
	for _, tok := range strings.Fields(cmdline) {
		if filepath.Base(tok) == "caddy" {
			return true
		}
	}
	return false
}
