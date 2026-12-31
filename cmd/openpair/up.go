// upCommand: start OpenCode (if needed), Caddy, and Tailscale serve in the background.

package main

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dmyle/openpair/internal/caddy"
	"github.com/dmyle/openpair/internal/config"
	"github.com/dmyle/openpair/internal/netinfo"
	"github.com/dmyle/openpair/internal/opencode"
	"github.com/dmyle/openpair/internal/supervisor"
	"github.com/dmyle/openpair/internal/tailscale"
	"github.com/urfave/cli/v2"
)

func upCommand() *cli.Command {
	return &cli.Command{
		Name:  "up",
		Usage: "Start everything",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "lan-ip", Usage: "LAN IPv4 address (auto-detected if empty)"},
		},
		Action: func(c *cli.Context) error {
			return exitCode(runUp(c.String("lan-ip")))
		},
	}
}

func superviseCommand() *cli.Command {
	return &cli.Command{
		Name:   "__supervise",
		Hidden: true,
		Action: func(c *cli.Context) error {
			err := supervisor.RunSuperviseChild()
			if err != nil {
				return exitCode(1)
			}
			return nil
		},
	}
}

func runUp(lanIP string) int {
	cfg, err := config.Load()
	if err != nil {
		printFail("Config", "could not read config", err.Error())
		return 1
	}
	if !cfg.Initialized {
		printFail("Setup", "not configured", "Run: openpair setup")
		return 1
	}

	required := []string{"opencode", "tailscale"}
	if cfg.LanEnabled {
		required = append(required, "caddy")
	}
	for _, bin := range required {
		if err := requireBin(bin); err != nil {
			label := strings.ToUpper(bin[:1]) + bin[1:]
			printFail(label, bin+" not found in PATH", "Install "+bin+" and make sure it is in PATH.")
			return 1
		}
	}

	desiredIP := cfg.LanIP
	ipChanged := false
	if cfg.LanEnabled {
		desiredIP, err = resolveLanIPPreferCurrent(lanIP, cfg.LanIP)
		if err != nil {
			printFail("Network", err.Error(), "Pass --lan-ip <LAN IPv4>.")
			return 1
		}
		ipChanged = cfg.LanIP != "" && desiredIP != cfg.LanIP
	}

	pidPath, _ := config.PIDPath()
	pid := supervisor.ReadManagedPID(pidPath, "__supervise")
	if pid > 0 && !ipChanged && upLive(cfg) {
		if printUpStatus(cfg, true) {
			return 0
		}
	}
	if pid > 0 {
		supervisor.StopSupervisor(pid, 5*time.Second)
	}
	_ = os.Remove(pidPath)
	supervisor.KillOrphans(cfg)
	_ = tailscale.Clear(cfg.OpenCodePort)
	if cfg.LanIP != "" {
		supervisor.WaitTCPClosed(net.JoinHostPort(cfg.LanIP, strconv.Itoa(cfg.LanPort)), 3*time.Second)
	}

	if cfg.LanEnabled {
		cfg.LanIP = desiredIP
		if !netinfo.HasIP(cfg.LanIP) {
			printFail("Network", "LAN IP "+cfg.LanIP+" is not assigned on any interface",
				"Wi-Fi/LAN is disconnected or still getting an IP (happens briefly when internet drops).\nCheck 'ip -4 addr', reconnect Wi-Fi, then rerun openpair up (or pass --lan-ip <current IP>).")
			return 1
		}
		caddyAddr := net.JoinHostPort(cfg.LanIP, strconv.Itoa(cfg.LanPort))
		if supervisor.TCPReachable(caddyAddr) && !supervisor.WaitTCPClosed(caddyAddr, 2*time.Second) {
			printFail("Caddy", "port "+strconv.Itoa(cfg.LanPort)+" already in use on "+cfg.LanIP,
				"Stop whatever is listening there, then rerun: openpair up")
			return 1
		}

		if err := ensureCaddyfile(&cfg); err != nil {
			printFail("Caddy", "could not write Caddyfile", err.Error())
			return 1
		}
		if err := caddy.Validate(cfg.Caddyfile, cfg.LanIP); err != nil {
			printFail("Caddy", "config invalid", firstLine(err.Error())+"\nCaddyfile: "+cfg.Caddyfile)
			return 1
		}
	}
	// Do not call `opencode service set` here (it restarts the OpenCode service).
	if err := ensureOpenCodeRunning(cfg.OpenCodePort); err != nil {
		printFail("OpenCode", "not running on 127.0.0.1:"+strconv.Itoa(cfg.OpenCodePort), firstLine(err.Error()))
		return 1
	}
	if err := config.Save(cfg); err != nil {
		printFail("Config", "could not save config", err.Error())
		return 1
	}

	logPath, logFile, err := supervisor.OpenLogFile()
	if err != nil {
		printFail("Logs", "could not open log file", err.Error())
		return 1
	}
	defer logFile.Close()

	cmd, readyR, err := supervisor.SpawnDetached(logFile, "__supervise")
	if err != nil {
		printFail("OpenPair", "could not start background supervisor", err.Error())
		return 1
	}
	_ = supervisor.WritePIDFile(pidPath, cmd.Process.Pid)

	rep, err := supervisor.WaitStartReport(readyR, 20*time.Second)
	if err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		supervisor.KillOrphans(cfg)
		supervisor.RemoveFileIfPID(pidPath, cmd.Process.Pid)
		printFail("OpenPair", "background start timed out or failed", "Logs: "+logPath)
		return 1
	}
	if !rep.OK {
		supervisor.RemoveFileIfPID(pidPath, cmd.Process.Pid)
		printFail(rep.Label, rep.Msg, rep.Fix)
		return 1
	}

	if !printUpStatus(cfg, false) {
		printFail("OpenPair", "not fully running after start", "Logs: "+logPath)
		return 1
	}
	return 0
}

func upLive(cfg config.Config) bool {
	ocAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.OpenCodePort))
	if !supervisor.TCPReachable(ocAddr) {
		return false
	}
	if cfg.LanEnabled {
		if cfg.LanIP == "" {
			return false
		}
		if !supervisor.TCPReachable(net.JoinHostPort(cfg.LanIP, strconv.Itoa(cfg.LanPort))) {
			return false
		}
	} else if cfg.LanIP != "" && supervisor.TCPReachable(net.JoinHostPort(cfg.LanIP, strconv.Itoa(cfg.LanPort))) {
		// A stale Caddy from before LAN was disabled is still running; restart to drop it.
		return false
	}
	_, serving, err := tailscale.ServeHost(cfg.OpenCodePort)
	return err == nil && serving
}

func printUpStatus(cfg config.Config, reused bool) bool {
	allUp := printComponentLines(cfg)
	fmt.Println()
	if reused {
		fmt.Println("Already running. Stop with: openpair down")
	} else if allUp {
		fmt.Println("Running in the background. Stop with: openpair down")
	}
	if allUp {
		fmt.Println("Pair a phone: openpair pair")
	}
	return allUp
}

func ensureOpenCodeRunning(port int) error {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if supervisor.TCPReachable(addr) {
		return nil
	}
	startErr := opencode.ServiceStart()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if supervisor.TCPReachable(addr) {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	if startErr != nil {
		return startErr
	}
	return fmt.Errorf("service started but not listening on %s", addr)
}
