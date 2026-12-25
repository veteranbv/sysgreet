// Package terminal detects the capabilities of the terminal sysgreet writes
// to: how many columns are available and how much color it can display. It
// also owns the ANSI palette shared by the ascii and render packages.
package terminal

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

// Profile describes the color capability of the output stream.
type Profile int

const (
	// ProfileNoColor means no escape sequences should be emitted.
	ProfileNoColor Profile = iota
	// ProfileANSI means the classic 16-color palette is available.
	ProfileANSI
	// ProfileTrueColor means 24-bit foreground colors are available.
	ProfileTrueColor
)

// Env captures everything the renderers need to know about the output stream.
type Env struct {
	// Width is the usable column count. Zero means unconstrained (output
	// is not a terminal and COLUMNS is unset).
	Width   int
	Profile Profile
}

// DetectEnv inspects the output stream and environment once at startup.
// disableColor forces ProfileNoColor regardless of terminal capability.
func DetectEnv(out *os.File, disableColor bool) Env {
	return Env{
		Width:   Width(out),
		Profile: DetectProfile(out, disableColor),
	}
}

// defaultWidth is assumed for a terminal that does not know its size.
const defaultWidth = 80

// Width reports the column count of the terminal attached to out, falling
// back to the COLUMNS environment variable. A terminal without a size, such
// as a serial console, counts as 80 columns. Returns 0 when out is not a
// terminal so callers can render at natural width.
func Width(out *os.File) int {
	if out == nil {
		return chooseWidth(0, false)
	}
	cols, _, err := term.GetSize(int(out.Fd()))
	return chooseWidth(cols, err == nil)
}

func chooseWidth(cols int, isTerminal bool) int {
	if isTerminal && cols > 0 {
		return cols
	}
	if w, err := strconv.Atoi(strings.TrimSpace(os.Getenv("COLUMNS"))); err == nil && w > 0 {
		return w
	}
	if isTerminal {
		return defaultWidth
	}
	return 0
}

// DetectProfile determines the color capability of out. Precedence:
// explicit disable, then NO_COLOR (https://no-color.org) unless it is empty,
// then TERM=dumb, then whether out is a terminal at all, then COLORTERM for truecolor.
func DetectProfile(out *os.File, disableColor bool) Profile {
	if disableColor {
		return ProfileNoColor
	}
	if os.Getenv("NO_COLOR") != "" {
		return ProfileNoColor
	}
	if os.Getenv("TERM") == "dumb" {
		return ProfileNoColor
	}
	if out == nil || !term.IsTerminal(int(out.Fd())) {
		return ProfileNoColor
	}
	switch os.Getenv("COLORTERM") {
	case "truecolor", "24bit":
		return ProfileTrueColor
	}
	return ProfileANSI
}

// Reset is the ANSI attribute reset sequence.
const Reset = "\033[0m"

// ansiCodes maps the color names accepted in configuration to foreground
// escape sequences.
var ansiCodes = map[string]string{
	"red":         "\033[31m",
	"green":       "\033[32m",
	"yellow":      "\033[33m",
	"blue":        "\033[34m",
	"purple":      "\033[35m",
	"cyan":        "\033[36m",
	"gray":        "\033[37m",
	"white":       "\033[97m",
	"brightblue":  "\033[94m",
	"brightcyan":  "\033[96m",
	"brightwhite": "\033[97m",
}

// rgbValues maps the same color names to 24-bit values for truecolor
// gradients. Values follow the common xterm palette.
var rgbValues = map[string][3]uint8{
	"red":         {205, 49, 49},
	"green":       {13, 188, 121},
	"yellow":      {229, 229, 16},
	"blue":        {36, 114, 200},
	"purple":      {188, 63, 188},
	"cyan":        {17, 168, 205},
	"gray":        {229, 229, 229},
	"white":       {255, 255, 255},
	"brightblue":  {59, 142, 234},
	"brightcyan":  {41, 184, 219},
	"brightwhite": {255, 255, 255},
}

// Code returns the ANSI escape sequence for a named color.
func Code(name string) (string, bool) {
	code, ok := ansiCodes[strings.ToLower(name)]
	return code, ok
}

// RGB returns the 24-bit value for a named color.
func RGB(name string) ([3]uint8, bool) {
	rgb, ok := rgbValues[strings.ToLower(name)]
	return rgb, ok
}

