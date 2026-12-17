package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMoveDatabases(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"players.db", "players.db-wal", "GeoLite2-City.mmdb", "steam2guid-0.bin", "steam2guid-1.bin", "loadouts.json"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	moveDatabases(dir)
	for _, p := range []string{"databases/players.db", "databases/players.db-wal", "databases/GeoLite2-City.mmdb", "steamtables/steam2guid-0.bin", "steamtables/steam2guid-1.bin", "loadouts.json"} {
		if b, err := os.ReadFile(filepath.Join(dir, p)); err != nil || string(b) != filepath.Base(p) {
			t.Errorf("%s: %q %v", p, b, err)
		}
	}
}

func TestDataDirectory(t *testing.T) {
	t.Setenv("DATA_DIR", "")
	t.Setenv("DB_PATH", "/srv/recon/players.db")
	if d := dataDirectory(); d != "/srv/recon" {
		t.Errorf("from DB_PATH: %q", d)
	}
	t.Setenv("DATA_DIR", "/srv/other")
	if d := dataDirectory(); d != "/srv/other" {
		t.Errorf("DATA_DIR: %q", d)
	}
}
