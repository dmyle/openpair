// rotate.go: replace Caddy's local (internal) CA by backing up its storage.

package caddy

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Storage locations Caddy uses for the internal CA, relative to the data dir.
var (
	authorityRel = filepath.Join("pki", "authorities", "local") // root/intermediate keys and certs
	certsRel     = filepath.Join("certificates", "local")       // leaf certs issued by the internal issuer
)

// Move records one storage path renamed to its backup path.
type Move struct {
	From string
	To   string
}

// Rotation is the result of rotating the local CA storage. Restore undoes it.
type Rotation struct {
	Moves []Move
}

// Restore moves every backup back to its original path.
func (r Rotation) Restore() error {
	for _, m := range r.Moves {
		if err := os.Rename(m.To, m.From); err != nil {
			return fmt.Errorf("restore %s: %w", m.From, err)
		}
	}
	return nil
}

// DataDir returns Caddy's default data directory, respecting XDG_DATA_HOME.
func DataDir() (string, error) {
	if base := os.Getenv("XDG_DATA_HOME"); base != "" {
		return filepath.Join(base, "caddy"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "caddy"), nil
}

// AuthorityDir returns the local authority storage dir under dataDir.
func AuthorityDir(dataDir string) string {
	return filepath.Join(dataDir, authorityRel)
}

// RootCertPath returns the local root CA cert under dataDir.
func RootCertPath(dataDir string) string {
	return filepath.Join(AuthorityDir(dataDir), "root.crt")
}

// Rotate renames the local authority dir and its issued-leaf-certificate dir to
// timestamped backups so Caddy generates a fresh CA on its next start. Only
// Caddy's local (internal) CA storage is touched; anything else in the data dir
// is left alone. Nothing is deleted, so Restore can put the old CA back.
func Rotate(dataDir string, now time.Time) (Rotation, error) {
	authority := AuthorityDir(dataDir)
	if _, err := os.Stat(filepath.Join(authority, "root.crt")); err != nil {
		if os.IsNotExist(err) {
			return Rotation{}, fmt.Errorf("no local CA to rotate: %s not found", filepath.Join(authority, "root.crt"))
		}
		return Rotation{}, err
	}

	stamp := ".pre-rotate-" + now.UTC().Format(time.RFC3339)
	targets := []string{authority}
	if certs := filepath.Join(dataDir, certsRel); hasDir(certs) {
		targets = append(targets, certs)
	}

	var rot Rotation
	for _, from := range targets {
		to, err := backupName(from, stamp)
		if err != nil {
			_ = rot.Restore()
			return Rotation{}, err
		}
		if err := os.Rename(from, to); err != nil {
			_ = rot.Restore()
			return Rotation{}, fmt.Errorf("rename %s: %w", from, err)
		}
		rot.Moves = append(rot.Moves, Move{From: from, To: to})
	}
	return rot, nil
}

// hasDir reports whether path exists as a directory.
func hasDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// backupName returns from+stamp, or from+stamp-2, -3, ... if the name is taken.
func backupName(from, stamp string) (string, error) {
	to := from + stamp
	for i := 2; ; i++ {
		if _, err := os.Stat(to); os.IsNotExist(err) {
			return to, nil
		} else if err != nil {
			return "", err
		}
		to = fmt.Sprintf("%s-%d", from+stamp, i)
	}
}
