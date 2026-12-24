package integration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/veteranbv/sysgreet/internal/terminal"
)

// run returns what a shell command prints, on a terminal of its own if tty is
// set. The command finds the program under test as $SYSGREET.
func run(t *testing.T, binary, command string, tty bool, env ...string) string {
	t.Helper()
	args := []string{"sh", "-c", command}
	if tty {
		switch runtime.GOOS {
		case "darwin":
			args = append([]string{"script", "-q", "/dev/null"}, args...)
		case "linux":
			args = []string{"script", "-qec", command, "/dev/null"}
		}
	}
	path, err := exec.LookPath(args[0])
	if err != nil || runtime.GOOS == "windows" {
		t.Skipf("no %s here", args[0])
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args[1:]...)
	cmd.WaitDelay = time.Second
	cmd.Env = append([]string{
		"SYSGREET=" + binary, "PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TERM=xterm", "SHELL=/bin/sh",
	}, env...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", command, err, output)
	}
	return string(output)
}

func widest(output string) int {
	columns := 0
	for line := range strings.SplitSeq(output, "\n") {
		columns = max(columns, terminal.DisplayWidth(terminal.Strip(strings.TrimRight(line, "\r"))))
	}
	return columns
}

func TestFlagsBeatTheConfig(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping binary build in short mode")
	}
	binary := buildTestBinary(t, t.TempDir())

	const text = `"$SYSGREET" --text "Production DB" `
	solid := run(t, binary, text, false)
	if !strings.Contains(solid, "█") {
		t.Fatalf("the default font has no solid blocks, so this test proves nothing:\n%s", solid)
	}
	if got := run(t, binary, text+"--font standard", false); strings.Contains(got, "█") || !strings.Contains(got, "_") {
		t.Errorf("--font standard did not change the font:\n%s", got)
	}

	limit := "SYSGREET_LAYOUT_MAX_WIDTH=40"
	if got := widest(run(t, binary, text, false, limit)); got > 40 {
		t.Errorf("max_width 40 gives %d columns", got)
	}
	if got := widest(run(t, binary, text+"--width 200", false, limit)); got <= 40 {
		t.Errorf("--width 200 stays at max_width: %d columns", got)
	}
}

func TestOnATerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping binary build in short mode")
	}
	binary := buildTestBinary(t, t.TempDir())

	t.Run("--no-color", func(t *testing.T) {
		if got := run(t, binary, `"$SYSGREET" --demo`, true); !strings.Contains(got, "\033[") {
			t.Fatalf("no color on a terminal:\n%q", got)
		}
		if got := run(t, binary, `"$SYSGREET" --demo --no-color`, true); strings.Contains(got, "\033[") {
			t.Errorf("--no-color prints color:\n%q", got)
		}
	})

	t.Run("a pipe in an SSH login", func(t *testing.T) {
		// Someone typed this. Without a terminal it may be scp or rsync, whose
		// data the banner would corrupt.
		const ssh = "SSH_CONNECTION=203.0.113.5 50000 192.0.2.10 22"
		const piped = `"$SYSGREET" | cat; echo end`
		if got := run(t, binary, piped, true, ssh); !strings.Contains(got, "Uptime") {
			t.Errorf("no banner through a pipe in an SSH login:\n%q", got)
		}
		if got := run(t, binary, piped, false, ssh); got != "end\n" {
			t.Errorf("output without a terminal: %q", got)
		}
	})

	t.Run("CI is never asked", func(t *testing.T) {
		config := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(config, []byte("layout:\n  compact: true\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		const setup = `"$SYSGREET" --init-config; true`
		if got := run(t, binary, setup, true, "SYSGREET_CONFIG="+config); !strings.Contains(got, "[K]eep") {
			t.Fatalf("no question on a terminal:\n%q", got)
		}
		got := run(t, binary, setup, true, "SYSGREET_CONFIG="+config, "CI=1")
		if strings.Contains(got, "[K]eep") || !strings.Contains(got, "keeping existing config") {
			t.Errorf("with CI set:\n%q", got)
		}
	})
}
