// statusCommand: show live status of OpenCode, Caddy, and Tailscale serve.

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/dmyle/openpair/internal/config"
	"github.com/dmyle/openpair/internal/supervisor"
	"github.com/dmyle/openpair/internal/tailscale"
	"github.com/urfave/cli/v2"
)

func statusCommand() *cli.Command {
	return &cli.Command{
		Name:  "status",
		Usage: "Show what's running",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "verbose", Aliases: []string{"v"}, Usage: "Show paths, config and raw service output"},
		},
		Action: func(c *cli.Context) error {
			return exitCode(runStatus(c.Bool("verbose")))
		},
	}
}

func runStatus(verbose bool) int {
	cfg, err := config.Load()
	if err != nil {
		printFail("Config", "could not read config", err.Error())
		return 1
	}
	if !cfg.Initialized {
		printFail("Setup", "not configured", "Run: openpair setup")
		return 1
	}
	allUp := printComponentLines(cfg)
	printRuntimeLines()
	if verbose {
		printVerboseStatus(cfg)
	}
	if !allUp {
		fmt.Println()
		fmt.Println("Next: openpair up")
		return 1
	}
	return 0
}

func printRuntimeLines() {
	pidPath, _ := config.PIDPath()
	pid := supervisor.ReadManagedPID(pidPath, "__supervise")
	if pid <= 0 {
		return
	}
	started, ok := supervisor.ProcessStartTime(pid)
	if !ok {
		return
	}
	fmt.Println()
	fmt.Printf("%-13s%s\n", "Started", started.Format("2006-01-02 15:04:05 MST"))
	fmt.Printf("%-13s%s\n", "Running for", formatDuration(time.Since(started)))
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd%dh", int(d.Hours()/24), int(d.Hours())%24)
	}
}

func printVerboseStatus(cfg config.Config) {
	path, _ := config.Path()
	dir, _ := config.Dir()
	fmt.Println()
	fmt.Printf("%-10s %s\n", "Config:", path)
	if cfg.LanEnabled {
		fmt.Printf("%-10s enabled\n", "LAN:")
		if cfg.Caddyfile != "" {
			fmt.Printf("%-10s %s\n", "Caddyfile:", cfg.Caddyfile)
		}
		fmt.Printf("%-10s %s\n", "Caddy CA:", caddyCAPath())
		fmt.Printf("%-10s %s\n", "LAN IP:", cfg.LanIP)
		fmt.Printf("%-10s opencode %d, lan %d\n", "Ports:", cfg.OpenCodePort, cfg.LanPort)
	} else {
		fmt.Printf("%-10s disabled\n", "LAN:")
		fmt.Printf("%-10s opencode %d\n", "Ports:", cfg.OpenCodePort)
	}
	fmt.Printf("%-10s %s\n", "Logs:", filepath.Join(dir, "openpair.log"))
	if out, err := tailscale.Status(); strings.TrimSpace(out) != "" {
		fmt.Println("Tailscale serve:")
		fmt.Print(out)
		if !strings.HasSuffix(out, "\n") {
			fmt.Println()
		}
	} else if err != nil {
		fmt.Println("Tailscale serve error:", firstLine(err.Error()))
	}
}
