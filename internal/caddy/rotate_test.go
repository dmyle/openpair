package caddy

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func rotateTestDataDir(t *testing.T) (string, string) {
	t.Helper()
	dataDir := t.TempDir()
	authority := AuthorityDir(dataDir)
	if err := os.MkdirAll(authority, 0o755); err != nil {
		t.Fatalf("MkdirAll authority: %v", err)
	}
	if err := os.WriteFile(filepath.Join(authority, "root.crt"), []byte("ROOT"), 0o600); err != nil {
		t.Fatalf("WriteFile root.crt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(authority, "root.key"), []byte("ROOTKEY"), 0o600); err != nil {
		t.Fatalf("WriteFile root.key: %v", err)
	}
	return dataDir, authority
}

func TestRotateRenamesAndRestores(t *testing.T) {
	dataDir, authority := rotateTestDataDir(t)
	certs := filepath.Join(dataDir, "certificates", "local")
	if err := os.MkdirAll(certs, 0o755); err != nil {
		t.Fatalf("MkdirAll certs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(certs, "leaf.crt"), []byte("LEAF"), 0o600); err != nil {
		t.Fatalf("WriteFile leaf.crt: %v", err)
	}
	// Unrelated Caddy data must not be touched.
	unrelated := filepath.Join(dataDir, "other")
	if err := os.MkdirAll(unrelated, 0o755); err != nil {
		t.Fatalf("MkdirAll unrelated: %v", err)
	}
	if err := os.WriteFile(filepath.Join(unrelated, "keep.txt"), []byte("KEEP"), 0o600); err != nil {
		t.Fatalf("WriteFile keep.txt: %v", err)
	}

	now := time.Date(2026, 12, 31, 15, 4, 13, 0, time.UTC)
	rot, err := Rotate(dataDir, now)
	if err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	if len(rot.Moves) != 2 {
		t.Fatalf("Rotate moved %d dirs, want 2: %+v", len(rot.Moves), rot.Moves)
	}

	wantStamp := ".pre-rotate-2026-12-31T15:04:13Z"
	for _, m := range rot.Moves {
		if filepath.Base(m.To) != filepath.Base(m.From)+wantStamp {
			t.Fatalf("backup name = %q, want suffix %q", m.To, wantStamp)
		}
	}
	for _, path := range []string{authority, certs} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("original dir %q should be renamed, stat err = %v", path, err)
		}
	}

	backupRoot := filepath.Join(rot.Moves[0].To, "root.crt")
	data, err := os.ReadFile(backupRoot)
	if err != nil || string(data) != "ROOT" {
		t.Fatalf("backup root.crt: data = %q, err = %v", data, err)
	}
	backupLeaf := filepath.Join(rot.Moves[1].To, "leaf.crt")
	data, err = os.ReadFile(backupLeaf)
	if err != nil || string(data) != "LEAF" {
		t.Fatalf("backup leaf.crt: data = %q, err = %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(unrelated, "keep.txt")); err != nil || string(data) != "KEEP" {
		t.Fatalf("unrelated data was touched: data = %q, err = %v", data, err)
	}

	if err := rot.Restore(); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	data, err = os.ReadFile(filepath.Join(authority, "root.key"))
	if err != nil || string(data) != "ROOTKEY" {
		t.Fatalf("restored root.key: data = %q, err = %v", data, err)
	}
	if data, err = os.ReadFile(filepath.Join(certs, "leaf.crt")); err != nil || string(data) != "LEAF" {
		t.Fatalf("restored leaf.crt: data = %q, err = %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(rot.Moves[0].To)); !os.IsNotExist(err) {
		t.Fatalf("backup dir should be gone after restore, stat err = %v", err)
	}
}

func TestRotateAuthorityOnly(t *testing.T) {
	dataDir, authority := rotateTestDataDir(t)

	rot, err := Rotate(dataDir, time.Now())
	if err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	if len(rot.Moves) != 1 || rot.Moves[0].From != authority {
		t.Fatalf("Rotate moves = %+v, want only %q", rot.Moves, authority)
	}
	if _, err := os.Stat(rot.Moves[0].To); err != nil {
		t.Fatalf("authority backup missing: %v", err)
	}
	if err := rot.Restore(); err != nil {
		t.Fatalf("Restore: %v", err)
	}
}

func TestRotateMissingCA(t *testing.T) {
	dataDir := t.TempDir()
	if _, err := Rotate(dataDir, time.Now()); err == nil {
		t.Fatal("Rotate succeeded without a local CA")
	}
	if _, err := os.Stat(dataDir); err != nil {
		t.Fatalf("data dir should remain: %v", err)
	}
}

func TestRotateUniquifiesBackupNames(t *testing.T) {
	dataDir, _ := rotateTestDataDir(t)
	now := time.Date(2026, 12, 31, 15, 4, 13, 0, time.UTC)

	first, err := Rotate(dataDir, now)
	if err != nil {
		t.Fatalf("first Rotate: %v", err)
	}
	// Recreate the CA and rotate again with the same timestamp.
	authority := AuthorityDir(dataDir)
	if err := os.MkdirAll(authority, 0o755); err != nil {
		t.Fatalf("MkdirAll authority: %v", err)
	}
	if err := os.WriteFile(filepath.Join(authority, "root.crt"), []byte("ROOT2"), 0o600); err != nil {
		t.Fatalf("WriteFile root.crt: %v", err)
	}
	second, err := Rotate(dataDir, now)
	if err != nil {
		t.Fatalf("second Rotate: %v", err)
	}
	if second.Moves[0].To == first.Moves[0].To {
		t.Fatalf("second backup name collides with the first: %q", second.Moves[0].To)
	}
	data, err := os.ReadFile(second.Moves[0].To + string(os.PathSeparator) + "root.crt")
	if err != nil || string(data) != "ROOT2" {
		t.Fatalf("second backup root.crt: data = %q, err = %v", data, err)
	}
}

func TestRotateRestoresPartiallyCompleted(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-denied rename does not fail for root")
	}
	dataDir, authority := rotateTestDataDir(t)
	if err := os.WriteFile(filepath.Join(authority, "root.key"), []byte("ROOTKEY"), 0o600); err != nil {
		t.Fatalf("WriteFile root.key: %v", err)
	}
	certsParent := filepath.Join(dataDir, "certificates")
	if err := os.MkdirAll(certsParent, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	certs := filepath.Join(certsParent, "local")
	if err := os.MkdirAll(certs, 0o755); err != nil {
		t.Fatalf("MkdirAll certs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(certs, "leaf.crt"), []byte("LEAF"), 0o600); err != nil {
		t.Fatalf("WriteFile leaf.crt: %v", err)
	}
	// Make the second rename fail: writing into the now read-only parent dir.
	if err := os.Chmod(certsParent, 0o555); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(certsParent, 0o755) })

	if _, err := Rotate(dataDir, time.Date(2026, 12, 31, 15, 4, 13, 0, time.UTC)); err == nil {
		t.Fatal("Rotate should fail when a rename cannot proceed")
	}
	// The first move must have been rolled back.
	if data, rerr := os.ReadFile(filepath.Join(authority, "root.key")); rerr != nil || string(data) != "ROOTKEY" {
		t.Fatalf("authority dir should be restored after partial failure: data = %q, err = %v", data, rerr)
	}
}

func TestRestoreError(t *testing.T) {
	rot := Rotation{Moves: []Move{{From: filepath.Join(t.TempDir(), "missing"), To: filepath.Join(t.TempDir(), "also-missing")}}}
	err := rot.Restore()
	if err == nil {
		t.Fatal("Restore should fail when the backup is gone")
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Restore error should wrap ENOENT, got: %v", err)
	}
}

func TestDataDirRespectsXDGAndHome(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/tmp/fake-xdg-data")
	got, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir: %v", err)
	}
	if want := filepath.Join("/tmp/fake-xdg-data", "caddy"); got != want {
		t.Fatalf("DataDir = %q, want %q", got, want)
	}

	t.Setenv("XDG_DATA_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	got, err = DataDir()
	if err != nil {
		t.Fatalf("DataDir: %v", err)
	}
	if want := filepath.Join(home, ".local", "share", "caddy"); got != want {
		t.Fatalf("DataDir = %q, want %q", got, want)
	}
}

func TestRootCertPath(t *testing.T) {
	want := filepath.Join("dd", "pki", "authorities", "local", "root.crt")
	if got := RootCertPath("dd"); got != want {
		t.Fatalf("RootCertPath = %q, want %q", got, want)
	}
}
