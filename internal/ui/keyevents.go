package ui

import (
	"time"
	"unicode/utf8"
)

// Key is one key press: a named key, or a typed character in Rune.
type Key struct {
	Name string // "up", "down", "left", "right", "enter", "esc", "backspace", "tab", "pgup", "pgdown", "home", "end", "ctrl-c"; "" for a character
	Rune rune
}

// escWait is how long a lone Esc waits for the rest of an escape sequence.
const escWait = 30 * time.Millisecond

// KeyEvents turns raw bytes from Keys into key presses.
func KeyEvents(bytes <-chan byte) <-chan Key {
	out := make(chan Key, 16)
	go func() {
		defer close(out)
		next := func(wait time.Duration) (byte, bool) {
			select {
			case b, ok := <-bytes:
				return b, ok
			case <-time.After(wait):
				return 0, false
			}
		}
		for b := range bytes {
			switch {
			case b == 0x1b:
				out <- escape(next)
			case b == '\r' || b == '\n':
				out <- Key{Name: "enter"}
			case b == 0x7f || b == 0x08:
				out <- Key{Name: "backspace"}
			case b == '\t':
				out <- Key{Name: "tab"}
			case b == 0x03:
				out <- Key{Name: "ctrl-c"}
			case b < 0x20:
				// other control keys: ignore
			case b < 0x80:
				out <- Key{Rune: rune(b)}
			default:
				// a multi-byte character (Arabic, emoji, ...)
				buf := []byte{b}
				for !utf8.FullRune(buf) && len(buf) < 4 {
					c, ok := next(escWait)
					if !ok {
						break
					}
					buf = append(buf, c)
				}
				if r, _ := utf8.DecodeRune(buf); r != utf8.RuneError {
					out <- Key{Rune: r}
				}
			}
		}
	}()
	return out
}

func escape(next func(time.Duration) (byte, bool)) Key {
	b, ok := next(escWait)
	if !ok {
		return Key{Name: "esc"}
	}
	if b != '[' && b != 'O' {
		return Key{Name: "esc"}
	}
	var seq []byte
	for {
		c, ok := next(escWait)
		if !ok {
			break
		}
		seq = append(seq, c)
		if c >= 0x40 && c <= 0x7e { // final byte
			break
		}
	}
	switch string(seq) {
	case "A":
		return Key{Name: "up"}
	case "B":
		return Key{Name: "down"}
	case "C":
		return Key{Name: "right"}
	case "D":
		return Key{Name: "left"}
	case "H", "1~", "7~":
		return Key{Name: "home"}
	case "F", "4~", "8~":
		return Key{Name: "end"}
	case "5~":
		return Key{Name: "pgup"}
	case "6~":
		return Key{Name: "pgdown"}
	}
	return Key{Name: "unknown"}
}
