// pairCommand: generate a one-time pairing link and render it as a QR.

package main

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/dmyle/openpair/internal/config"
	"github.com/dmyle/openpair/internal/opencode"
	"github.com/dmyle/openpair/internal/supervisor"
	"github.com/dmyle/openpair/internal/tailscale"
	"github.com/urfave/cli/v2"
)

func pairCommand() *cli.Command {
	return &cli.Command{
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
	}
}

var (
	ansiRE     = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	pairLinkRE = regexp.MustCompile(`https?://\S+/auth/connect/[A-Za-z0-9_-]+`)
)

func runPair(lanIP string, target string, showLink bool) int {
	if err := requireBin("opencode"); err != nil {
		printFail("OpenCode", err.Error(), "Install opencode and make sure it is in PATH.")
		return 1
	}
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "tailscale" {
		target = "ts"
	}
	if target != "ts" && target != "lan" {
		printFail("Pair", "unknown target "+strconv.Quote(target), "Use: openpair pair --target ts | lan")
		return 1
	}

	cfg, err := config.Load()
	if err != nil {
		printFail("Config", "could not read config", err.Error())
		return 1
	}
	if !cfg.Initialized {
		printFail("Setup", "not configured", "Run: openpair setup")
		return 1
	}

	var label, url string
	switch target {
	case "lan":
		if !cfg.LanEnabled {
			printFail("LAN", "not enabled", "Run: openpair setup --lan")
			return 1
		}
		ip, err := resolveLanIPPreferCurrent(lanIP, cfg.LanIP)
		if err != nil {
			printFail("Network", err.Error(), "Pass --lan-ip <LAN IPv4>.")
			return 1
		}
		cfg.LanIP = ip
		if cfg.LanIP == "" {
			printFail("Network", "no LAN IP configured", "Run: openpair setup")
			return 1
		}
		addr := net.JoinHostPort(cfg.LanIP, strconv.Itoa(cfg.LanPort))
		if !supervisor.TCPReachable(addr) {
			printFail("Caddy", "not running", "Run: openpair up")
			return 1
		}
		label, url = "LAN", lanURL(cfg)

	case "ts":
		host, serving, err := tailscale.ServeHost(cfg.OpenCodePort)
		if err != nil || !serving {
			printFail("Tailscale", "not serving", "Run: openpair up")
			return 1
		}
		if host == "" {
			host, err = tailscale.DNSName()
			if err != nil {
				printFail("Tailscale", "could not resolve Tailscale DNS name", firstLine(err.Error()))
				return 1
			}
		}
		label, url = "Tailscale", tsURL(host)
	}

	out, err := opencode.PairOutput(url)
	if err != nil {
		printFail("OpenCode", "could not create pairing link", firstLine(err.Error()))
		return 1
	}
	link := extractPairLink(out)
	if link == "" {
		printFail("OpenCode", "no pairing link in `opencode pair` output", "Check: opencode pair --url "+url)
		return 1
	}

	fmt.Println(label)
	printTerminalQR(link)
	if showLink {
		fmt.Println(link)
	}
	fmt.Println("Scan in OpenCode mobile. Expires in 5 min.")
	return 0
}

func extractPairLink(out string) string {
	out = ansiRE.ReplaceAllString(out, "")
	return pairLinkRE.FindString(out)
}

func lanURL(cfg config.Config) string {
	return fmt.Sprintf("https://%s:%d", cfg.LanIP, cfg.LanPort)
}

func tsURL(name string) string {
	return "https://" + name
}
