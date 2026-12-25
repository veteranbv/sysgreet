package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/veteranbv/sysgreet/internal/terminal"
)

func TestBinaryExecution(t *testing.T) {
	// Build the binary for testing
	tmpDir := t.TempDir()
	binaryPath := filepath.Join(tmpDir, binaryName())
	if testing.Short() {
		t.Skip("skipping binary build in short mode")
	}

	buildCmd := exec.Command("go", "build", "-o", binaryPath, "../../cmd/sysgreet")
	buildOutput, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("failed to build binary: %v\nOutput: %s", err, buildOutput)
	}

	tests := []struct {
		name         string
		args         []string
		env          map[string]string
		wantErr      bool
		wantContains []string
		wantEmpty    bool
	}{
		{
			name:      "disable flag produces no output",
			args:      []string{"--disable"},
			wantEmpty: true,
			wantErr:   false,
		},
		{
			name:         "default execution produces output",
			args:         []string{},
			wantErr:      false,
			wantContains: []string{},
			wantEmpty:    false,
		},
		{
			name: "monochrome mode",
			args: []string{},
			env: map[string]string{
				"SYSGREET_ASCII_MONOCHROME": "true",
			},
			wantErr:   false,
			wantEmpty: false,
		},
		{
			name: "disable specific sections",
			args: []string{},
			env: map[string]string{
				"SYSGREET_DISPLAY_UPTIME": "false",
				"SYSGREET_DISPLAY_MEMORY": "false",
			},
			wantErr:   false,
			wantEmpty: false,
		},
		{
			name: "compact layout",
			args: []string{},
			env: map[string]string{
				"SYSGREET_LAYOUT_COMPACT": "true",
			},
			wantErr:      false,
			wantContains: []string{"|"}, // Compact mode uses pipe separator
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := exec.Command(binaryPath, tt.args...)

			// Use temp config to avoid prompts
			testConfigPath := filepath.Join(tmpDir, "test-config.yaml")

			// Set environment variables
			cmd.Env = os.Environ()
			cmd.Env = append(cmd.Env, "SYSGREET_CONFIG="+testConfigPath, "CI=1", "SSH_CONNECTION=", "SSH_CLIENT=")
			for k, v := range tt.env {
				cmd.Env = append(cmd.Env, k+"="+v)
			}

			// Set timeout to prevent hanging
			timeout := time.Second * 5
			timer := time.AfterFunc(timeout, func() {
				if cmd.Process != nil {
					_ = cmd.Process.Kill() // Best effort kill on timeout
				}
			})
			defer timer.Stop()

			output, err := cmd.CombinedOutput()

			if (err != nil) != tt.wantErr {
				t.Errorf("execution error = %v, wantErr %v\nOutput: %s", err, tt.wantErr, output)
				return
			}

			outputStr := string(output)

			if tt.wantEmpty {
				if len(strings.TrimSpace(outputStr)) > 0 {
					t.Errorf("expected empty output, got: %s", outputStr)
				}
				return
			}

			if !tt.wantEmpty && len(strings.TrimSpace(outputStr)) == 0 {
				t.Error("expected non-empty output, got empty")
			}

			for _, want := range tt.wantContains {
				if !strings.Contains(outputStr, want) {
					t.Errorf("output missing %q\nGot: %s", want, outputStr)
				}
			}
		})
	}
}

// TestBinaryStartupTime times what a login actually waits for: a full banner
// with real collectors. The bound is generous on purpose (a real run takes a
// few milliseconds); it exists to catch a collector that starts blocking,
// not to benchmark shared CI runners.
func TestBinaryStartupTime(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping performance test in short mode")
	}

	tmpDir := t.TempDir()
	binaryPath := filepath.Join(tmpDir, binaryName())
	if out, err := exec.Command("go", "build", "-o", binaryPath, "../../cmd/sysgreet").CombinedOutput(); err != nil {
		t.Fatalf("failed to build binary: %v\n%s", err, out)
	}

	const iterations = 15
	durations := make([]time.Duration, 0, iterations)
	for i := 0; i < iterations; i++ {
		cmd := exec.Command(binaryPath, "--width", "120")
		cmd.Env = append(os.Environ(), "HOME="+tmpDir, "USERPROFILE="+tmpDir, "SYSGREET_CONFIG=", "SSH_CONNECTION=", "SSH_CLIENT=", "SYSGREET_DISABLE=")
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		start := time.Now()
		if err := cmd.Run(); err != nil {
			t.Fatalf("iteration %d failed: %v", i, err)
		}
		durations = append(durations, time.Since(start))
		if stdout.Len() == 0 {
			t.Fatalf("iteration %d printed nothing", i)
		}
	}
	slices.Sort(durations)
	median := durations[iterations/2]

	const limit = 250 * time.Millisecond
	if median > limit {
		t.Errorf("median startup %v exceeds %v (slowest %v)", median, limit, durations[iterations-1])
	}
	t.Logf("median full banner over %d runs: %v (fastest %v, slowest %v)", iterations, median, durations[0], durations[iterations-1])
}

