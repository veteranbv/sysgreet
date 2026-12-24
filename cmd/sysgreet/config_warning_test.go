package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigWarningIsOneLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := "layout:\n  max_width: \"a\\nb\"\n  compact: maybe\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SYSGREET_CONFIG", path)

	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = write
	loadConfig(runSettings{})
	os.Stderr = stderr
	if err := write.Close(); err != nil {
		t.Fatal(err)
	}
	warning, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(string(warning), "\n"); lines != 1 || !strings.Contains(string(warning), "line 3") {
		t.Errorf("warning has %d lines, want 1 that names both mistakes:\n%s", lines, warning)
	}
}
