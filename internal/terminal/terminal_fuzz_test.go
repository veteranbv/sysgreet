package terminal

import (
	"strings"
	"testing"
	"unicode/utf8"
)

var fuzzColorNames = []string{
	"",
	"red",
	"green",
	"yellow",
	"blue",
	"purple",
	"cyan",
	"gray",
	"white",
	"brightblue",
	"brightcyan",
	"brightwhite",
	"RED",
	"unknown",
}

func FuzzStripAndWrap(f *testing.F) {
	seeds := []struct {
		input      string
		colorIdx   uint8
		profileIdx uint8
	}{
		{"", 0, 0},
		{"plain ascii text", 1, 1},
		{"\033[31mred\033[0m", 1, 1},
		{"\033[38;2;36;114;200mtruecolor\033[0m", 5, 2},
		{"\033[1;31mbold red\033[0m", 2, 1},
		{"Hello 世界 🌍", 3, 2},
		{"\033[31m日本語\033[0m", 4, 1},
		{"\033", 1, 1},
		{"\033[", 1, 1},
		{"\033[31", 1, 1},
		{"\033\033[31mhi\033[0m", 2, 1},
		{"\033[?25lhidden\033[?25h", 6, 1},
		{"\033[31;1\033[0mtext", 7, 2},
		{"\xff\xfe\033[31m\x80", 1, 1},
	}
	for _, s := range seeds {
		f.Add(s.input, s.colorIdx, s.profileIdx)
	}

	f.Fuzz(func(t *testing.T, input string, colorIdx, profileIdx uint8) {
		color := fuzzColorNames[int(colorIdx)%len(fuzzColorNames)]
		profile := Profile(int(profileIdx) % 3)

		stripped := Strip(input)
		if strings.ContainsRune(stripped, '\033') {
			t.Fatalf("Strip(%q) still contains ESC: %q", input, stripped)
		}
		if again := Strip(stripped); again != stripped {
			t.Fatalf("Strip is not idempotent: Strip(%q) = %q, Strip(again) = %q", input, stripped, again)
		}
		if utf8.ValidString(input) {
			if !utf8.ValidString(stripped) {
				t.Fatalf("Strip(%q) produced invalid UTF-8: %q", input, stripped)
			}
			if len(stripped) > len(input) {
				t.Fatalf("Strip(%q) grew from %d to %d bytes: %q", input, len(input), len(stripped), stripped)
			}
		}

		width := DisplayWidth(input)
		if width < 0 {
			t.Fatalf("DisplayWidth(%q) = %d < 0", input, width)
		}
		if sw := DisplayWidth(stripped); sw != width {
			t.Fatalf("DisplayWidth(%q) = %d != DisplayWidth(Strip) = %d", input, width, sw)
		}

		wrapped := Wrap(profile, color, input)
		bolded := Bold(profile, input)
		dimmed := Dim(profile, input)

		if profile == ProfileNoColor {
			if wrapped != input || bolded != input || dimmed != input {
				t.Fatalf("ProfileNoColor modified input %q: wrap=%q bold=%q dim=%q", input, wrapped, bolded, dimmed)
			}
		}

		if got := Strip(wrapped); got != stripped {
			t.Fatalf("Strip(Wrap(%v, %q, %q)) = %q, want %q", profile, color, input, got, stripped)
		}
		if got := Strip(bolded); got != stripped {
			t.Fatalf("Strip(Bold(%v, %q)) = %q, want %q", profile, input, got, stripped)
		}
		if got := Strip(dimmed); got != stripped {
			t.Fatalf("Strip(Dim(%v, %q)) = %q, want %q", profile, input, got, stripped)
		}

		if got := DisplayWidth(wrapped); got != width {
			t.Fatalf("DisplayWidth(Wrap(%v, %q, %q)) = %d, want %d", profile, color, input, got, width)
		}
		if got := DisplayWidth(bolded); got != width {
			t.Fatalf("DisplayWidth(Bold(%v, %q)) = %d, want %d", profile, input, got, width)
		}
		if got := DisplayWidth(dimmed); got != width {
			t.Fatalf("DisplayWidth(Dim(%v, %q)) = %d, want %d", profile, input, got, width)
		}
	})
}

func FuzzClip(f *testing.F) {
	seeds := []struct {
		input string
		width int
	}{
		{"", 0},
		{"", 1},
		{"hello", 0},
		{"hello", -5},
		{"hello", 1},
		{"hello", 4},
		{"hello", 5},
		{"hello", 10},
		{"\033[31mhello\033[0m", 4},
		{"\033[31mhi\033[0m", 5},
		{"日本語です", 1},
		{"日本語です", 2},
		{"日本語です", 4},
		{"日本語です", 5},
		{"a日本語", 2},
		{"🌍🚀✨", 3},
		{"\033[31m日本語\033[0m", 3},
		{"\033[31", 1},
		{"\xff\xfeabc", 2},
	}
	for _, s := range seeds {
		f.Add(s.input, s.width)
	}

	f.Fuzz(func(t *testing.T, input string, width int) {
		if width > 512 {
			width = width%512 + 1
		}
		if width < -16 {
			width = -(absInt(width)%16 + 1)
		}

		got := Clip(input, width)

		if width <= 0 {
			if got != input {
				t.Fatalf("Clip(%q, %d) = %q, want input unchanged", input, width, got)
			}
			return
		}

		gotW := DisplayWidth(got)
		if gotW > width {
			t.Fatalf("Clip(%q, %d) = %q has DisplayWidth %d > %d", input, width, got, gotW, width)
		}

		inW := DisplayWidth(input)
		if inW <= width {
			if got != input {
				t.Fatalf("Clip(%q, %d) = %q modified fitting input (width %d)", input, width, got, inW)
			}
		} else {
			if !strings.HasSuffix(got, "…") {
				t.Fatalf("Clip(%q, %d) = %q missing ellipsis on truncated input", input, width, got)
			}
			if strings.ContainsRune(got, '\033') {
				t.Fatalf("Clip(%q, %d) = %q leaked ESC on truncated input", input, width, got)
			}
		}

		if again := Clip(got, width); again != got {
			t.Fatalf("Clip is not idempotent: Clip(%q, %d) = %q, again = %q", input, width, got, again)
		}

		if utf8.ValidString(input) && !utf8.ValidString(got) {
			t.Fatalf("Clip(%q, %d) produced invalid UTF-8: %q", input, width, got)
		}
	})
}

func absInt(v int) int {
	if v < 0 {
		if v == -v {
			return 0
		}
		return -v
	}
	return v
}
