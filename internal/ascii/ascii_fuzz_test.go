package ascii

import (
	"math"
	"strings"
	"testing"

	"github.com/veteranbv/sysgreet/internal/terminal"
)

func FuzzRender(f *testing.F) {
	renderer, err := NewRenderer()
	if err != nil {
		f.Fatalf("NewRenderer() error = %v", err)
	}
	fonts := append(renderer.Fonts(), "unknown-font")

	seeds := []struct {
		text     string
		fontIdx  uint8
		maxWidth int
		flags    uint8
	}{
		{"host", 0, 0, 0},
		{"pve1.home.lan", 0, 60, 0x07},
		{"media-server-vault-01", 0, 30, 0x03},
		{"", 1, 80, 0x01},
		{"   ", 2, 40, 0x00},
		{"v2.1.0-rc.1", 0, 20, 0x02},
		{"日本語のホスト", 0, 40, 0x04},
		{"日本語語", 0, 5, 0x01},
		{"café-host", 3, 12, 0x05},
		{"!\"#$%&'()*+,-./0123456789:;<=>?@", 4, 120, 0x00},
		{"[\\]^_`{|}~", 5, 120, 0x00},
		{"line1\nline2", 0, 40, 0x00},
		{"\033[31mhost\033[0m", 0, 20, 0x00},
		{"a.b.c", 6, 1, 0x07},
		{"a.b.c", 7, 2, 0x03},
		{"host", 8, -10, 0x01},
	}
	for _, s := range seeds {
		f.Add(s.text, s.fontIdx, s.maxWidth, s.flags)
	}

	f.Fuzz(func(t *testing.T, text string, fontIdx uint8, maxWidth int, flags uint8) {
		if len(text) > 128 {
			text = text[:128]
		}
		if maxWidth > 200 {
			maxWidth = maxWidth%200 + 1
		}
		if maxWidth < -8 {
			maxWidth = -(maxWidth % 8)
		}

		font := fonts[int(fontIdx)%len(fonts)]
		profile := terminal.Profile((flags >> 3) % 3)
		opts := RenderOptions{
			Font:          font,
			Color:         "cyan",
			Monochrome:    flags&0x01 != 0,
			Uppercase:     flags&0x02 != 0,
			ShortenDomain: flags&0x04 != 0,
			MaxWidth:      maxWidth,
			Profile:       profile,
		}
		if flags&0x20 != 0 {
			opts.Gradient = []string{"brightblue", "cyan", "white"}
		}

		art, err := renderer.Render(text, opts)
		if err != nil {
			t.Fatalf("Render(%q, %+v) unexpected error: %v", text, opts, err)
		}
		if art.Text == "" {
			t.Fatalf("Render(%q, %+v) returned empty art.Text", text, opts)
		}
		if art.Font == "" {
			t.Fatalf("Render(%q, %+v) returned empty art.Font", text, opts)
		}

		lines := strings.Split(art.Text, "\n")
		measuredMax := 0
		for _, line := range lines {
			w := terminal.DisplayWidth(line)
			if w > measuredMax {
				measuredMax = w
			}
			if maxWidth > 0 && w > maxWidth {
				t.Fatalf("Render(%q, maxWidth=%d) line exceeds maxWidth (%d > %d): %q", text, maxWidth, w, maxWidth, line)
			}
		}
		if art.Width != measuredMax {
			t.Fatalf("Render(%q, %+v) art.Width = %d, measured max line width = %d (text=%q)", text, opts, art.Width, measuredMax, art.Text)
		}
		if maxWidth > 0 && art.Width > maxWidth {
			t.Fatalf("Render(%q, maxWidth=%d) art.Width = %d > %d", text, maxWidth, art.Width, maxWidth)
		}

		if art.Font == plainFont && strings.ContainsAny(art.Text, "\r\n") {
			t.Fatalf("plain header must be a single line for %q, got %q", text, art.Text)
		}

		if (opts.Monochrome || opts.Profile == terminal.ProfileNoColor) && strings.ContainsRune(art.Text, '\033') {
			t.Fatalf("no-color render for %q emitted ESC: %q", text, art.Text)
		}

		if !opts.ShortenDomain && art.Shortened {
			t.Fatalf("Render(%q) set Shortened=true when ShortenDomain=false", text)
		}

		// Fixed font + fixed color/gradient must be deterministic.
		art2, err := renderer.Render(text, opts)
		if err != nil {
			t.Fatalf("second Render(%q) error: %v", text, err)
		}
		if art2 != art {
			t.Fatalf("Render(%q) is not deterministic: %+v vs %+v", text, art, art2)
		}
	})
}

