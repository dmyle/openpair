// downCommand: stop the background supervisor, proxies, cert server, and OpenCode service.

package main

import (
	"net"
	"os"
	"strconv"
	"time"

	"github.com/dmyle/openpair/internal/config"
	"github.com/dmyle/openpair/internal/opencode"
	"github.com/dmyle/openpair/internal/supervisor"
	"github.com/dmyle/openpair/internal/tailscale"
	"github.com/urfave/cli/v2"
)

func downCommand() *cli.Command {
	return &cli.Command{
		Name:  "down",
		Usage: "Stop everything",
		Action: func(c *cli.Context) error {
			return exitCode(runDown())
		},
	}
}

func runDown() int {
	cfg, err := config.Load()
	if err != nil {
		cfg = config.Default()
	}
	failed := false

	_, certWasRunning, certErr := stopCertServer()

	pidPath, _ := config.PIDPath()
	if pid := supervisor.ReadManagedPID(pidPath, "__supervise"); pid > 0 {
		supervisor.StopSupervisor(pid, 5*time.Second)
	}
	_ = os.Remove(pidPath)
	supervisor.KillOrphans(cfg)

	// Caddy (also stop a stale instance left from before LAN was disabled)
	if cfg.LanIP != "" {
		caddyAddr := net.JoinHostPort(cfg.LanIP, strconv.Itoa(cfg.LanPort))
		if supervisor.WaitTCPClosed(caddyAddr, 3*time.Second) {
			printOK("Caddy", "stopped")
		} else {
			printFail("Caddy", "still listening on "+caddyAddr, "Stop whatever is using that port, then rerun: openpair down")
			failed = true
		}
	}

	// Tailscale serve (scoped: only if it points at our OpenCode port).
	if err := tailscale.Clear(cfg.OpenCodePort); err != nil {
		printFail("Tailscale", err.Error(), "Check: tailscale serve status")
		failed = true
	} else if _, serving, err := tailscale.ServeHost(cfg.OpenCodePort); err != nil {
		printFail("Tailscale", firstLine(err.Error()), "Check: tailscale serve status")
		failed = true
	} else if serving {
		printFail("Tailscale", "still serving", "Clear it manually: tailscale serve --https=443 off")
		failed = true
	} else {
		printOK("Tailscale", "serve off")
	}

	// OpenCode service
	ocAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.OpenCodePort))
	var stopErr error
	if supervisor.TCPReachable(ocAddr) {
		stopErr = opencode.ServiceStop()
	}
	if supervisor.WaitTCPClosed(ocAddr, 5*time.Second) {
		printOK("OpenCode", "stopped")
	} else {
		fix := "Run: opencode service stop"
		if stopErr != nil {
			fix = firstLine(stopErr.Error())
		}
		printFail("OpenCode", "still running on "+ocAddr, fix)
		failed = true
	}

	if certWasRunning {
		if certErr != nil {
			printFail("Cert server", certErr.Error(), "Wait for its timer or stop it manually.")
			failed = true
		} else {
			printOK("Cert server", "stopped")
		}
	}

	if failed {
		return 1
	}
	return 0
}
