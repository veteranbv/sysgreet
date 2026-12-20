package render

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/veteranbv/sysgreet/internal/banner"
	"github.com/veteranbv/sysgreet/internal/config"
	"github.com/veteranbv/sysgreet/internal/terminal"
)

func FuzzRenderLayout(f *testing.F) {
	f.Add("pve1", "Ubuntu 24.04", "Uptime", "4d 12h", "", "Mem", "23%", "3.7/16.0 GiB", 0.23, 80, uint8(0))
	f.Add("pve1", "Ubuntu 24.04", "User", "root", "", "Disk", "87%", "412.0/476.0 GiB", 0.87, 140, uint8(0x01))
	f.Add("vm", "macOS", "User", "田中太郎 /home/田中太郎", "extra", "Load", "0.45", "8 cores", 0.06, 20, uint8(0x02))
	f.Add("h", "", "Mem", "100%", "16/16 GiB", "Disk", "99%", "1/1 TiB", 1.5, 1, uint8(0x03))
	f.Add("h", "Linux", "A", "B", "C", "D", "E", "F", -0.5, 0, uint8(0x04))
	f.Add("h", "Linux", "A", "B", "C", "D", "E", "F", math.NaN(), 80, uint8(0x01))
	f.Add("h", "Linux", "A", "B", "C", "D", "E", "F", math.Inf(1), 80, uint8(0x02))
	f.Add("h", "Linux", "\033[31", "\033[31", "\033[31", "\033[31", "\033[31", "\033[31", 0.5, 140, uint8(0x01))
	f.Add("pve1.home.lan", "pve1.home.lan", "eth0", "192.0.2.10", "", "Mem", "50%", "8/16 GiB", 0.5, 50, uint8(0x08))

	f.Fuzz(func(t *testing.T, hostname, osLine, label1, val1, detail1, label2, val2, detail2 string, meterVal float64, width int, flags uint8) {
		hostname = clampStr(hostname, 64)
		osLine = clampStr(osLine, 64)
		label1 = clampStr(label1, 48)
		val1 = clampStr(val1, 48)
		detail1 = clampStr(detail1, 48)
		label2 = clampStr(label2, 48)
		val2 = clampStr(val2, 48)
		detail2 = clampStr(detail2, 48)
		if width > 240 {
			width = width%240 + 1
		}
		if width < -8 {
			width = -(width % 8)
		}

		// Strip embedded line breaks from single-line cell inputs so line-width
		// assertions test layout clipping rather than raw multiline payloads.
		osLine = stripNewlines(osLine)
		hostname = stripNewlines(hostname)
		label1 = stripNewlines(label1)
		val1 = stripNewlines(val1)
		detail1 = stripNewlines(detail1)
		label2 = stripNewlines(label2)
		val2 = stripNewlines(val2)
		detail2 = stripNewlines(detail2)

		m := meterVal
		level1 := banner.Level((flags >> 4) % 3)
		level2 := banner.Level((flags >> 6) % 3)

		s1 := section("system", "System",
			banner.Item{Label: label1, Value: val1, Detail: detail1, Level: level1},
		)
		s2 := section("resources", "Resources",
			banner.Item{Label: label2, Value: val2, Detail: detail2, Meter: &m, Level: level2},
		)

		out := banner.Output{
			Header: banner.Header{
				Hostname: hostname,
				Lines:    []string{osLine},
			},
			Sections: []banner.Section{s1, s2},
		}

		cfg := config.Default()
		cfg.Layout.Compact = flags&0x08 != 0
		cfg.ASCII.Monochrome = flags&0x04 != 0
		if flags&0x10 != 0 {
			cfg.Layout.Sections = []string{"resources", "system"}
		}
		if flags&0x20 != 0 && width > 2 {
			cfg.Layout.MaxWidth = width / 2
		}

		profile := terminal.Profile(flags % 3)
		baseEnv := terminal.Env{Width: width, Profile: profile}
		env := ApplyConfig(baseEnv, cfg)

		if cfg.ASCII.Monochrome && env.Profile != terminal.ProfileNoColor {
			t.Fatalf("ApplyConfig failed to force ProfileNoColor when Monochrome=true")
		}
		if baseEnv.Width > 0 && env.Width > baseEnv.Width {
			t.Fatalf("ApplyConfig widened positive width from %d to %d", baseEnv.Width, env.Width)
		}
		if cfg.Layout.MaxWidth > 0 && env.Width > cfg.Layout.MaxWidth {
			t.Fatalf("ApplyConfig exceeded cfg.Layout.MaxWidth %d: got %d", cfg.Layout.MaxWidth, env.Width)
		}

		rendered := NewRenderer(env).Render(out, cfg)

		// Determinism invariant.
		if again := NewRenderer(env).Render(out, cfg); again != rendered {
			t.Fatalf("Render is not deterministic")
		}

		// Width bound invariant across every rendered line.
		if env.Width > 0 {
			for _, line := range strings.Split(rendered, "\n") {
				if w := terminal.DisplayWidth(line); w > env.Width {
					t.Fatalf("line exceeds env.Width %d (%d cols): %q", env.Width, w, line)
				}
			}
		}

		// Compact output invariants.
		if cfg.Layout.Compact {
			if strings.Contains(rendered, "\n") {
				t.Fatalf("compact output contains newline: %q", rendered)
			}
			if strings.ContainsAny(rendered, "█░") && !strings.ContainsAny(hostname+osLine+label1+val1+detail1+label2+val2+detail2, "█░") {
				t.Fatalf("compact output emitted meter glyphs: %q", rendered)
			}
		}

		// No-color invariant when inputs do not inject raw ESC bytes.
		allInputs := hostname + osLine + label1 + val1 + detail1 + label2 + val2 + detail2
		if env.Profile == terminal.ProfileNoColor && !strings.ContainsRune(allInputs, '\033') {
			if strings.ContainsRune(rendered, '\033') {
				t.Fatalf("ProfileNoColor output emitted ESC: %q", rendered)
			}
		}

		// RenderJSON validity when meter is finite.
		if !math.IsNaN(meterVal) && !math.IsInf(meterVal, 0) {
			doc, err := RenderJSON(out, cfg)
			if err != nil {
				t.Fatalf("RenderJSON error: %v", err)
			}
			var parsed jsonBanner
			if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
				t.Fatalf("RenderJSON emitted invalid JSON: %v\n%s", err, doc)
			}
			if utf8.ValidString(hostname) && parsed.Hostname != hostname {
				t.Fatalf("JSON hostname = %q, want %q", parsed.Hostname, hostname)
			}
		}
	})
}

func clampStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func stripNewlines(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}
