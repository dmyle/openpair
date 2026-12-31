package main

import (
	"runtime/debug"
	"testing"
)

func TestVersionFrom(t *testing.T) {
	commit := func(modified bool) *debug.BuildInfo {
		settings := []debug.BuildSetting{
			{Key: "vcs.revision", Value: "3b576eb1234abcd"},
			{Key: "vcs.time", Value: "2026-12-31T10:04:05+08:00"},
		}
		if modified {
			settings = append(settings, debug.BuildSetting{Key: "vcs.modified", Value: "true"})
		}
		return &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: settings}
	}

	cases := []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{"tagged release", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, "v1.2.3"},
		{"prerelease tag", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3-rc1"}}, "v1.2.3-rc1"},
		{"commit", commit(false), "dev-2026-12:3b576eb"},
		{"pseudo-version names a commit", &debug.BuildInfo{
			Main:     debug.Module{Version: "v0.0.0-20261231101310-ca2dd3298f53+dirty"},
			Settings: commit(false).Settings,
		}, "dev-2026-12:3b576eb"},
		{"module install pseudo-version", &debug.BuildInfo{
			Main: debug.Module{Version: "v0.0.0-20261231102001-e268ecc3ebe6"},
		}, "dev-2026-12:e268ecc"},
		{"module install dirty pseudo-version", &debug.BuildInfo{
			Main: debug.Module{Version: "v0.0.0-20261231102001-e268ecc3ebe6+dirty"},
		}, "dev-2026-12:e268ecc-dirty"},
		{"module install incompatible pseudo-version", &debug.BuildInfo{
			Main: debug.Module{Version: "v2.0.0-20261231102001-e268ecc3ebe6+incompatible"},
		}, "dev-2026-12:e268ecc"},
		{"uncommitted changes", commit(true), "dev-2026-12:3b576eb-dirty"},
		{"no commit info", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "dev"},
	}
	for _, tc := range cases {
		if got := versionFrom(tc.info); got != tc.want {
			t.Fatalf("%s: versionFrom = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestVersionPrefersBuildOverride(t *testing.T) {
	version = "9.9.9"
	t.Cleanup(func() { version = "" })
	if got := Version(); got != "9.9.9" {
		t.Fatalf("Version with -X override = %q, want 9.9.9", got)
	}
}
