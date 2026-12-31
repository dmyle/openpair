// setupCommand: configure OpenCode, Caddy, and Tailscale prerequisites without starting anything.

package main

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dmyle/openpair/internal/caddy"
	"github.com/dmyle/openpair/internal/config"
	"github.com/dmyle/openpair/internal/netinfo"
	"github.com/dmyle/openpair/internal/opencode"
	"github.com/dmyle/openpair/internal/tailscale"
	"github.com/urfave/cli/v2"
)

func setupCommand() *cli.Command {
	return &cli.Command{
		Name:  "setup",
		Usage: "Configure once",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "lan-ip", Usage: "LAN IPv4 address (auto-detected if empty)"},
			&cli.IntFlag{Name: "port", Value: 4096, Usage: "OpenCode local port"},
			&cli.IntFlag{Name: "lan-port", Value: 8443, Usage: "LAN HTTPS port (Caddy)"},
			&cli.BoolFlag{Name: "lan", Usage: "Enable LAN access over HTTPS (requires caddy); use --lan=false to disable"},
			&cli.BoolFlag{Name: "reset-password", Usage: "Rotate OpenCode service password (invalidates existing paired sessions)"},
		},
		Action: func(c *cli.Context) error {
			return exitCode(runSetup(c.String("lan-ip"), c.Int("port"), c.Int("lan-port"),
				c.Bool("reset-password"), c.IsSet("lan"), c.Bool("lan")))
		},
	}
}

func requireBin(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		return fmt.Errorf("%s not found in PATH", name)
	}
	return nil
}

func lanChoice(cfg config.Config, set, enabled bool) bool {
	if !set {
		return cfg.LanEnabled
	}
	return enabled
}

func runSetup(lanIP string, port int, lanPort int, resetPassword, lanSet, lanFlag bool) int {
	cfg, err := config.Load()
	if err != nil {
		printFail("Config", "could not read config", err.Error())
		return 1
	}
	lanEnabled := lanChoice(cfg, lanSet, lanFlag)

	required := []string{"opencode", "tailscale"}
	if lanEnabled {
		required = append(required, "caddy")
	}
	for _, bin := range required {
		if err := requireBin(bin); err != nil {
			label := strings.ToUpper(bin[:1]) + bin[1:]
			fix := "Install " + bin + " and make sure it is in PATH, then rerun: openpair setup"
			if bin == "caddy" {
				fix = "Install caddy and make sure it is in PATH, or disable LAN with: openpair setup --lan=false"
			}
			printFail(label, bin+" not found in PATH", fix)
			return 1
		}
	}

	cfg.OpenCodePort = port
	cfg.LanPort = lanPort
	cfg.LanEnabled = lanEnabled

	if lanEnabled {
		resolvedIP, err := resolveLanIP(lanIP)
		if err != nil {
			printFail("Network", err.Error(), "Pass --lan-ip <this machine's LAN IPv4>, then rerun: openpair setup --lan")
			return 1
		}
		cfg.LanIP = resolvedIP
	}

	// `opencode service set` writes config and restarts the managed service.
	// Only touch it when the bind/port actually differs.
	if err := ensureOpenCodeBind(cfg.OpenCodePort); err != nil {
		printFail("OpenCode", "could not set bind/port", err.Error())
		return 1
	}

	if !cfg.Initialized || resetPassword {
		// Generated locally and handed to `opencode service set`; never printed or stored by openpair.
		pw := rand.Text()
		if err := opencode.ServiceSet("password", pw); err != nil {
			printFail("Password", "could not set password", err.Error())
			return 1
		}
	}
	printOK("OpenCode", "password and port set")

	if lanEnabled {
		if err := ensureCaddyfile(&cfg); err != nil {
			printFail("Caddy", "could not write Caddyfile", err.Error())
			return 1
		}
		if err := caddy.Validate(cfg.Caddyfile, cfg.LanIP); err != nil {
			printFail("Caddy", "config invalid", firstLine(err.Error())+"\nFix the Caddyfile or rerun with --lan-ip <LAN IPv4>: "+cfg.Caddyfile)
			return 1
		}
	}

	cfg.Initialized = true
	if err := config.Save(cfg); err != nil {
		printFail("Config", "could not save config", err.Error())
		return 1
	}
	if lanEnabled {
		printOK("Caddy", "config written")
	}

	info, err := tailscale.SelfStatus()
	if err != nil || info.BackendState != "Running" {
		msg := "not connected"
		if err != nil {
			msg = firstLine(err.Error())
		}
		printFail("Tailscale", msg, "Connect Tailscale (tailscale up), then rerun: openpair setup")
		return 1
	}
	if !info.ServeCapable {
		printFail("Tailscale", "Serve not enabled. Enable it: "+tailscale.ServeEnableURL(info.ID), "")
		return 1
	}
	if !tailscale.OperatorConfigured() {
		printFail("Tailscale", "serve permission denied for this user", "Run once: sudo tailscale set --operator=$USER")
		return 1
	}
	printOK("Tailscale", "connected")

	fmt.Println()
	fmt.Println("Next: openpair up")
	return 0
}

func ensureOpenCodeBind(port int) error {
	expected := fmt.Sprintf("http://127.0.0.1:%d", port)
	if out, err := opencode.ServiceStatus(); err == nil {
		u := strings.TrimSpace(out)
		if u == expected || u == expected+"/" {
			return nil
		}
	}
	if err := opencode.ServiceSet("hostname", "127.0.0.1"); err != nil {
		return err
	}
	return opencode.ServiceSet("port", strconv.Itoa(port))
}

func ensureCaddyfile(cfg *config.Config) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	defaultPath := filepath.Join(dir, "Caddyfile")
	content := fmt.Sprintf(`{
	auto_https disable_redirects
	skip_install_trust
}

https://{$LAN_IP}:%d {
	bind {$LAN_IP}
	tls internal
	reverse_proxy 127.0.0.1:%d
}
`, cfg.LanPort, cfg.OpenCodePort)

	if cfg.Caddyfile == "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(defaultPath, []byte(content), 0o600); err != nil {
			return err
		}
		cfg.Caddyfile = defaultPath
		return nil
	}

	// Refresh tool-managed default Caddyfile so upgrades (e.g. skip_install_trust) apply.
	if cfg.Caddyfile == defaultPath {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(defaultPath, []byte(content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func resolveLanIP(override string) (string, error) {
	return resolveLanIPPreferCurrent(override, "")
}

func resolveLanIPPreferCurrent(override, fallback string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return strings.TrimSpace(override), nil
	}
	ip, err := netinfo.LanIP()
	if err == nil {
		return ip, nil
	}
	if strings.TrimSpace(fallback) != "" {
		return strings.TrimSpace(fallback), nil
	}
	return "", fmt.Errorf("detect LAN IP (use --lan-ip): %w", err)
}
