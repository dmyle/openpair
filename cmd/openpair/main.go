// main.go defines the openpair CLI and wires the command constructors together.

package main

import (
	"fmt"
	"os"

	"github.com/urfave/cli/v2"
)

func main() {
	app := &cli.App{
		Name:  "openpair",
		Usage: "Use OpenCode securely on your phone",
		Description: "On-demand helper for OpenCode mobile pairing. OpenCode stays on 127.0.0.1. " +
			"LAN uses Caddy (tls internal). Tailscale uses `tailscale serve` (tailnet-only, no Funnel).",
		Commands: []*cli.Command{
			setupCommand(),
			upCommand(),
			pairCommand(),
			statusCommand(),
			downCommand(),
			cleanupCommand(),
			certCommand(),
			superviseCommand(),
			certServeCommand(),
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
