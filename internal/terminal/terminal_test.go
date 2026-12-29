package terminal

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// pipeFile returns a non-terminal file for detection tests.
func pipeFile(t *testing.T) *os.File {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestDetectProfileOnTerminal(t *testing.T) {
	// Only a real terminal gets color, so only there can these settings
	// turn it off.
	if runtime.GOOS != "linux" {
		t.Skip("opening /dev/ptmx is enough to get a terminal only on Linux")
	}
	tty, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tty.Close() })

	tests := []struct {
		name    string
		env     map[string]string
		disable bool
		want    Profile
	}{
		{"color terminal", map[string]string{"TERM": "xterm"}, false, ProfileANSI},
		{"truecolor terminal", map[string]string{"TERM": "xterm", "COLORTERM": "truecolor"}, false, ProfileTrueColor},
		{"explicit disable", map[string]string{"TERM": "xterm"}, true, ProfileNoColor},
		{"NO_COLOR", map[string]string{"TERM": "xterm", "NO_COLOR": "1"}, false, ProfileNoColor},
		{"empty NO_COLOR", map[string]string{"TERM": "xterm", "NO_COLOR": ""}, false, ProfileANSI},
		{"dumb terminal", map[string]string{"TERM": "dumb"}, false, ProfileNoColor},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, key := range []string{"TERM", "COLORTERM", "NO_COLOR"} {
				t.Setenv(key, tt.env[key])
				if _, ok := tt.env[key]; !ok {
					_ = os.Unsetenv(key) // t.Setenv restores it afterwards
				}
			}
			if got := DetectProfile(tty, tt.disable); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDetectProfileNonTerminal(t *testing.T) {
	// A regular file is not a terminal, so color must be off even with a
	// color-friendly environment.
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("COLORTERM", "truecolor")
	if got := DetectProfile(pipeFile(t), false); got != ProfileNoColor {
		t.Errorf("non-terminal output: got %v, want ProfileNoColor", got)
	}
}

func TestWidthFallsBackToColumnsEnv(t *testing.T) {
	t.Setenv("COLUMNS", "72")
	if got := Width(pipeFile(t)); got != 72 {
		t.Errorf("COLUMNS fallback: got %d, want 72", got)
	}
}

func TestWidthUnknown(t *testing.T) {
	t.Setenv("COLUMNS", "")
	if got := Width(pipeFile(t)); got != 0 {
		t.Errorf("unknown width: got %d, want 0", got)
	}
}

func TestChooseWidth(t *testing.T) {
	cases := []struct {
		name       string
		cols       int
		isTerminal bool
		columns    string
		want       int
	}{
		{"terminal with a size", 120, true, "", 120},
		{"the terminal's size beats COLUMNS", 120, true, "60", 120},
		{"terminal without a size", 0, true, "", 80},
		{"terminal without a size, COLUMNS set", 0, true, "60", 60},
		{"terminal without a size, bad COLUMNS", 0, true, "-5", 80},
		{"pipe", 0, false, "", 0},
		{"pipe, COLUMNS set", 0, false, " 60 ", 60},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COLUMNS", tc.columns)
			if got := chooseWidth(tc.cols, tc.isTerminal); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}

// Serial consoles and terminals opened by a script often report no size.
func TestWidthOfATerminalWithoutASize(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("opening /dev/ptmx is enough to get a terminal only on Linux")
	}
	tty, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0) // starts at 0x0
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tty.Close() })
	for columns, want := range map[string]int{"": 80, "60": 60, "garbage": 80} {
		t.Setenv("COLUMNS", columns)
		if got := Width(tty); got != want {
			t.Errorf("COLUMNS=%q: got %d, want %d", columns, got, want)
		}
	}
}

func TestWidthIgnoresGarbageColumns(t *testing.T) {
	t.Setenv("COLUMNS", "not-a-number")
	if got := Width(pipeFile(t)); got != 0 {
		t.Errorf("garbage COLUMNS: got %d, want 0", got)
	}
}

func TestWrap(t *testing.T) {
	tests := []struct {
		name    string
		profile Profile
		color   string
		text    string
		want    string
	}{
		{"ansi red", ProfileANSI, "red", "ERROR", "\033[31mERROR\033[0m"},
		{"truecolor uses named code", ProfileTrueColor, "cyan", "X", "\033[36mX\033[0m"},
		{"no color passthrough", ProfileNoColor, "red", "ERROR", "ERROR"},
		{"unknown color passthrough", ProfileANSI, "magenta", "TEXT", "TEXT"},
		{"case insensitive", ProfileANSI, "RED", "E", "\033[31mE\033[0m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Wrap(tt.profile, tt.color, tt.text); got != tt.want {
				t.Errorf("Wrap(%v, %q, %q) = %q, want %q", tt.profile, tt.color, tt.text, got, tt.want)
			}
		})
	}
}

