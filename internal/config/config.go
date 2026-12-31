package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Config struct {
	OpenCodePort int    `json:"opencode_port"`
	LanPort      int    `json:"lan_port"`
	LanEnabled   bool   `json:"lan_enabled"`
	LanIP        string `json:"lan_ip,omitempty"`
	Caddyfile    string `json:"caddyfile,omitempty"`
	Initialized  bool   `json:"initialized"`
}

func Default() Config {
	return Config{
		OpenCodePort: 4096,
		LanPort:      8443,
	}
}

func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "openpair"), nil
}

func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func Load() (Config, error) {
	cfg := Default()
	path, err := Path()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Default(), err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), err
	}
	if cfg.OpenCodePort == 0 {
		cfg.OpenCodePort = 4096
	}
	if cfg.LanPort == 0 {
		cfg.LanPort = 8443
	}
	// Legacy configs predate the lan_enabled flag; a saved Caddyfile means LAN was configured.
	if _, ok := raw["lan_enabled"]; !ok && cfg.Caddyfile != "" {
		cfg.LanEnabled = true
	}
	return cfg, nil
}

func Save(cfg Config) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, "config.json")
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}

func StateDir() (string, error) {
	if base := os.Getenv("XDG_STATE_HOME"); base != "" {
		return filepath.Join(base, "openpair"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "openpair"), nil
}

func PIDPath() (string, error) {
	dir, err := StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "up.pid"), nil
}
