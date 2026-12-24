package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"
)

func FuzzParseAndMergeConfig(f *testing.F) {
	f.Add([]byte(""), false)
	f.Add([]byte(""), true)
	f.Add([]byte("display:\n  hostname: false\nlayout:\n  max_width: 80\n"), false)
	f.Add([]byte("layout:\n  max_width: -5\nascii:\n  font: \"\"\n  gradient: []\n"), false)
	f.Add([]byte("ascii:\n  color: red\n  gradient: []\n"), false)
	f.Add([]byte("ascii: [oops"), false)
	f.Add([]byte("[display]\nhostname = false\n[layout]\nmax_width = 100\nsections = [\"system\", \"network\"]\n"), true)
	f.Add([]byte("[layout]\nmax_width = -1\n[ascii]\nfont = \"\"\ngradient = []\n"), true)
	f.Add([]byte("[display\nbroken = "), true)
	f.Add([]byte("network:\n  max_interfaces: 0\n  show_interface_names: false\n"), false)

	f.Fuzz(func(t *testing.T, data []byte, isTOML bool) {
		if len(data) > 4096 {
			data = data[:4096]
		}
		ext := ".yaml"
		if isTOML {
			ext = ".toml"
		}

		raw, err := parseRaw(ext, data)
		if err != nil {
			return
		}

		cfg := Default()
		mergeConfig(&cfg, raw)

		if cfg.Layout.MaxWidth < 0 {
			t.Fatalf("mergeConfig produced negative MaxWidth: %d", cfg.Layout.MaxWidth)
		}
		if cfg.ASCII.Font == "" {
			t.Fatalf("mergeConfig cleared ASCII.Font")
		}
		if len(cfg.Layout.Sections) == 0 {
			t.Fatalf("mergeConfig cleared Layout.Sections")
		}
		if len(cfg.ASCII.Gradient) == 0 && cfg.ASCII.Color == "" {
			t.Fatalf("mergeConfig cleared ASCII.Gradient")
		}
		if cfg.Version == "" {
			t.Fatalf("mergeConfig cleared Version")
		}

		// Round-trip idempotency for valid UTF-8 configs.
		if !allValidUTF8(cfg) {
			return
		}
		var encoded []byte
		if isTOML {
			encoded, err = toml.Marshal(cfg)
		} else {
			encoded, err = yaml.Marshal(cfg)
		}
		if err != nil {
			t.Fatalf("marshal merged config (%s): %v", ext, err)
		}

		raw2, err := parseRaw(ext, encoded)
		if err != nil {
			t.Fatalf("re-parse marshaled config (%s): %v\n%s", ext, err, encoded)
		}
		cfg2 := Default()
		mergeConfig(&cfg2, raw2)
		if !reflect.DeepEqual(cfg2, cfg) {
			t.Fatalf("round-trip mismatch (%s):\n first: %+v\nsecond: %+v\nencoded:\n%s", ext, cfg, cfg2, encoded)
		}
	})
}

func allValidUTF8(cfg Config) bool {
	if !utf8.ValidString(cfg.ASCII.Font) || !utf8.ValidString(cfg.ASCII.Color) ||
		!utf8.ValidString(cfg.Version) || !utf8.ValidString(cfg.CreatedAt) {
		return false
	}
	for _, s := range cfg.ASCII.Gradient {
		if !utf8.ValidString(s) {
			return false
		}
	}
	for _, s := range cfg.Layout.Sections {
		if !utf8.ValidString(s) {
			return false
		}
	}
	return true
}

func FuzzParseInt(f *testing.F) {
	seeds := []string{
		"",
		"0",
		"1",
		"-1",
		"80",
		"  42  ",
		"80px",
		"12.5",
		"10 20",
		"+7",
		"99999999999999999999999999999",
		"-99999999999999999999999999999",
		"abc",
		"0x10",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		got, err := parseInt(input)
		trimmed := strings.TrimSpace(input)
		want, wantErr := strconv.Atoi(trimmed)

		if (err == nil) != (wantErr == nil) {
			t.Fatalf("parseInt(%q) err=%v (val=%d), strconv.Atoi(%q) err=%v (val=%d)", input, err, got, trimmed, wantErr, want)
		}
		if err == nil && got != want {
			t.Fatalf("parseInt(%q) = %d, want %d", input, got, want)
		}
	})
}

func FuzzExpandPath(f *testing.F) {
	seeds := []string{
		"",
		"~",
		"~/.config/sysgreet/config.yaml",
		"~otheruser/config.yaml",
		"~alice",
		"/etc/sysgreet/config.toml",
		"relative/config.yml",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		f.Skip("no home directory available")
	}

	f.Fuzz(func(t *testing.T, input string) {
		got := expandPath(input)
		cleanHome := filepath.Clean(home)
		switch {
		case input == "~":
			if got != cleanHome {
				t.Fatalf("expandPath(%q) = %q, want %q", input, got, cleanHome)
			}
		case strings.HasPrefix(input, "~/"), strings.HasPrefix(input, `~\`):
			want := filepath.Join(home, input[2:])
			if got != want {
				t.Fatalf("expandPath(%q) = %q, want %q", input, got, want)
			}
		case strings.HasPrefix(input, "~"):
			// "~otheruser/..." must never be rewritten into the current user's home directory.
			if strings.HasPrefix(got, cleanHome+string(os.PathSeparator)) {
				t.Fatalf("expandPath(%q) rewrote non-self tilde path into current home: %q", input, got)
			}
		}
	})
}
