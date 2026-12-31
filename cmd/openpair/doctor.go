// doctorCommand: read-only preflight checks for the prerequisites of setup and up.

package main

import (
	"fmt"
	"strings"

	"github.com/dmyle/openpair/internal/caddy"
	"github.com/dmyle/openpair/internal/config"
	"github.com/dmyle/openpair/internal/netinfo"
	"github.com/dmyle/openpair/internal/opencode"
	"github.com/dmyle/openpair/internal/tailscale"
	"github.com/urfave/cli/v2"
)

func doctorCommand() *cli.Command {
	return &cli.Command{
		Name:  "doctor",
		Usage: "Check prerequisites without changing anything",
		Action: func(c *cli.Context) error {
			return exitCode(runDoctor())
		},
	}
}

func runDoctor() int {
	cfg, err := config.Load()
	if err != nil {
		printFail("Config", "could not read config", err.Error())
		return 1
	}

	failed := false
	fail := func(label, msg, fix string) {
		printFail(label, msg, fix)
		failed = true
	}

	if cfg.Initialized {
		printOK("Setup", "configured")
	} else {
		fail("Setup", "not configured", "Run: openpair setup")
	}

	if err := requireBin("opencode"); err != nil {
		fail("OpenCode", "not found in PATH", "Install opencode and make sure it is in PATH")
	} else if state, ok := openCodeBindState(cfg.OpenCodePort); !ok {
		failed = true
	} else if state == "stopped" {
		printOK("OpenCode", "found, service stopped (openpair up starts it)")
	} else {
		printOK("OpenCode", "found, service set to "+state)
	}

	if err := requireBin("tailscale"); err != nil {
		fail("Tailscale", "not found in PATH", "Install tailscale and make sure it is in PATH")
	} else if msg, fix := tailscaleProblem(); msg != "" {
		fail("Tailscale", msg, fix)
	} else {
		printOK("Tailscale", "found, connected, Serve ready")
	}

	if cfg.LanEnabled {
		if err := requireBin("caddy"); err != nil {
			fail("Caddy", "not found in PATH", "Install caddy, or disable LAN with: openpair setup --lan=false")
		} else if msg, fix := lanProblem(cfg); msg != "" {
			fail("LAN", msg, fix)
		} else {
			printOK("LAN", "caddy found, "+cfg.LanIP+":"+fmt.Sprint(cfg.LanPort)+", Caddyfile valid")
		}
	} else if err := requireBin("caddy"); err == nil {
		printOK("Caddy", "optional, found in PATH (enable LAN with: openpair setup --lan)")
	} else {
		printOK("Caddy", "optional, not installed (only needed for LAN access)")
	}

	fmt.Println()
	if failed {
		fmt.Println("Fix the issues above, then rerun: openpair doctor")
		return 1
	}
	fmt.Println("All checks passed. Next: openpair up")
	return 0
}

// openCodeBindState prints a failure and returns false when the managed service
// is not bound to the expected loopback address. It returns "stopped" when the
// service is not running, which is not an error.
func openCodeBindState(port int) (string, bool) {
	expected := fmt.Sprintf("http://127.0.0.1:%d", port)
	out, err := opencode.ServiceStatus()
	if err != nil {
		printFail("OpenCode", "service status unavailable", firstLine(err.Error())+"\nRun: openpair setup")
		return "", false
	}
	u := strings.TrimSpace(out)
	if u == "stopped" {
		return "stopped", true
	}
	if u != expected && u != expected+"/" {
		printFail("OpenCode", "service bound to "+u+", expected "+expected, "Run: openpair setup")
		return "", false
	}
	return expected, true
}

// tailscaleProblem returns the first Tailscale prerequisite that is not met.
func tailscaleProblem() (string, string) {
	info, err := tailscale.SelfStatus()
	if err != nil || info.BackendState != "Running" {
		msg := "found, but not connected"
		if err != nil {
			msg = "found, " + firstLine(err.Error())
		}
		return msg, "Connect Tailscale (tailscale up), then rerun: openpair doctor"
	}
	if !info.ServeCapable {
		return "Serve not enabled", "Enable it: " + tailscale.ServeEnableURL(info.ID)
	}
	if !tailscale.OperatorConfigured() {
		return "serve permission denied for this user", "Run once: sudo tailscale set --operator=$USER"
	}
	return "", ""
}

// lanProblem returns the first LAN prerequisite that is not met.
func lanProblem(cfg config.Config) (string, string) {
	if cfg.LanIP == "" || !netinfo.HasIP(cfg.LanIP) {
		ip := cfg.LanIP
		if ip == "" {
			ip = "none"
		}
		return "LAN IP " + ip + " is not assigned on any interface", "Reconnect Wi-Fi/LAN, then rerun: openpair setup --lan"
	}
	if cfg.Caddyfile == "" {
		return "no Caddyfile configured", "Run: openpair setup --lan"
	}
	if err := caddy.Validate(cfg.Caddyfile, cfg.LanIP); err != nil {
		return "Caddyfile invalid", firstLine(err.Error()) + "\nFix the Caddyfile or rerun: openpair setup --lan"
	}
	return "", ""
}
