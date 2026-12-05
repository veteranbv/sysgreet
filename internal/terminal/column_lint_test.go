package terminal

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Patterns that count characters where the banner needs terminal columns.
// Built by concatenation so this file does not contain the pattern it bans.
func columnCountMistakes() []string {
	return []string{
		"len([]" + "rune",
		"utf8.Rune" + "Count",
	}
}

func TestNoRuneLengthColumnChecks(t *testing.T) {
	root := moduleRoot(t)
	var hits []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "vendor", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(body)
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(text, "\n") {
			for _, needle := range columnCountMistakes() {
				if strings.Contains(line, needle) {
					hits = append(hits, rel+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk module: %v", err)
	}
	if len(hits) == 0 {
		return
	}
	t.Errorf("measure terminal columns with terminal.DisplayWidth, not a rune count. A rune count treats a double-width character as one column, which let banner lines overflow (7b62331).\n%s", strings.Join(hits, "\n"))
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
