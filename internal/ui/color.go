// Package ui holds everything fleetdeck draws in the terminal: colors, the
// banner, spinners and tables. It uses plain ANSI escape codes and no
// third-party packages.
package ui

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// RGB is a 24-bit color.
type RGB struct{ R, G, B uint8 }

// Hex parses "#3B82F6" or "3B82F6". Bad input gives gray.
func Hex(s string) RGB {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return RGB{140, 140, 140}
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return RGB{140, 140, 140}
	}
	return RGB{uint8(v >> 16), uint8(v >> 8), uint8(v)}
}

// String gives the color as "#RRGGBB".
func (c RGB) String() string { return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B) }

// Lerp blends two colors; t runs from 0 (a) to 1 (b).
func Lerp(a, b RGB, t float64) RGB {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	mix := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5) }
	return RGB{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B)}
}

// The fixed colors of the interface. Text stays neutral gray; color is only
// used for the name, for states and for project bars.
var (
	Text     = RGB{212, 212, 212}
	Muted    = RGB{128, 128, 128}
	Faint    = RGB{88, 88, 88}
	AccentA  = RGB{34, 211, 238} // cyan, start of the name gradient
	AccentB  = RGB{59, 130, 246} // blue, end of the name gradient
	Green    = RGB{74, 222, 128}
	Yellow   = RGB{250, 204, 21}
	Red      = RGB{248, 113, 113}
	OffGray  = RGB{100, 100, 100}
	BarGlyph = "▌"
)

// Enabled reports whether output may use colors. It follows the NO_COLOR
// convention (no-color.org), FORCE_COLOR, TERM=dumb and whether stdout is a
// terminal.
var Enabled = detectColor()

func detectColor() bool {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	if v := os.Getenv("FORCE_COLOR"); v != "" && v != "0" {
		return true
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	if !IsTerminal(os.Stdout) {
		return false
	}
	return enableVirtualTerminal()
}

// IsTerminal reports whether f is an interactive terminal.
func IsTerminal(f *os.File) bool {
	st, err := f.Stat()
	if err != nil {
		return false
	}
	return st.Mode()&os.ModeCharDevice != 0
}

// Fg paints s in color c.
func Fg(c RGB, s string) string {
	if !Enabled || s == "" {
		return s
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s\x1b[39m", c.R, c.G, c.B, s)
}

// Bold makes s bold.
func Bold(s string) string {
	if !Enabled || s == "" {
		return s
	}
	return "\x1b[1m" + s + "\x1b[22m"
}

// Dim paints s in the muted gray.
func Dim(s string) string { return Fg(Muted, s) }

// Gradient paints each rune of s along a gradient from a to b.
func Gradient(s string, a, b RGB) string {
	if !Enabled {
		return s
	}
	runes := []rune(s)
	n := len(runes)
	var sb strings.Builder
	for i, r := range runes {
		if r == ' ' {
			sb.WriteRune(r)
			continue
		}
		t := 0.0
		if n > 1 {
			t = float64(i) / float64(n-1)
		}
		c := Lerp(a, b, t)
		fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm%c", c.R, c.G, c.B, r)
	}
	sb.WriteString("\x1b[39m")
	return sb.String()
}

// VisibleWidth counts the runes of s that take space on screen, skipping
// ANSI escape codes.
func VisibleWidth(s string) int {
	n, esc := 0, false
	for _, r := range s {
		switch {
		case esc:
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				esc = false
			}
		case r == '\x1b':
			esc = true
		default:
			n++
		}
	}
	return n
}

// Pad right-pads s with spaces to width w, counting only visible runes.
func Pad(s string, w int) string {
	if d := w - VisibleWidth(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// Truncate cuts s to at most w visible runes, ending with "…" when cut.
// It expects s without escape codes.
func Truncate(s string, w int) string {
	if VisibleWidth(s) <= w {
		return s
	}
	if w <= 0 {
		return ""
	}
	// copy color codes as they are; count only visible characters
	var b strings.Builder
	n, esc, colored := 0, false, false
	for _, r := range s {
		switch {
		case esc:
			b.WriteRune(r)
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				esc = false
			}
		case r == '\x1b':
			esc, colored = true, true
			b.WriteRune(r)
		default:
			if n == w-1 {
				b.WriteRune('…')
				if colored {
					b.WriteString("\x1b[0m")
				}
				return b.String()
			}
			b.WriteRune(r)
			n++
		}
	}
	return b.String()
}
