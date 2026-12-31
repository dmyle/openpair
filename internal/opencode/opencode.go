package opencode

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func LookPath() (string, error) {
	path, err := exec.LookPath("opencode")
	if err != nil {
		return "", fmt.Errorf("opencode not found in PATH: %w", err)
	}
	return path, nil
}

func Run(args ...string) error {
	cmd := exec.Command("opencode", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func Output(args ...string) (string, error) {
	cmd := exec.Command("opencode", args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func ServiceSet(args ...string) error {
	out, err := Output(append([]string{"service", "set"}, args...)...)
	if err != nil {
		redacted := redactArgs(args)
		if out != "" {
			return fmt.Errorf("opencode service set %s: %s: %w", strings.Join(redacted, " "), out, err)
		}
		return fmt.Errorf("opencode service set %s: %w", strings.Join(redacted, " "), err)
	}
	return nil
}

func redactArgs(args []string) []string {
	out := make([]string, len(args))
	copy(out, args)
	for i := 0; i < len(out); i++ {
		if strings.EqualFold(out[i], "password") && i+1 < len(out) {
			out[i+1] = "<redacted>"
		}
	}
	return out
}

func ServiceStart() error {
	out, err := Output("service", "start")
	if err != nil {
		if out != "" {
			return fmt.Errorf("opencode service start: %s: %w", out, err)
		}
		return fmt.Errorf("opencode service start: %w", err)
	}
	return nil
}

func ServiceStop() error {
	out, err := Output("service", "stop")
	if err != nil {
		if out != "" {
			return fmt.Errorf("opencode service stop: %s: %w", out, err)
		}
		return fmt.Errorf("opencode service stop: %w", err)
	}
	return nil
}

func ServiceStatus() (string, error) {
	return Output("service", "status")
}

func PairOutput(url string) (string, error) {
	cmd := exec.Command("opencode", "pair", "--url", url)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}