func TestBinaryWithInvalidConfig(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping in short mode")
	}

	// Build the binary
	tmpDir := t.TempDir()
	binaryPath := filepath.Join(tmpDir, binaryName())

	buildCmd := exec.Command("go", "build", "-o", binaryPath, "../../cmd/sysgreet")
	if err := buildCmd.Run(); err != nil {
		t.Fatalf("failed to build binary: %v", err)
	}

	// Create invalid config file
	configPath := filepath.Join(tmpDir, "config.yaml")
	invalidConfig := "invalid: yaml: content: [[[["
	if err := os.WriteFile(configPath, []byte(invalidConfig), 0644); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	// A broken config must degrade the banner, never fail the login.
	cmd := exec.Command(binaryPath)
	cmd.Env = append(os.Environ(), "SYSGREET_CONFIG="+configPath, "CI=1", "SSH_CONNECTION=", "SSH_CLIENT=")
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("invalid config must not fail the banner: %v\nstderr: %s", err, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) == "" {
		t.Error("expected the banner to render from defaults")
	}
	if !strings.Contains(stderr.String(), "sysgreet: ignoring config") || !strings.Contains(stderr.String(), configPath) {
		t.Errorf("expected a one-line warning naming the config, got: %s", stderr.String())
	}
}

func TestBinaryMemoryFootprint(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping in short mode")
	}

	// This test is informational and doesn't fail
	// It helps track memory usage over time
	tmpDir := t.TempDir()
	binaryPath := filepath.Join(tmpDir, binaryName())

	buildCmd := exec.Command("go", "build", "-o", binaryPath, "../../cmd/sysgreet")
	if err := buildCmd.Run(); err != nil {
		t.Fatalf("failed to build binary: %v", err)
	}

	// Get binary size
	info, err := os.Stat(binaryPath)
	if err != nil {
		t.Fatalf("failed to stat binary: %v", err)
	}

	sizeMB := float64(info.Size()) / (1024 * 1024)
	maxSizeMB := 10.0

	if sizeMB > maxSizeMB {
		t.Errorf("binary size %.2f MB exceeds maximum %.2f MB", sizeMB, maxSizeMB)
	}

	t.Logf("Binary size: %.2f MB", sizeMB)
}

// buildTestBinary compiles sysgreet into dir and returns its path.
func buildTestBinary(t *testing.T, dir string) string {
	t.Helper()
	binaryPath := filepath.Join(dir, binaryName())
	buildCmd := exec.Command("go", "build", "-o", binaryPath, "../../cmd/sysgreet")
	if output, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build binary: %v\nOutput: %s", err, output)
	}
	return binaryPath
}

func TestBinaryJSONOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping binary build in short mode")
	}
	tmpDir := t.TempDir()
	binaryPath := buildTestBinary(t, tmpDir)

	cmd := exec.Command(binaryPath, "--json")
	cmd.Env = append(os.Environ(), "SYSGREET_CONFIG="+filepath.Join(tmpDir, "config.yaml"), "CI=1")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("--json run failed: %v", err)
	}

	var doc struct {
		Hostname string `json:"hostname"`
		Sections []struct {
			Key   string   `json:"key"`
			Lines []string `json:"lines"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(output, &doc); err != nil {
		t.Fatalf("--json output is not valid JSON: %v\nOutput: %s", err, output)
	}
	if doc.Hostname == "" {
		t.Errorf("JSON output missing hostname: %s", output)
	}
	if strings.Contains(string(output), "\033") {
		t.Errorf("JSON output contains escape sequences")
	}
}

func TestBinaryWidthNeverOverflows(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping binary build in short mode")
	}
	tmpDir := t.TempDir()
	binaryPath := buildTestBinary(t, tmpDir)

	for _, width := range []string{"30", "50", "80"} {
		cmd := exec.Command(binaryPath, "--text", "media-server-vault-01", "--width", width)
		output, err := cmd.Output()
		if err != nil {
			t.Fatalf("--width %s run failed: %v", width, err)
		}
		limit, _ := strconv.Atoi(width)
		for _, line := range strings.Split(string(output), "\n") {
			if n := terminal.DisplayWidth(terminal.Strip(line)); n > limit {
				t.Errorf("--width %s: line has %d columns: %q", width, n, line)
			}
		}
	}
}

func TestBinaryListFonts(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping binary build in short mode")
	}
	tmpDir := t.TempDir()
	binaryPath := buildTestBinary(t, tmpDir)

	output, err := exec.Command(binaryPath, "--list-fonts").Output()
	if err != nil {
		t.Fatalf("--list-fonts run failed: %v", err)
	}
	for _, want := range []string{"ANSI Regular", "standard", "Small"} {
		if !strings.Contains(string(output), want) {
			t.Errorf("--list-fonts missing %q\nGot: %s", want, output)
		}
	}
}

func TestBinaryTextModeHonorsConfigFont(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping binary build in short mode")
	}
	tmpDir := t.TempDir()
	binaryPath := buildTestBinary(t, tmpDir)

	configPath := filepath.Join(tmpDir, "config.yaml")
	config := "ascii:\n  font: \"standard\"\n  monochrome: true\n"
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cmd := exec.Command(binaryPath, "--text", "hi")
	cmd.Env = append(os.Environ(), "SYSGREET_CONFIG="+configPath, "CI=1")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("--text run failed: %v", err)
	}
	// The standard font draws with slashes and underscores, not the solid
	// blocks of the default ANSI Regular.
	if strings.Contains(string(output), "█") {
		t.Errorf("--text ignored the configured font\nGot: %s", output)
	}
	if !strings.Contains(string(output), "_") {
		t.Errorf("expected standard-font glyphs in output\nGot: %s", output)
	}
}

func TestBinaryNamesIgnoredWords(t *testing.T) {
	binaryPath := buildTestBinary(t, t.TempDir())
	config := filepath.Join(t.TempDir(), "config.yaml")
	tests := []struct {
		args []string
		word string
	}{
		{[]string{"--text", "Tea", "Pot", "--no-color"}, `"Pot"`},
		{[]string{"--text", "Tea Pot"}, ""},
		{[]string{"--demo", "x\ny"}, `"x\ny"`},
		{[]string{"--config", config, "--init-config", "keep"}, `"keep"`},
		{[]string{"--disable", "now"}, ""}, // stays silent
	}
	for _, tt := range tests {
		var stderr bytes.Buffer
		cmd := exec.Command(binaryPath, tt.args...)
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("%q: %v", tt.args, err)
		}
		line, _, _ := strings.Cut(stderr.String(), "\n")
		if got := strings.Contains(line, "ignoring"); got != (tt.word != "") || !strings.Contains(line, tt.word) {
			t.Errorf("%q: want a warning about %s, got %q", tt.args, tt.word, stderr.String())
		}
	}
}

func TestBinaryNoColorFlag(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping binary build in short mode")
	}
	tmpDir := t.TempDir()
	binaryPath := buildTestBinary(t, tmpDir)

	cmd := exec.Command(binaryPath, "--demo", "--no-color")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("--no-color run failed: %v", err)
	}
	if strings.Contains(string(output), "\033") {
		t.Errorf("--no-color output contains escape sequences")
	}
}

func TestBinaryJSONIsWidthIndependent(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping binary build in short mode")
	}
	tmpDir := t.TempDir()
	binaryPath := buildTestBinary(t, tmpDir)

	headerFor := func(args ...string) []string {
		t.Helper()
		cmd := exec.Command(binaryPath, append([]string{"--json"}, args...)...)
		cmd.Env = append(os.Environ(), "SYSGREET_CONFIG="+filepath.Join(tmpDir, "config.yaml"), "CI=1")
		output, err := cmd.Output()
		if err != nil {
			t.Fatalf("--json %v run failed: %v", args, err)
		}
		var doc struct {
			Header []string `json:"header"`
		}
		if err := json.Unmarshal(output, &doc); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		return doc.Header
	}

	wide := headerFor("--width", "200")
	narrow := headerFor("--width", "20")
	if len(wide) != len(narrow) {
		t.Fatalf("JSON header depends on terminal width: %v vs %v", wide, narrow)
	}
	for i := range wide {
		if wide[i] != narrow[i] {
			t.Fatalf("JSON header depends on terminal width: %v vs %v", wide, narrow)
		}
	}
}

// binaryName adds the .exe suffix Windows needs to execute the binary.
func binaryName() string {
	if runtime.GOOS == "windows" {
		return "sysgreet.exe"
	}
	return "sysgreet"
}
