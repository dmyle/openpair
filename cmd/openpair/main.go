package main

import (
	"fmt"
	"os"
	"time"

	"github.com/urfave/cli/v2"
)

func main() {
	app := &cli.App{
		Name:  "openpair",
		Usage: "Use OpenCode on your phone",
		Description: "On-demand helper for OpenCode mobile pairing. OpenCode stays on 127.0.0.1. " +
			"LAN uses Caddy (tls internal). Tailscale uses `tailscale serve` (tailnet-only, no Funnel).",
		Commands: []*cli.Command{
			{
				Name:  "setup",
				Usage: "Configure once",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "lan-ip", Usage: "LAN IPv4 address (auto-detected if empty)"},
					&cli.IntFlag{Name: "port", Value: 4096, Usage: "OpenCode local port"},
					&cli.IntFlag{Name: "lan-port", Value: 8443, Usage: "LAN HTTPS port (Caddy)"},
					&cli.BoolFlag{Name: "reset-password", Usage: "Rotate OpenCode service password (invalidates existing paired sessions)"},
				},
				Action: func(c *cli.Context) error {
					return exitCode(runSetup(c.String("lan-ip"), c.Int("port"), c.Int("lan-port"), c.Bool("reset-password")))
				},
			},
			{
				Name:  "up",
				Usage: "Start everything",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "lan-ip", Usage: "LAN IPv4 address (auto-detected if empty)"},
				},
				Action: func(c *cli.Context) error {
					return exitCode(runUp(c.String("lan-ip")))
				},
			},
			{
				Name:  "pair",
				Usage: "Show a pairing QR",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "lan-ip", Usage: "LAN IPv4 address (auto-detected if empty)"},
					&cli.StringFlag{Name: "target", Value: "ts", Usage: "ts or lan"},
					&cli.BoolFlag{Name: "link", Usage: "Also print the raw pairing link"},
				},
				Action: func(c *cli.Context) error {
					return exitCode(runPair(c.String("lan-ip"), c.String("target"), c.Bool("link")))
				},
			},
			{
				Name:  "status",
				Usage: "Show what's running",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "verbose", Aliases: []string{"v"}, Usage: "Show paths, config and raw service output"},
				},
				Action: func(c *cli.Context) error {
					return exitCode(runStatus(c.Bool("verbose")))
				},
			},
			{
				Name:  "down",
				Usage: "Stop everything",
				Action: func(c *cli.Context) error {
					return exitCode(runDown())
				},
			},
			{
				Name:  "cert",
				Usage: "Install the LAN certificate on your phone",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "out", Usage: "Write CA cert to this file and exit"},
					&cli.StringFlag{Name: "listen", Value: ":8444", Usage: "Port or address for cert download page (binds LAN IP by default)"},
					&cli.DurationFlag{Name: "timeout", Value: 5 * time.Minute, Usage: "Auto-stop timer for background cert server"},
					&cli.StringFlag{Name: "lan-ip", Usage: "LAN IPv4 address for QR/download URL (auto-detected if empty)"},
					&cli.BoolFlag{Name: "no-qr", Usage: "Do not render terminal QR, just print URL"},
				},
				Action: func(c *cli.Context) error {
					return exitCode(runCert(c.String("out"), c.String("listen"), c.String("lan-ip"), c.Bool("no-qr"), c.Duration("timeout")))
				},
			},
			{
				Name:   "__supervise",
				Hidden: true,
				Action: func(c *cli.Context) error { return exitCode(runSuperviseChild()) },
			},
			{
				Name:   "__cert-serve",
				Hidden: true,
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "listen", Value: ":8444"},
					&cli.StringFlag{Name: "lan-ip"},
					&cli.DurationFlag{Name: "timeout", Value: 5 * time.Minute},
				},
				Action: func(c *cli.Context) error {
					return exitCode(runCertChild(c.String("listen"), c.String("lan-ip"), c.Duration("timeout")))
				},
			},
		},
	}

	if err := app.Run(os.Args); err != nil {
		if exitErr, ok := err.(cli.ExitCoder); ok {
			if msg := exitErr.Error(); msg != "" {
				fmt.Fprintln(os.Stderr, msg)
			}
			os.Exit(exitErr.ExitCode())
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func exitCode(code int) error {
	if code == 0 {
		return nil
	}
	return cli.Exit("", code)
}
