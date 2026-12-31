// output.go contains shared CLI formatting and QR rendering helpers.

package main

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/dmyle/openpair/internal/config"
	"github.com/dmyle/openpair/internal/supervisor"
	"github.com/dmyle/openpair/internal/tailscale"
	qrcode "github.com/skip2/go-qrcode"
)

func printOK(label, msg string) {
	fmt.Printf("✓ %-13s%s\n", label, msg)
}

func printFail(label, msg, fix string) {
	fmt.Fprintf(os.Stderr, "✗ %-13s%s\n", label, msg)
	for _, line := range strings.Split(fix, "\n") {
		if strings.TrimSpace(line) != "" {
			fmt.Fprintf(os.Stderr, "%15s%s\n", "", line)
		}
	}
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return strings.TrimSpace(s)
}

func printTerminalQR(text string) {
	qr, err := qrcode.New(text, qrcode.Medium)
	if err != nil {
		fmt.Println(text)
		return
	}
	fmt.Println(qr.ToSmallString(false))
}

func printComponentLines(cfg config.Config) bool {
	allUp := true
	ocAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.OpenCodePort))
	if supervisor.TCPReachable(ocAddr) {
		printOK("OpenCode", "running on "+ocAddr)
	} else {
		printFail("OpenCode", "not running", "")
		allUp = false
	}
	if cfg.LanEnabled {
		if cfg.LanIP != "" && supervisor.TCPReachable(net.JoinHostPort(cfg.LanIP, strconv.Itoa(cfg.LanPort))) {
			printOK("Caddy", lanURL(cfg))
		} else {
			printFail("Caddy", "not running", "")
			allUp = false
		}
	}
	host, serving, _ := tailscale.ServeHost(cfg.OpenCodePort)
	if serving {
		if host == "" {
			host, _ = tailscale.DNSName()
		}
		if host != "" {
			printOK("Tailscale", tsURL(host))
		} else {
			printOK("Tailscale", "serving")
		}
	} else {
		printFail("Tailscale", "not serving", "")
		allUp = false
	}
	return allUp
}
