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
	if rev != "" {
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
	// Module installs (`go install pkg@version`) carry no vcs build settings;
	// the commit is encoded in the pseudo-version instead.
	if date, rev, dirty, ok := parsePseudoVersion(info.Main.Version); ok {
		v := "dev"
		if date != "" {
			v = "dev-" + date
		}
		v += ":" + rev
		if dirty {
			v += "-dirty"
		}
		return v
	}
	return "dev"
}

// isPseudoVersion reports whether v is a Go pseudo-version such as
// v0.0.0-20261231101310-ca2dd3298f53, which names a commit rather than a release.
func isPseudoVersion(v string) bool {
	_, _, _, ok := parsePseudoVersion(v)
	return ok
}

// parsePseudoVersion extracts YYYY-MM, the short commit and a +dirty marker from
// a Go pseudo-version such as v0.0.0-20261231101310-ca2dd3298f53+dirty.
func parsePseudoVersion(v string) (date, rev string, dirty, ok bool) {
	if strings.HasSuffix(v, "+dirty") {
		dirty = true
		v = strings.TrimSuffix(v, "+dirty")
	}
	v = strings.TrimSuffix(v, "+incompatible")
	parts := strings.Split(v, "-")
	for i, part := range parts {
		if len(part) != 14 {
			continue
		}
		if _, err := strconv.ParseUint(part, 10, 64); err != nil {
			continue
		}
		if i+1 >= len(parts) || len(parts[i+1]) < 7 {
			return "", "", false, false
		}
		return part[:4] + "-" + part[4:6], parts[i+1][:7], dirty, true
	}
	return "", "", false, false
}
