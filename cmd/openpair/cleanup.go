// cleanupCommand: stop everything and remove the files openpair created.

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/dmyle/openpair/internal/config"
	"github.com/urfave/cli/v2"
)

func cleanupCommand() *cli.Command {
	return &cli.Command{
		Name:  "cleanup",
		Usage: "Stop openpair services and remove the files it created",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "all", Usage: "Also remove the Caddy local CA generated for openpair"},
		},
		Action: func(c *cli.Context) error {
			return exitCode(runCleanup(c.Bool("all")))
		},
	}
}

func runCleanup(all bool) int {
	if code := runDown(); code != 0 {
		printFail("Cleanup", "services did not stop cleanly", "Check: openpair status, then rerun: openpair cleanup")
		return 1
	}

	removed := 0
	if cfgDir, err := config.Dir(); err == nil {
		for _, name := range []string{"config.json", "Caddyfile", "openpair.log"} {
			if removeIfExists(filepath.Join(cfgDir, name)) {
				removed++
			}
		}
		removeDirIfEmpty(cfgDir)
	}
	if stateDir, err := config.StateDir(); err == nil {
		for _, name := range []string{"up.pid", "cert.json"} {
			if removeIfExists(filepath.Join(stateDir, name)) {
				removed++
			}
		}
		removeDirIfEmpty(stateDir)
	}

	if all {
		if dir := caddyCADir(); dir != "" {
			if removeIfExists(dir) {
				removed++
			}
		}
	}

	if removed == 0 {
		printOK("Cleanup", "nothing to remove")
	} else {
		printOK("Cleanup", fmt.Sprintf("removed %d item(s)", removed))
	}
	return 0
}

func removeIfExists(path string) bool {
	if err := os.Remove(path); err == nil {
		printOK("Removed", path)
		return true
	}
	return false
}

func removeDirIfEmpty(path string) {
	entries, err := os.ReadDir(path)
	if err != nil || len(entries) != 0 {
		return
	}
	_ = os.Remove(path)
}

func caddyCADir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "caddy", "pki", "authorities", "local")
}