func TestStrip(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"red code", "\033[31mERROR\033[0m", "ERROR"},
		{"multiple codes", "\033[31mRED\033[0m and \033[32mGREEN\033[0m", "RED and GREEN"},
		{"truecolor code", "\033[38;2;36;114;200mBLUE\033[0m", "BLUE"},
		{"no codes", "plain text", "plain text"},
		{"empty", "", ""},
		{"compound sequence", "\033[1;31mBOLD RED\033[0m", "BOLD RED"},
		{"only codes", "\033[31m\033[0m", ""},
		{"unicode preserved", "Hello 世界 🌍", "Hello 世界 🌍"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Strip(tt.input); got != tt.want {
				t.Errorf("Strip(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestForegroundRGB(t *testing.T) {
	if got := ForegroundRGB(36, 114, 200); got != "\033[38;2;36;114;200m" {
		t.Errorf("ForegroundRGB = %q", got)
	}
}

func TestCodeAndRGBCoverSameNames(t *testing.T) {
	for name := range ansiCodes {
		if _, ok := rgbValues[name]; !ok {
			t.Errorf("color %q has an ANSI code but no RGB value", name)
		}
	}
	for name := range rgbValues {
		if _, ok := ansiCodes[name]; !ok {
			t.Errorf("color %q has an RGB value but no ANSI code", name)
		}
	}
}

func TestDisplayWidth(t *testing.T) {
	tests := []struct {
		in   string
		want int
	}{
		{"hello", 5},
		{"", 0},
		{"日本語", 6},
		{"héllo", 5},
		{"user-日本", 9},
		{"\x1c0", 1},
		{"\u009dtitle\a界", 2},
	}
	for _, tt := range tests {
		if got := DisplayWidth(tt.in); got != tt.want {
			t.Errorf("DisplayWidth(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestDisplayWidthIgnoresEscapes(t *testing.T) {
	s := "\033[31m日本語\033[0m"
	if got := DisplayWidth(s); got != 6 {
		t.Fatalf("DisplayWidth(%q) = %d, want 6", s, got)
	}
}

func TestClipKeepsColorWhenVisibleTextFits(t *testing.T) {
	s := "\033[31mhi\033[0m"
	if got := Clip(s, 5); got != s {
		t.Fatalf("Clip(%q, 5) = %q, want the colored string", s, got)
	}
}

func TestClipDropsColorWhenVisibleTextOverflows(t *testing.T) {
	s := "\033[31mhello\033[0m"
	got := Clip(s, 4)
	if got != "hel…" {
		t.Fatalf("Clip(%q, 4) = %q, want %q", s, got, "hel…")
	}
	if DisplayWidth(got) > 4 {
		t.Fatalf("Clip occupies %d columns", DisplayWidth(got))
	}
}

func TestClip(t *testing.T) {
	tests := []struct {
		in    string
		width int
		want  string
	}{
		{"hello", 10, "hello"},
		{"\u009dtitle\ahello", 4, "hel…"},
		{"hello", 5, "hello"},
		{"hello", 4, "hel…"},
		{"hello", 1, "…"},
		{"hello", 0, "hello"}, // zero width = unconstrained
		{"日本語です", 4, "日…"},
		{"日本語です", 5, "日本…"},
	}
	for _, tt := range tests {
		got := Clip(tt.in, tt.width)
		if got != tt.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", tt.in, tt.width, got, tt.want)
		}
		if tt.width > 0 && DisplayWidth(got) > tt.width {
			t.Errorf("Clip(%q, %d) = %q occupies %d columns", tt.in, tt.width, got, DisplayWidth(got))
		}
	}
}

func TestStripControls(t *testing.T) {
	for _, seq := range []string{
		"\x1b]0;title\a", "\x1b]link\x1b\\", "\x1bPdata\x1b\\",
		"\x1b_hidden\u009c", "\x1b^hidden\x1b\\", "\x1bXhidden\x1b\\",
		"\u009b2J", "\u009dtitle\u009c", "\u0090data\a", "\u0098data\u009c",
		"\u009edata\a", "\u009fdata\a", "\x9b31m", "\x9dtitle\x9c",
		"\x1b7", "\x1b(B", "\x00\b\a\r\n\t\x1f\x7f\u0080\u0085",
	} {
		if got := Strip("東" + seq + "🛜é"); got != "東🛜é" {
			t.Errorf("sequence %q left %q", seq, got)
		}
	}
	for _, seq := range []string{"\x1b]title", "\u0090data", "\x1b[31", "\x1b"} {
		if got := Strip("ok" + seq); got != "ok" {
			t.Errorf("incomplete %q left %q", seq, got)
		}
	}
}

func FuzzSanitize(f *testing.F) {
	for _, seed := range []string{"世界", "\x1b]title\a", "\u009b2J\b", "\x90data\x9c", "\xff"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		got := Strip(input)
		if !utf8.ValidString(got) || strings.IndexFunc(got, unicode.IsControl) >= 0 {
			t.Fatalf("unsafe output %q", got)
		}
		// Keep terminators out of the generated payload so the entire
		// string must disappear, including any printable fragments.
		for _, start := range []string{"\x1b]", "\x1bP", "\u009d", "\u0090"} {
			if result := Strip("a" + start + "payload" + got + "\x1b\\b"); result != "ab" {
				t.Fatalf("control string leaked into %q", result)
			}
		}
	})
}
