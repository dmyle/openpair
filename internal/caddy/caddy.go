package caddy

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func LookPath() (string, error) {
	path, err := exec.LookPath("caddy")
	if err != nil {
		return "", fmt.Errorf("caddy not found in PATH: %w", err)
	}
	return path, nil
}

func Command(caddyfile, lanIP string) *exec.Cmd {
	cmd := exec.Command("caddy", "run", "--config", caddyfile, "--adapter", "caddyfile")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(), "LAN_IP="+lanIP)
	return cmd
}

func Validate(caddyfile, lanIP string) error {
	cmd := exec.Command("caddy", "validate", "--config", caddyfile, "--adapter", "caddyfile")
	cmd.Env = append(os.Environ(), "LAN_IP="+lanIP)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return err
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}
