// version.go: version reporting. There is no version constant to bump; the
// version is derived from the commit the binary was built from.

package main

import (
	"fmt"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v2"
)

// version overrides the derived version when set with -ldflags "-X main.version=...".
var version string

func versionCommand() *cli.Command {
	return &cli.Command{
		Name:  "version",
		Usage: "Print the version",
		Action: func(c *cli.Context) error {
			fmt.Println("openpair version " + Version())
			return nil
		},
	}
}

// Version reports the tagged module version (v1.2.3) when installed with one,
// otherwise dev-YYYY-MM:<commit> for the commit the binary was built from,
// with a -dirty suffix when the tree had uncommitted changes.
func Version() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	return versionFrom(info)
}

func versionFrom(info *debug.BuildInfo) string {
	if v := info.Main.Version; v != "" && v != "(devel)" && !isPseudoVersion(v) {
		return v
	}
	var rev, commitTime string
	modified := false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.time":
			commitTime = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if rev == "" {
		return "dev"
	}
	v := "dev"
	if t, err := time.Parse(time.RFC3339, commitTime); err == nil {
		v = "dev-" + t.Format("2006-01")
	}
	v += ":" + rev[:min(7, len(rev))]
	if modified {
		v += "-dirty"
	}
	return v
}

// isPseudoVersion reports whether v is a Go pseudo-version such as
// v0.0.0-20261231101310-ca2dd3298f53, which names a commit rather than a release.
func isPseudoVersion(v string) bool {
	for _, part := range strings.Split(v, "-") {
		if len(part) == 14 {
			if _, err := strconv.ParseUint(part, 10, 64); err == nil {
				return true
			}
		}
	}
	return false
}
