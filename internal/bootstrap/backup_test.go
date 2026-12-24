package bootstrap

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReplaceWithBackupMovesOldFileBackOnFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := replaceWithBackup(filepath.Join(dir, "missing.tmp"), path, time.Now()); err == nil {
		t.Fatal("expected an error")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "mine" {
		t.Fatalf("old file is not back: err=%v content=%q", err, got)
	}
	if got := fileNames(t, dir); len(got) != 1 {
		t.Fatalf("want only the old file, got %v", got)
	}
}