// ForegroundRGB builds a 24-bit foreground escape sequence.
func ForegroundRGB(r, g, b uint8) string {
	return fmt.Sprintf("\033[38;2;%d;%d;%dm", r, g, b)
}

// Wrap surrounds text with the named color when the profile allows it.
func Wrap(p Profile, color, text string) string {
	if p == ProfileNoColor {
		return text
	}
	code, ok := ansiCodes[strings.ToLower(color)]
	if !ok {
		return text
	}
	return code + text + Reset
}

// Bold renders text in bold when the profile allows any styling.
func Bold(p Profile, text string) string {
	if p == ProfileNoColor || text == "" {
		return text
	}
	return "\033[1m" + text + Reset
}

// Dim renders text at reduced intensity when the profile allows styling.
func Dim(p Profile, text string) string {
	if p == ProfileNoColor || text == "" {
		return text
	}
	return "\033[2m" + text + Reset
}

// RuneWidth returns the terminal column width of r: 2 for the common East
// Asian wide/fullwidth and emoji ranges, 1 otherwise. Zero-width combining
// marks are rare in banner content and treated as width 1.
func RuneWidth(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115F, // Hangul Jamo
		r >= 0x2E80 && r <= 0xA4CF, // CJK radicals through Yi
		r >= 0xAC00 && r <= 0xD7A3, // Hangul syllables
		r >= 0xF900 && r <= 0xFAFF, // CJK compatibility ideographs
		r >= 0xFE30 && r <= 0xFE4F, // CJK compatibility forms
		r >= 0xFF00 && r <= 0xFF60, // fullwidth forms
		r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x1F300 && r <= 0x1FAFF, // emoji
		r >= 0x20000 && r <= 0x3FFFD: // CJK extensions
		return 2
	}
	return 1
}

// DisplayWidth returns the terminal column count of s. ANSI escape
// sequences do not count.
func DisplayWidth(s string) int {
	if strings.IndexByte(s, '\033') >= 0 {
		s = Strip(s)
	}
	width := 0
	for _, r := range s {
		width += RuneWidth(r)
	}
	return width
}

// Clip truncates s to at most width display columns, marking dropped
// content with an ellipsis. Escape sequences do not count toward width.
// When the visible text already fits, s is returned unchanged. When it
// must be cut, the result is plain text.
func Clip(s string, width int) string {
	if width <= 0 {
		return s
	}
	visible := s
	if strings.IndexByte(s, '\033') >= 0 {
		visible = Strip(s)
	}
	if DisplayWidth(visible) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	cols := 0
	for i, r := range visible {
		rw := RuneWidth(r)
		if cols+rw > width-1 {
			return visible[:i] + "…"
		}
		cols += rw
	}
	return visible
}

// Strip removes ANSI escape sequences from a string.
func Strip(input string) string {
	var b strings.Builder
	runes := []rune(input)
	for i := 0; i < len(runes); {
		if runes[i] == '\033' {
			i = skipEscape(runes, i+1)
			continue
		}
		b.WriteRune(runes[i])
		i++
	}
	return b.String()
}

// skipEscape advances past an ANSI escape sequence starting right after ESC.
// Incomplete sequences stop before any following ESC so adjacent resets are
// still parsed as escape sequences rather than leaked as literal text.
func skipEscape(runes []rune, i int) int {
	if i >= len(runes) {
		return i
	}
	if runes[i] == '[' {
		return skipCSI(runes, i+1)
	}
	// Non-CSI escape: ESC [0x20-0x2F]* [0x30-0x7E]
	i = skipRange(runes, i, 0x20, 0x2F)
	if i < len(runes) && runes[i] >= 0x30 && runes[i] <= 0x7E {
		return i + 1
	}
	return i
}

// skipCSI advances past an ECMA-48 CSI sequence after ESC '[':
// [0x30-0x3F]* [0x20-0x2F]* [0x40-0x7E].
func skipCSI(runes []rune, i int) int {
	i = skipRange(runes, i, 0x30, 0x3F)
	i = skipRange(runes, i, 0x20, 0x2F)
	if i < len(runes) && runes[i] >= 0x40 && runes[i] <= 0x7E {
		return i + 1
	}
	return i
}

func skipRange(runes []rune, i int, lo, hi rune) int {
	for i < len(runes) && runes[i] >= lo && runes[i] <= hi {
		i++
	}
	return i
}