func FuzzLerpStops(f *testing.F) {
	palette := []string{"red", "green", "yellow", "blue", "purple", "cyan", "gray", "white", "brightblue", "brightcyan", "brightwhite", "unknown", ""}

	f.Add(uint8(0), uint8(1), uint8(2), uint8(0), 0.5)
	f.Add(uint8(3), uint8(7), uint8(5), uint8(2), 0.0)
	f.Add(uint8(3), uint8(7), uint8(5), uint8(2), 1.0)
	f.Add(uint8(8), uint8(5), uint8(7), uint8(3), 0.5)
	f.Add(uint8(0), uint8(1), uint8(2), uint8(2), -1.0)
	f.Add(uint8(0), uint8(1), uint8(2), uint8(2), 2.5)
	f.Add(uint8(0), uint8(1), uint8(2), uint8(2), math.NaN())
	f.Add(uint8(0), uint8(1), uint8(2), uint8(2), math.Inf(1))
	f.Add(uint8(0), uint8(1), uint8(2), uint8(2), math.Inf(-1))
	f.Add(uint8(11), uint8(1), uint8(2), uint8(2), 0.5)

	f.Fuzz(func(t *testing.T, idx0, idx1, idx2, count uint8, pos float64) {
		n := int(count) % 4
		indices := []uint8{idx0, idx1, idx2}
		stops := make([]string, n)
		allValid := n > 0
		var minC, maxC [3]uint8
		for c := 0; c < 3; c++ {
			minC[c] = 255
		}
		for i := 0; i < n; i++ {
			stops[i] = palette[int(indices[i])%len(palette)]
			rgb, ok := terminal.RGB(stops[i])
			if !ok {
				allValid = false
				continue
			}
			for c := 0; c < 3; c++ {
				if rgb[c] < minC[c] {
					minC[c] = rgb[c]
				}
				if rgb[c] > maxC[c] {
					maxC[c] = rgb[c]
				}
			}
		}

		rgb, ok := lerpStops(stops, pos)
		if n == 0 {
			if ok {
				t.Fatalf("lerpStops(empty, %v) returned ok=true", pos)
			}
			return
		}
		if math.IsNaN(pos) || math.IsInf(pos, 0) {
			return
		}
		if allValid {
			if !ok {
				t.Fatalf("lerpStops(%v, %v) returned ok=false for valid stops", stops, pos)
			}
			for c := 0; c < 3; c++ {
				if rgb[c] < minC[c] || rgb[c] > maxC[c] {
					t.Fatalf("lerpStops(%v, %v) channel %d = %d outside [%d, %d]", stops, pos, c, rgb[c], minC[c], maxC[c])
				}
			}
			if pos <= 0 {
				first, _ := terminal.RGB(stops[0])
				if rgb != first {
					t.Fatalf("lerpStops(%v, %v) = %v, want first stop %v", stops, pos, rgb, first)
				}
			}
			if pos >= 1 {
				last, _ := terminal.RGB(stops[n-1])
				if rgb != last {
					t.Fatalf("lerpStops(%v, %v) = %v, want last stop %v", stops, pos, rgb, last)
				}
			}
		}
	})
}
